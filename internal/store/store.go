// Package store — все запросы к Postgres.
package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"aikz/internal/auth"
	"aikz/internal/i18n"
)

var (
	ErrNotFound = errors.New("не найдено")
	ErrConflict = errors.New("уже существует")
)

const (
	StatusPending   = "pending"
	StatusPublished = "published"
	StatusRejected  = "rejected"

	sessionTTL = 30 * 24 * time.Hour

	// PasswordResetTTL — сколько действует ссылка из письма о сбросе пароля.
	PasswordResetTTL = time.Hour

	// EmailVerificationTTL — сколько действует ссылка для подтверждения почты.
	EmailVerificationTTL = 24 * time.Hour
)

type Store struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Store { return &Store{db: db} }

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ---------- пользователи и сессии ----------

type User struct {
	ID            int64  `json:"id"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	EmailVerified bool   `json:"emailVerified"`
	Lang          string `json:"-"` // язык писем
	PasswordHash  string `json:"-"`
}

func (u *User) Admin() bool { return u != nil && u.Role == "admin" }

// userCols — поля пользователя в порядке scanUser; u — псевдоним таблицы users.
const userCols = `u.id, u.email, u.name, u.role, u.email_verified_at IS NOT NULL, u.lang`

func scanUser(row pgx.Row, extra ...any) (*User, error) {
	u := &User{}
	err := row.Scan(append([]any{&u.ID, &u.Email, &u.Name, &u.Role, &u.EmailVerified, &u.Lang}, extra...)...)
	return u, notFound(err)
}

func (s *Store) CreateUser(ctx context.Context, email, name, hash, lang string) (*User, error) {
	u := &User{Email: email, Name: name, Role: "user", Lang: lang}
	err := s.db.QueryRow(ctx, `INSERT INTO users (email, name, password_hash, lang) VALUES ($1, $2, $3, $4) RETURNING id`,
		email, name, hash, lang).Scan(&u.ID)
	if isUnique(err) {
		return nil, ErrConflict
	}
	return u, err
}

// SetUserLang запоминает язык, на котором слать письма.
func (s *Store) SetUserLang(ctx context.Context, id int64, lang string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET lang = $2 WHERE id = $1 AND lang <> $2`, id, lang)
	return err
}

// EnsureAdmin заводит администратора из окружения или обновляет ему пароль и роль.
// Почту администратора, заданную в окружении, считаем подтверждённой.
func (s *Store) EnsureAdmin(ctx context.Context, email, hash string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO users (email, name, password_hash, role, email_verified_at)
		VALUES ($1, 'Администратор', $2, 'admin', now())
		ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash, role = 'admin',
			email_verified_at = COALESCE(users.email_verified_at, now())`, email, hash)
	return err
}

// UserByEmail возвращает пользователя вместе с хешем пароля. Для неизвестной
// почты — ErrNotFound и пустой, но не nil пользователь: вход проверяет хеш и тогда.
func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	var hash string
	u, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+`, u.password_hash FROM users u WHERE u.email = $1`, email), &hash)
	u.PasswordHash = hash
	return u, err
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.id = $1`, id))
}

// AdminEmails — адреса администраторов для уведомлений о модерации.
func (s *Store) AdminEmails(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT email FROM users WHERE role = 'admin' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Store) CreateSession(ctx context.Context, userID int64) (string, time.Time, error) {
	token := auth.NewToken()
	expires := time.Now().Add(sessionTTL)
	_, err := s.db.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		auth.TokenHash(token), userID, expires)
	return token, expires, err
}

func (s *Store) UserBySession(ctx context.Context, token string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, auth.TokenHash(token)))
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, auth.TokenHash(token))
	return err
}

// PurgeSessions удаляет истёкшие сессии и одноразовые ссылки из писем.
func (s *Store) PurgeSessions(ctx context.Context) error {
	for _, table := range []string{"sessions", "password_resets", "email_verifications"} {
		if _, err := s.db.Exec(ctx, `DELETE FROM `+table+` WHERE expires_at <= now()`); err != nil {
			return err
		}
	}
	return nil
}

