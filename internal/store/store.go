// Package store — все запросы к Postgres.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"aikz/internal/auth"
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
	ID           int64  `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	PasswordHash string `json:"-"`
}

func (u *User) Admin() bool { return u != nil && u.Role == "admin" }

func (s *Store) CreateUser(ctx context.Context, email, name, hash string) (*User, error) {
	u := &User{Email: email, Name: name, Role: "user"}
	err := s.db.QueryRow(ctx, `INSERT INTO users (email, name, password_hash) VALUES ($1, $2, $3) RETURNING id`,
		email, name, hash).Scan(&u.ID)
	if isUnique(err) {
		return nil, ErrConflict
	}
	return u, err
}

// EnsureAdmin заводит администратора из окружения или обновляет ему пароль и роль.
func (s *Store) EnsureAdmin(ctx context.Context, email, hash string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO users (email, name, password_hash, role) VALUES ($1, 'Администратор', $2, 'admin')
		ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash, role = 'admin'`, email, hash)
	return err
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	u := &User{}
	err := s.db.QueryRow(ctx, `SELECT id, email, name, role, password_hash FROM users WHERE email = $1`, email).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.PasswordHash)
	return u, notFound(err)
}

func (s *Store) CreateSession(ctx context.Context, userID int64) (string, time.Time, error) {
	token := auth.NewToken()
	expires := time.Now().Add(sessionTTL)
	_, err := s.db.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		auth.TokenHash(token), userID, expires)
	return token, expires, err
}

func (s *Store) UserBySession(ctx context.Context, token string) (*User, error) {
	u := &User{}
	err := s.db.QueryRow(ctx, `SELECT u.id, u.email, u.name, u.role FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, auth.TokenHash(token)).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role)
	return u, notFound(err)
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, auth.TokenHash(token))
	return err
}

// PurgeSessions удаляет истёкшие сессии и ссылки сброса пароля.
func (s *Store) PurgeSessions(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `DELETE FROM password_resets WHERE expires_at <= now()`)
	return err
}

// CreatePasswordReset выдаёт токен для ссылки сброса пароля. Действует только
// последняя ссылка: прежние токены пользователя удаляются.
func (s *Store) CreatePasswordReset(ctx context.Context, userID int64) (string, error) {
	token := auth.NewToken()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM password_resets WHERE user_id = $1`, userID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		auth.TokenHash(token), userID, time.Now().Add(PasswordResetTTL)); err != nil {
		return "", err
	}
	return token, tx.Commit(ctx)
}

// ResetPassword гасит токен и ставит новый пароль. Все сессии пользователя
// закрываются: если пароль сбрасывают из-за взлома, чужой вход не переживёт сброс.
// Неизвестный, использованный или истёкший токен — ErrNotFound.
func (s *Store) ResetPassword(ctx context.Context, token, hash string) (*User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// DELETE … RETURNING гасит токен атомарно: две вкладки с одной ссылкой не сбросят пароль дважды.
	u := &User{}
	err = tx.QueryRow(ctx, `DELETE FROM password_resets WHERE token_hash = $1 AND expires_at > now() RETURNING user_id`,
		auth.TokenHash(token)).Scan(&u.ID)
	if err != nil {
		return nil, notFound(err)
	}
	err = tx.QueryRow(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1 RETURNING email, name, role`, u.ID, hash).
		Scan(&u.Email, &u.Name, &u.Role)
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
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.db.Query(ctx, `SELECT slug, name FROM categories ORDER BY position, name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
}

// ---------- компании ----------

type Company struct {
	ID          int64     `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Tagline     string    `json:"tagline"`
	Description string    `json:"description"`
	City        string    `json:"city"`
	Website     string    `json:"website"`
	Email       string    `json:"email"`
	Phone       string    `json:"phone"`
	Telegram    string    `json:"telegram"`
	FoundedYear *int      `json:"foundedYear"`
	Status      string    `json:"status"`
	OwnerID     *int64    `json:"-"`
	Claimed     bool      `json:"claimed"` // у карточки есть представитель
	Categories  []string  `json:"categories"`
	Rating      float64   `json:"rating"`
	Reviews     int       `json:"reviews"`
	CreatedAt   time.Time `json:"createdAt"`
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
		add(`(c.name ILIKE '%' || ? || '%' OR c.tagline ILIKE '%' || ? || '%' OR c.description ILIKE '%' || ? || '%')`,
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
			c.founded_year, c.status, c.owner_id, c.created_at,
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
			&c.Telegram, &c.FoundedYear, &c.Status, &c.OwnerID, &c.CreatedAt, &c.Categories, &c.Rating, &c.Reviews); err != nil {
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

// Cities — города опубликованных компаний, для фильтра.
func (s *Store) Cities(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT city FROM companies WHERE status = 'published' AND city <> '' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if out == nil {
		out = []string{}
	}
	return out, err
}

// SaveCompany создаёт компанию (ID == 0) или обновляет её поля и категории.
// Статус и владельца при обновлении не трогает. Slug подбирает при создании.
func (s *Store) SaveCompany(ctx context.Context, c *Company) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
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
					telegram, founded_year, status, owner_id)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id, created_at`,
				c.Slug, c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram, c.FoundedYear,
				c.Status, c.OwnerID).Scan(&c.ID, &c.CreatedAt)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE companies SET name = $2, tagline = $3, description = $4, city = $5, website = $6,
					email = $7, phone = $8, telegram = $9, founded_year = $10, updated_at = now() WHERE id = $1`,
				c.ID, c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram, c.FoundedYear)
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
	})
}

func (s *Store) SetCompanyStatus(ctx context.Context, id int64, status string) error {
	tag, err := s.db.Exec(ctx, `UPDATE companies SET status = $2, updated_at = now() WHERE id = $1`, id, status)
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
		if _, err := tx.Exec(ctx, `UPDATE companies SET owner_id = $2 WHERE id = $1`, companyID, userID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE claims SET status = CASE WHEN id = $1 THEN 'approved' ELSE 'rejected' END
			WHERE company_id = $2 AND status = 'pending'`, id, companyID)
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

func (s *Store) AddNews(ctx context.Context, sourceID int64, url, title, summary string, published time.Time, relevant bool) error {
	_, err := s.db.Exec(ctx, `INSERT INTO news (source_id, url, title, summary, published_at, relevant)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (url) DO NOTHING`, sourceID, url, title, summary, published, relevant)
	return err
}

// ListNews — лента по убыванию даты. withHidden — для админки.
func (s *Store) ListNews(ctx context.Context, offset, limit int, withHidden bool) ([]News, error) {
	rows, err := s.db.Query(ctx, `SELECT n.id, s.name, n.url, n.title, n.summary, n.published_at, n.hidden
		FROM news n JOIN news_sources s ON s.id = n.source_id
		WHERE n.relevant AND (NOT n.hidden OR $3)
		ORDER BY n.published_at DESC, n.id DESC OFFSET $1 LIMIT $2`, offset, limit, withHidden)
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