// newOneTimeToken выдаёт токен для ссылки из письма и удаляет прежние токены
// пользователя в той же таблице: действует только последняя ссылка.
func (s *Store) newOneTimeToken(ctx context.Context, table string, userID int64, ttl time.Duration) (string, error) {
	token := auth.NewToken()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE user_id = $1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO `+table+` (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
			auth.TokenHash(token), userID, time.Now().Add(ttl))
		return err
	})
	return token, err
}

// CreateEmailVerification выдаёт токен для ссылки подтверждения почты.
func (s *Store) CreateEmailVerification(ctx context.Context, userID int64) (string, error) {
	return s.newOneTimeToken(ctx, "email_verifications", userID, EmailVerificationTTL)
}

// VerifyEmail гасит токен и отмечает почту подтверждённой.
// Неизвестный, использованный или истёкший токен — ErrNotFound.
func (s *Store) VerifyEmail(ctx context.Context, token string) (*User, error) {
	var u *User
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var userID int64
		err := tx.QueryRow(ctx, `DELETE FROM email_verifications WHERE token_hash = $1 AND expires_at > now() RETURNING user_id`,
			auth.TokenHash(token)).Scan(&userID)
		if err != nil {
			return notFound(err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM email_verifications WHERE user_id = $1`, userID); err != nil {
			return err
		}
		u, err = scanUser(tx.QueryRow(ctx, `UPDATE users u SET email_verified_at = COALESCE(email_verified_at, now())
			WHERE id = $1 RETURNING `+userCols, userID))
		return err
	})
	return u, err
}

// CreatePasswordReset выдаёт токен для ссылки сброса пароля. Действует только
// последняя ссылка: прежние токены пользователя удаляются.
func (s *Store) CreatePasswordReset(ctx context.Context, userID int64) (string, error) {
	return s.newOneTimeToken(ctx, "password_resets", userID, PasswordResetTTL)
}

// ResetPassword гасит токен и ставит новый пароль. Все сессии пользователя
// закрываются: если пароль сбрасывают из-за взлома, чужой вход не переживёт сброс.
// Ссылка пришла на почту, поэтому почта заодно считается подтверждённой.
// Неизвестный, использованный или истёкший токен — ErrNotFound.
func (s *Store) ResetPassword(ctx context.Context, token, hash string) (*User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// DELETE … RETURNING гасит токен атомарно: две вкладки с одной ссылкой не сбросят пароль дважды.
	var userID int64
	err = tx.QueryRow(ctx, `DELETE FROM password_resets WHERE token_hash = $1 AND expires_at > now() RETURNING user_id`,
		auth.TokenHash(token)).Scan(&userID)
	if err != nil {
		return nil, notFound(err)
	}
	u, err := scanUser(tx.QueryRow(ctx, `UPDATE users u SET password_hash = $2, email_verified_at = COALESCE(email_verified_at, now())
		WHERE id = $1 RETURNING `+userCols, userID, hash))
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, u.ID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM password_resets WHERE user_id = $1`, u.ID); err != nil {
		return nil, err
	}
	return u, tx.Commit(ctx)
}

// ---------- категории ----------

type Category struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Intro string `json:"intro"` // вступление на странице услуги
}

// translated — SQL-выражение: столбец на языке из параметра arg, а без перевода — русский.
func translated(col, arg string) string {
	return fmt.Sprintf(`COALESCE(NULLIF(CASE %[2]s WHEN 'kk' THEN %[1]s_kk WHEN 'en' THEN %[1]s_en END, ''), %[1]s)`, col, arg)
}

func (s *Store) Categories(ctx context.Context, lang string) ([]Category, error) {
	rows, err := s.db.Query(ctx, `SELECT slug, `+translated("name", "$1::text")+`, `+translated("intro", "$1::text")+`
		FROM categories ORDER BY position, name`, lang)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
}

// ---------- компании ----------

type Company struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	City        string `json:"city"`
	Website     string `json:"website"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Telegram    string `json:"telegram"`
	Instagram   string `json:"instagram"`
	FoundedYear *int   `json:"foundedYear"`
	Status      string `json:"status"`
	// ModerationNote — причина отказа от модератора. Видна только тем, кому видна
	// неопубликованная карточка: при публикации стирается.
	ModerationNote string `json:"moderationNote"`
	OwnerID        *int64 `json:"-"`
	// DraftStatus — есть ли правка на проверке; заполняется только для кабинета.
	DraftStatus string    `json:"draftStatus,omitempty"`
	Claimed     bool      `json:"claimed"` // у карточки есть представитель
	Categories  []string  `json:"categories"`
	Rating      float64   `json:"rating"`
	Reviews     int       `json:"reviews"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// CompanyFilter — пустые поля не участвуют в отборе.
type CompanyFilter struct {
	Status   string
	Query    string
	Category string
	City     string
	Slug     string
	ID       int64
	OwnerID  int64
}

func (s *Store) Companies(ctx context.Context, f CompanyFilter) ([]Company, error) {
	var where []string
	var args []any
	add := func(cond string, arg any) {
		args = append(args, arg)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if f.Status != "" {
		add(`c.status = ?`, f.Status)
	}
	if f.Query != "" {
		add(`(c.name ILIKE '%' || ? || '%' OR c.tagline ILIKE '%' || ? || '%' OR c.description ILIKE '%' || ? || '%'
			OR EXISTS (SELECT 1 FROM company_categories x JOIN categories k ON k.slug = x.category_slug
				WHERE x.company_id = c.id AND concat_ws(' ', k.name, k.name_kk, k.name_en) ILIKE '%' || ? || '%'))`,
			strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Query))
	}
	if f.Category != "" {
		add(`EXISTS (SELECT 1 FROM company_categories x WHERE x.company_id = c.id AND x.category_slug = ?)`, f.Category)
	}
	if f.City != "" {
		add(`c.city = ?`, f.City)
	}
	if f.Slug != "" {
		add(`c.slug = ?`, f.Slug)
	}
	if f.ID != 0 {
		add(`c.id = ?`, f.ID)
	}
	if f.OwnerID != 0 {
		add(`c.owner_id = ?`, f.OwnerID)
	}
	q := `SELECT c.id, c.slug, c.name, c.tagline, c.description, c.city, c.website, c.email, c.phone, c.telegram,
			c.instagram, c.founded_year, c.status, c.moderation_note, c.owner_id, c.created_at, c.updated_at,
			ARRAY(SELECT category_slug FROM company_categories x WHERE x.company_id = c.id ORDER BY 1),
			COALESCE((SELECT avg(rating)::float8 FROM reviews r WHERE r.company_id = c.id AND NOT r.hidden), 0) AS rating,
			(SELECT count(*) FROM reviews r WHERE r.company_id = c.id AND NOT r.hidden) AS reviews
		FROM companies c`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, ` AND `)
	}
	q += ` ORDER BY rating DESC, reviews DESC, c.name`
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Company{}
	for rows.Next() {
		var c Company
		if err := rows.Scan(&c.ID, &c.Slug, &c.Name, &c.Tagline, &c.Description, &c.City, &c.Website, &c.Email, &c.Phone,
			&c.Telegram, &c.Instagram, &c.FoundedYear, &c.Status, &c.ModerationNote, &c.OwnerID, &c.CreatedAt, &c.UpdatedAt, &c.Categories, &c.Rating, &c.Reviews); err != nil {
			return nil, err
		}
		c.Claimed = c.OwnerID != nil
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) Company(ctx context.Context, f CompanyFilter) (*Company, error) {
	list, err := s.Companies(ctx, f)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// City — город и его адрес: /cities/<slug>.
type City struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`  // как в карточках; по нему фильтруют
	Label string `json:"label"` // на языке страницы
}

// Cities — города опубликованных компаний, для фильтра и страниц городов.
func (s *Store) Cities(ctx context.Context, lang string) ([]City, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT city FROM companies WHERE status = 'published' AND city <> '' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := make([]City, 0, len(names))
	for _, name := range names {
		out = append(out, City{Slug: Slugify(name), Name: name, Label: i18n.City(lang, name)})
	}
	return out, err
}

// SaveCompany создаёт компанию (ID == 0) или обновляет её поля и категории.
// Статус и владельца при обновлении не трогает. Slug подбирает при создании.
func (s *Store) SaveCompany(ctx context.Context, c *Company) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return saveCompany(ctx, tx, c) })
}

func saveCompany(ctx context.Context, tx pgx.Tx, c *Company) error {
	if c.ID == 0 {
		base := Slugify(c.Name)
		c.Slug = base
		for n := 2; ; n++ {
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM companies WHERE slug = $1)`, c.Slug).Scan(&taken); err != nil {
				return err
			}
			if !taken {
				break
			}
			c.Slug = fmt.Sprintf("%s-%d", base, n)
		}
		err := tx.QueryRow(ctx, `INSERT INTO companies (slug, name, tagline, description, city, website, email, phone,
				telegram, instagram, founded_year, status, owner_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id, created_at, updated_at`,
			c.Slug, c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram, c.Instagram,
			c.FoundedYear, c.Status, c.OwnerID).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
		if err != nil {
			return err
		}
	} else {
		tag, err := tx.Exec(ctx, `UPDATE companies SET name = $2, tagline = $3, description = $4, city = $5, website = $6,
				email = $7, phone = $8, telegram = $9, instagram = $10, founded_year = $11, updated_at = now() WHERE id = $1`,
			c.ID, c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram, c.Instagram, c.FoundedYear)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM company_categories WHERE company_id = $1`, c.ID); err != nil {
			return err
		}
	}
	for _, slug := range c.Categories {
		if _, err := tx.Exec(ctx, `INSERT INTO company_categories (company_id, category_slug) VALUES ($1, $2)
			ON CONFLICT DO NOTHING`, c.ID, slug); err != nil {
			return err
		}
	}
	return nil
}

// ---------- правки опубликованных карточек ----------

// CompanyFields — то, что представитель может поменять в карточке.
type CompanyFields struct {
	Name        string   `json:"name"`
	Tagline     string   `json:"tagline"`
	Description string   `json:"description"`
	City        string   `json:"city"`
	Website     string   `json:"website"`
	Email       string   `json:"email"`
	Phone       string   `json:"phone"`
	Telegram    string   `json:"telegram"`
	Instagram   string   `json:"instagram"`
	FoundedYear *int     `json:"foundedYear"`
	Categories  []string `json:"categories"`
}

func (c *Company) Fields() CompanyFields {
	return CompanyFields{c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram,
		c.Instagram, c.FoundedYear, slices.Clone(c.Categories)}
}

func (f CompanyFields) applyTo(c *Company) {
	c.Name, c.Tagline, c.Description, c.City = f.Name, f.Tagline, f.Description, f.City
	c.Website, c.Email, c.Phone, c.Telegram, c.Instagram = f.Website, f.Email, f.Phone, f.Telegram, f.Instagram
	c.FoundedYear, c.Categories = f.FoundedYear, slices.Clone(f.Categories)
}

// Equal сравнивает поля; порядок категорий не важен.
func (f CompanyFields) Equal(o CompanyFields) bool {
	a, b := slices.Clone(f.Categories), slices.Clone(o.Categories)
	slices.Sort(a)
	slices.Sort(b)
	sameYear := (f.FoundedYear == nil) == (o.FoundedYear == nil) && (f.FoundedYear == nil || *f.FoundedYear == *o.FoundedYear)
	return sameYear && slices.Equal(a, b) && f.Name == o.Name && f.Tagline == o.Tagline && f.Description == o.Description &&
		f.City == o.City && f.Website == o.Website && f.Email == o.Email && f.Phone == o.Phone && f.Telegram == o.Telegram &&
		f.Instagram == o.Instagram
}

// Draft — правка карточки на проверке (pending) или отклонённая (rejected).
type Draft struct {
	Fields CompanyFields `json:"fields"`
	Status string        `json:"status"`
	Note   string        `json:"note"` // причина последнего отказа
	At     time.Time     `json:"at"`
}

// Draft — правка карточки; ErrNotFound, если правки нет.
func (s *Store) Draft(ctx context.Context, companyID int64) (*Draft, error) {
	d := &Draft{}
	err := s.db.QueryRow(ctx, `SELECT draft, draft_status, draft_note, draft_at FROM companies WHERE id = $1 AND draft IS NOT NULL`,
		companyID).Scan(&d.Fields, &d.Status, &d.Note, &d.At)
	return d, notFound(err)
}

// SubmitDraft кладёт правку на проверку. Прежнюю причину отказа оставляет для модератора.
func (s *Store) SubmitDraft(ctx context.Context, companyID int64, f CompanyFields) error {
	tag, err := s.db.Exec(ctx, `UPDATE companies SET draft = $2, draft_status = 'pending', draft_at = now() WHERE id = $1`,
		companyID, f)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) DiscardDraft(ctx context.Context, companyID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE companies SET draft = NULL, draft_status = NULL, draft_note = '', draft_at = NULL
		WHERE id = $1`, companyID)
	return err
}

// ErrStale — правку успели изменить, пока модератор её смотрел.
var ErrStale = errors.New("правка изменилась")

// ResolveDraft одобряет или отклоняет правку, поданную в момент at. Одобрение
// переносит её в карточку; отказ оставляет правку представителю вместе с причиной.
func (s *Store) ResolveDraft(ctx context.Context, companyID int64, at time.Time, approve bool, note string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var f CompanyFields
		var draftAt time.Time
		err := tx.QueryRow(ctx, `SELECT draft, draft_at FROM companies WHERE id = $1 AND draft_status = 'pending' FOR UPDATE`,
			companyID).Scan(&f, &draftAt)
		if err != nil {
			return notFound(err)
		}
		if !draftAt.Equal(at) {
			return ErrStale
		}
		if !approve {
			_, err := tx.Exec(ctx, `UPDATE companies SET draft_status = 'rejected', draft_note = $2 WHERE id = $1`, companyID, note)
			return err
		}
		c := &Company{ID: companyID}
		f.applyTo(c)
		if err := saveCompany(ctx, tx, c); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE companies SET draft = NULL, draft_status = NULL, draft_note = '', draft_at = NULL
			WHERE id = $1`, companyID)
		return err
	})
}

// DraftReview — правка в очереди модерации рядом с текущей версией карточки.
type DraftReview struct {
	Company Company `json:"company"`
	Draft   Draft   `json:"draft"`
}

func (s *Store) PendingDrafts(ctx context.Context) ([]DraftReview, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM companies WHERE draft_status = 'pending' ORDER BY draft_at`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := []DraftReview{}
	for _, id := range ids {
		c, err := s.Company(ctx, CompanyFilter{ID: id})
		if err != nil {
			return nil, err
		}
		d, err := s.Draft(ctx, id)
		if errors.Is(err, ErrNotFound) { // правку успели убрать
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, DraftReview{Company: *c, Draft: *d})
	}
	return out, nil
}

// SetCompanyStatus меняет статус карточки. Публикация стирает причину отказа,
// отказ записывает note; возврат на модерацию оставляет прежнюю причину,
// чтобы модератор видел, что просил поправить.
func (s *Store) SetCompanyStatus(ctx context.Context, id int64, status, note string) error {
	tag, err := s.db.Exec(ctx, `UPDATE companies SET status = $2, updated_at = now(),
		moderation_note = CASE $2 WHEN 'published' THEN '' WHEN 'rejected' THEN $3 ELSE moderation_note END
		WHERE id = $1`, id, status, note)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) DeleteCompany(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM companies WHERE id = $1`, id)
	return err
}

// ---------- заявки ----------

type Request struct {
	ID          int64     `json:"id"`
	CompanyID   int64     `json:"companyId"`
	CompanyName string    `json:"companyName"`
	CompanySlug string    `json:"companySlug"`
	Name        string    `json:"name"`
	Contact     string    `json:"contact"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (s *Store) CreateRequest(ctx context.Context, companyID int64, userID *int64, name, contact, message string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO requests (company_id, user_id, name, contact, message) VALUES ($1, $2, $3, $4, $5)`,
		companyID, userID, name, contact, message)
	return err
}

// Requests отбирает заявки: where — условие по r (заявка) и c (компания).
func (s *Store) requests(ctx context.Context, where string, args ...any) ([]Request, error) {
	rows, err := s.db.Query(ctx, `SELECT r.id, r.company_id, c.name, c.slug, r.name, r.contact, r.message, r.created_at
		FROM requests r JOIN companies c ON c.id = r.company_id WHERE `+where+` ORDER BY r.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Request])
	if out == nil {
		out = []Request{}
	}
	return out, err
}

// RequestsToOwner — входящие заявки компаний представителя.
func (s *Store) RequestsToOwner(ctx context.Context, ownerID int64) ([]Request, error) {
	return s.requests(ctx, `c.owner_id = $1`, ownerID)
}

// RequestsByUser — заявки, которые пользователь отправил сам.
func (s *Store) RequestsByUser(ctx context.Context, userID int64) ([]Request, error) {
	return s.requests(ctx, `r.user_id = $1`, userID)
}

func (s *Store) AllRequests(ctx context.Context) ([]Request, error) {
	return s.requests(ctx, `true`)
}

// Outreach — компания без представителя и без почты, которой оставили заявки.
// Узнать о них она может, только если администратор напишет ей сам, например в Direct.
type Outreach struct {
	CompanyID   int64     `json:"companyId"`
	CompanySlug string    `json:"companySlug"`
	CompanyName string    `json:"companyName"`
	Instagram   string    `json:"instagram"`
	Telegram    string    `json:"telegram"`
	Phone       string    `json:"phone"`
	Website     string    `json:"website"`
	InviteToken string    `json:"inviteToken"`
	Total       int       `json:"total"` // все заявки компании
	Fresh       int       `json:"fresh"` // о которых компании ещё не сообщили
	Since       time.Time `json:"since"` // самая ранняя из несообщённых
}

// OutreachQueue — компании, которым пора написать о заявках, от давних к свежим.
// Карточкам без кода приглашения выдаёт код: его отправляют в сообщении.
func (s *Store) OutreachQueue(ctx context.Context) ([]Outreach, error) {
	rows, err := s.db.Query(ctx, `SELECT c.id, c.slug, c.name, c.instagram, c.telegram, c.phone, c.website, c.invite_token,
			count(*), count(*) FILTER (WHERE r.relayed_at IS NULL), min(r.created_at) FILTER (WHERE r.relayed_at IS NULL)
		FROM companies c JOIN requests r ON r.company_id = c.id
		WHERE c.owner_id IS NULL AND c.email = '' AND c.status = 'published'
		GROUP BY c.id
		HAVING count(*) FILTER (WHERE r.relayed_at IS NULL) > 0
		ORDER BY 11`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Outreach])
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].InviteToken != "" {
			continue
		}
		// NULLIF: если код успели выдать параллельно, остаётся прежний.
		err := s.db.QueryRow(ctx, `UPDATE companies SET invite_token = COALESCE(NULLIF(invite_token, ''), $2)
			WHERE id = $1 RETURNING invite_token`, out[i].CompanyID, auth.NewToken()).Scan(&out[i].InviteToken)
		if err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []Outreach{}
	}
	return out, nil
}

// MarkRelayed отмечает, что компании сообщили обо всех её заявках на этот момент.
func (s *Store) MarkRelayed(ctx context.Context, companyID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE requests SET relayed_at = now() WHERE company_id = $1 AND relayed_at IS NULL`, companyID)
	return err
}

// ---------- отзывы ----------

type Review struct {
	ID          int64      `json:"id"`
	CompanyID   int64      `json:"companyId"`
	CompanyName string     `json:"companyName"`
	CompanySlug string     `json:"companySlug"`
	UserID      int64      `json:"-"`
	Author      string     `json:"author"`
	Rating      int        `json:"rating"`
	Body        string     `json:"body"`
	Verified    bool       `json:"verified"`
	Hidden      bool       `json:"hidden"`
	Reply       string     `json:"reply"`
	RepliedAt   *time.Time `json:"repliedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	Mine        bool       `json:"mine"`
}

// UpsertReview сохраняет отзыв пользователя; повторный отзыв заменяет прежний.
// verified ставится, если пользователь оставлял компании заявку.
func (s *Store) UpsertReview(ctx context.Context, companyID, userID int64, rating int, body string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO reviews (company_id, user_id, rating, body, verified)
		VALUES ($1, $2, $3, $4, EXISTS (SELECT 1 FROM requests q WHERE q.company_id = $1 AND q.user_id = $2))
		ON CONFLICT (company_id, user_id) DO UPDATE
		SET rating = EXCLUDED.rating, body = EXCLUDED.body, verified = EXCLUDED.verified, created_at = now()`,
		companyID, userID, rating, body)
	return err
}

func (s *Store) reviews(ctx context.Context, where string, args ...any) ([]Review, error) {
	rows, err := s.db.Query(ctx, `SELECT r.id, r.company_id, c.name, c.slug, r.user_id, u.name, r.rating, r.body, r.verified,
			r.hidden, r.reply, r.replied_at, r.created_at
		FROM reviews r JOIN users u ON u.id = r.user_id JOIN companies c ON c.id = r.company_id
		WHERE `+where+` ORDER BY r.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Review{}
	for rows.Next() {
		var r Review
		if err := rows.Scan(&r.ID, &r.CompanyID, &r.CompanyName, &r.CompanySlug, &r.UserID, &r.Author, &r.Rating, &r.Body,
			&r.Verified, &r.Hidden, &r.Reply, &r.RepliedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CompanyReviews — видимые отзывы компании.
func (s *Store) CompanyReviews(ctx context.Context, companyID int64) ([]Review, error) {
	return s.reviews(ctx, `r.company_id = $1 AND NOT r.hidden`, companyID)
}

func (s *Store) AllReviews(ctx context.Context) ([]Review, error) {
	return s.reviews(ctx, `true`)
}

func (s *Store) Review(ctx context.Context, id int64) (*Review, error) {
	list, err := s.reviews(ctx, `r.id = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

func (s *Store) ReplyReview(ctx context.Context, id int64, reply string) error {
	_, err := s.db.Exec(ctx, `UPDATE reviews SET reply = $2, replied_at = CASE WHEN $2 = '' THEN NULL ELSE now() END
		WHERE id = $1`, id, reply)
	return err
}

func (s *Store) SetReviewHidden(ctx context.Context, id int64, hidden bool) error {
	_, err := s.db.Exec(ctx, `UPDATE reviews SET hidden = $2 WHERE id = $1`, id, hidden)
	return err
}

// ---------- заявки на карточку ----------

type Claim struct {
	ID          int64     `json:"id"`
	CompanyID   int64     `json:"companyId"`
	CompanyName string    `json:"companyName"`
	CompanySlug string    `json:"companySlug"`
	UserName    string    `json:"userName"`
	UserEmail   string    `json:"userEmail"`
	Comment     string    `json:"comment"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (s *Store) CreateClaim(ctx context.Context, companyID, userID int64, comment string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO claims (company_id, user_id, comment) VALUES ($1, $2, $3)
		ON CONFLICT (company_id, user_id) DO UPDATE SET comment = EXCLUDED.comment, status = 'pending', created_at = now()`,
		companyID, userID, comment)
	return err
}

func (s *Store) PendingClaims(ctx context.Context) ([]Claim, error) {
	rows, err := s.db.Query(ctx, `SELECT k.id, k.company_id, c.name, c.slug, u.name, u.email, k.comment, k.created_at
		FROM claims k JOIN companies c ON c.id = k.company_id JOIN users u ON u.id = k.user_id
		WHERE k.status = 'pending' ORDER BY k.created_at`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Claim])
	if out == nil {
		out = []Claim{}
	}
	return out, err
}

// ResolveClaim одобряет или отклоняет заявку. Одобрение делает автора
// представителем компании и отклоняет остальные заявки на неё.
func (s *Store) ResolveClaim(ctx context.Context, id int64, approve bool) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var companyID, userID int64
		err := tx.QueryRow(ctx, `SELECT company_id, user_id FROM claims WHERE id = $1 AND status = 'pending' FOR UPDATE`, id).
			Scan(&companyID, &userID)
		if err != nil {
			return notFound(err)
		}
		if !approve {
			_, err := tx.Exec(ctx, `UPDATE claims SET status = 'rejected' WHERE id = $1`, id)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE companies SET owner_id = $2, invite_token = '' WHERE id = $1`, companyID, userID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE claims SET status = CASE WHEN id = $1 THEN 'approved' ELSE 'rejected' END
			WHERE company_id = $2 AND status = 'pending'`, id, companyID)
		return err
	})
}

// ErrBadInvite — код приглашения не подошёл: неверный, уже использован или у карточки есть представитель.
var ErrBadInvite = errors.New("код приглашения не подошёл")

// ClaimByInvite делает пользователя представителем карточки по коду из приглашения.
// Код одноразовый; остальные заявки на карточку отклоняются.
func (s *Store) ClaimByInvite(ctx context.Context, companyID, userID int64, token, comment string) error {
	if token == "" {
		return ErrBadInvite
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE companies SET owner_id = $2, invite_token = ''
			WHERE id = $1 AND owner_id IS NULL AND invite_token <> '' AND invite_token = $3`, companyID, userID, token)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrBadInvite
		}
		if _, err := tx.Exec(ctx, `UPDATE claims SET status = 'rejected' WHERE company_id = $1 AND status = 'pending'`, companyID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO claims (company_id, user_id, comment, status) VALUES ($1, $2, $3, 'approved')
			ON CONFLICT (company_id, user_id) DO UPDATE SET comment = EXCLUDED.comment, status = 'approved', created_at = now()`,
			companyID, userID, comment)
		return err
	})
}

// ---------- новости ----------

type Source struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Topical bool   `json:"topical"`
	Enabled bool   `json:"enabled"`
}

func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, url, topical, enabled FROM news_sources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Source])
	if out == nil {
		out = []Source{}
	}
	return out, err
}

func (s *Store) AddSource(ctx context.Context, name, url string, topical bool) error {
	_, err := s.db.Exec(ctx, `INSERT INTO news_sources (name, url, topical) VALUES ($1, $2, $3)`, name, url, topical)
	if isUnique(err) {
		return ErrConflict
	}
	return err
}

func (s *Store) DeleteSource(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM news_sources WHERE id = $1`, id)
	return err
}

type News struct {
	ID          int64     `json:"id"`
	Source      string    `json:"source"`
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	PublishedAt time.Time `json:"publishedAt"`
	Hidden      bool      `json:"hidden"`
}

// KnownNews возвращает те из urls, что уже есть в базе.
func (s *Store) KnownNews(ctx context.Context, urls []string) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT url FROM news WHERE url = ANY($1)`, urls)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	known := make(map[string]bool, len(list))
	for _, u := range list {
		known[u] = true
	}
	return known, err
}

// NewsText — заголовок и резюме статьи. Пустой перевод — в ленте будет русский текст.
type NewsText struct {
	Title, Summary     string
	TitleKK, SummaryKK string
	TitleEN, SummaryEN string
}

func (s *Store) AddNews(ctx context.Context, sourceID int64, url string, t NewsText, published time.Time, relevant bool) error {
	_, err := s.db.Exec(ctx, `INSERT INTO news (source_id, url, title, summary, published_at, relevant, title_kk, summary_kk, title_en, summary_en)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (url) DO NOTHING`,
		sourceID, url, t.Title, t.Summary, published, relevant, t.TitleKK, t.SummaryKK, t.TitleEN, t.SummaryEN)
	return err
}

// ListNews — лента по убыванию даты. withHidden — для админки.
func (s *Store) ListNews(ctx context.Context, lang string, offset, limit int, withHidden bool) ([]News, error) {
	rows, err := s.db.Query(ctx, `SELECT n.id, s.name, n.url, `+translated("n.title", "$4::text")+`, `+translated("n.summary", "$4::text")+`,
			n.published_at, n.hidden
		FROM news n JOIN news_sources s ON s.id = n.source_id
		WHERE n.relevant AND (NOT n.hidden OR $3)
		ORDER BY n.published_at DESC, n.id DESC OFFSET $1 LIMIT $2`, offset, limit, withHidden, lang)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[News])
	if out == nil {
		out = []News{}
	}
	return out, err
}

func (s *Store) SetNewsHidden(ctx context.Context, id int64, hidden bool) error {
	_, err := s.db.Exec(ctx, `UPDATE news SET hidden = $2 WHERE id = $1`, id, hidden)
	return err
}
