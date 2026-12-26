// Package store contains all Postgres queries.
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

	// PasswordResetTTL is how long a password reset link is valid.
	PasswordResetTTL = time.Hour

	// EmailVerificationTTL is how long an email verification link is valid.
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

// ---------- users and sessions ----------

type User struct {
	ID            int64  `json:"id"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	EmailVerified bool   `json:"emailVerified"`
	Lang          string `json:"-"` // email language
	PasswordHash  string `json:"-"`
}

func (u *User) Admin() bool { return u != nil && u.Role == "admin" }

// userCols lists user columns in scanUser order; u is the alias of the users table.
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

// SetUserLang remembers the language to send emails in.
func (s *Store) SetUserLang(ctx context.Context, id int64, lang string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET lang = $2 WHERE id = $1 AND lang <> $2`, id, lang)
	return err
}

// EnsureAdmin creates the administrator from the environment or updates their password and role.
// The administrator email set in the environment counts as verified.
func (s *Store) EnsureAdmin(ctx context.Context, email, hash string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO users (email, name, password_hash, role, email_verified_at)
		VALUES ($1, 'Администратор', $2, 'admin', now())
		ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash, role = 'admin',
			email_verified_at = COALESCE(users.email_verified_at, now())`, email, hash)
	return err
}

// UserByEmail returns a user with the password hash. For an unknown email
// it returns ErrNotFound and an empty but non-nil user: sign-in checks the hash even then.
func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	var hash string
	u, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+`, u.password_hash FROM users u WHERE u.email = $1`, email), &hash)
	u.PasswordHash = hash
	return u, err
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.id = $1`, id))
}

// AdminEmails lists administrator addresses for moderation notifications.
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

// PurgeSessions deletes expired sessions and one-time email links.
func (s *Store) PurgeSessions(ctx context.Context) error {
	for _, table := range []string{"sessions", "password_resets", "email_verifications"} {
		if _, err := s.db.Exec(ctx, `DELETE FROM `+table+` WHERE expires_at <= now()`); err != nil {
			return err
		}
	}
	return nil
}

// newOneTimeToken issues a token for an email link and deletes the user's previous tokens
// in the same table: only the latest link is valid.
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

// CreateEmailVerification issues a token for an email verification link.
func (s *Store) CreateEmailVerification(ctx context.Context, userID int64) (string, error) {
	return s.newOneTimeToken(ctx, "email_verifications", userID, EmailVerificationTTL)
}

// VerifyEmail consumes the token and marks the email as verified.
// An unknown, used or expired token gives ErrNotFound.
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

// CreatePasswordReset issues a token for a password reset link. Only the latest
// link is valid: the user's previous tokens are deleted.
func (s *Store) CreatePasswordReset(ctx context.Context, userID int64) (string, error) {
	return s.newOneTimeToken(ctx, "password_resets", userID, PasswordResetTTL)
}

// ResetPassword consumes the token and sets a new password. All of the user's sessions
// are closed: if the reset follows a break-in, the intruder's session won't survive it.
// The link came by email, so the email also counts as verified.
// An unknown, used or expired token gives ErrNotFound.
func (s *Store) ResetPassword(ctx context.Context, token, hash string) (*User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// DELETE … RETURNING consumes the token atomically: two tabs with one link can't reset the password twice.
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

// ---------- categories ----------

type Category struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Intro string `json:"intro"` // intro on the service page
}

// translated is an SQL expression: the column in the language from parameter arg, or Russian if there is no translation.
func translated(col, arg string) string {
	return fmt.Sprintf(`COALESCE(NULLIF(CASE %[2]s WHEN 'kk' THEN %[1]s_kk WHEN 'en' THEN %[1]s_en
		WHEN 'th' THEN %[1]s_th WHEN 'zh' THEN %[1]s_zh END, ''), %[1]s)`, col, arg)
}

func (s *Store) Categories(ctx context.Context, lang string) ([]Category, error) {
	rows, err := s.db.Query(ctx, `SELECT slug, `+translated("name", "$1::text")+`, `+translated("intro", "$1::text")+`
		FROM categories ORDER BY position, name`, lang)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
}

// ---------- companies ----------

type Company struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	// TextLang is the language of Tagline and Description; empty if not detected yet.
	TextLang string `json:"textLang,omitempty"`
	// Translation is the machine translation into CompanyFilter.Lang. It is separate from the original
	// so that it can't get into the edit form and be saved over the original.
	Translation *Text  `json:"translation,omitempty"`
	City        string `json:"city"`
	Website     string `json:"website"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Telegram    string `json:"telegram"`
	Instagram   string `json:"instagram"`
	Status      string `json:"status"`
	// ModerationNote is the moderator's rejection reason. Only those who can see
	// the unpublished profile see it: it is cleared on publication.
	ModerationNote string `json:"moderationNote"`
	OwnerID        *int64 `json:"-"`
	// DraftStatus tells whether an edit is under review; filled in only for the dashboard.
	DraftStatus string    `json:"draftStatus,omitempty"`
	Claimed     bool      `json:"claimed"` // the profile has a representative
	Categories  []string  `json:"categories"`
	Rating      float64   `json:"rating"`
	Reviews     int       `json:"reviews"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Shown is the text for the reader: the translation, or the original if there is none.
func (c *Company) Shown() Text {
	if c.Translation != nil {
		return *c.Translation
	}
	return Text{c.Tagline, c.Description}
}

// CompanyFilter: empty fields are not used for filtering.
type CompanyFilter struct {
	Status   string
	Query    string
	Category string
	City     string
	Slug     string
	ID       int64
	OwnerID  int64
	Lang     string // language to translate into; doesn't affect filtering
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
			OR EXISTS (SELECT 1 FROM company_translations y WHERE y.company_id = c.id AND y.source = `+textSource+`
				AND (y.tagline ILIKE '%' || ? || '%' OR y.description ILIKE '%' || ? || '%'))
			OR EXISTS (SELECT 1 FROM company_categories x JOIN categories k ON k.slug = x.category_slug
				WHERE x.company_id = c.id AND concat_ws(' ', k.name, k.name_kk, k.name_en, k.name_th, k.name_zh) ILIKE '%' || ? || '%'))`,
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
	args = append(args, f.Lang)
	q := `SELECT c.id, c.slug, c.name, c.tagline, c.description, c.city, c.website, c.email, c.phone, c.telegram,
			c.instagram, c.status, c.moderation_note, c.owner_id, c.created_at, c.updated_at,
			ARRAY(SELECT category_slug FROM company_categories x WHERE x.company_id = c.id ORDER BY 1),
			COALESCE((SELECT avg(rating)::float8 FROM reviews r WHERE r.company_id = c.id AND NOT r.hidden), 0) AS rating,
			(SELECT count(*) FROM reviews r WHERE r.company_id = c.id AND NOT r.hidden) AS reviews,
			CASE WHEN c.translated_source = ` + textSource + ` THEN c.text_lang ELSE '' END, t.tagline, t.description
		FROM companies c LEFT JOIN company_translations t
			ON t.company_id = c.id AND t.source = ` + textSource + ` AND t.lang = $` + fmt.Sprint(len(args))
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
		var tagline, description *string
		if err := rows.Scan(&c.ID, &c.Slug, &c.Name, &c.Tagline, &c.Description, &c.City, &c.Website, &c.Email, &c.Phone,
			&c.Telegram, &c.Instagram, &c.Status, &c.ModerationNote, &c.OwnerID, &c.CreatedAt, &c.UpdatedAt, &c.Categories, &c.Rating, &c.Reviews,
			&c.TextLang, &tagline, &description); err != nil {
			return nil, err
		}
		c.Claimed = c.OwnerID != nil
		if tagline != nil && description != nil {
			c.Translation = &Text{*tagline, *description}
		}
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

// City is a city and its path: /cities/<slug>.
type City struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`  // as in profiles; used for filtering
	Label string `json:"label"` // in the page language
}

// Cities lists the cities of published companies, for the filter and city pages.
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

// SaveCompany creates a company (ID == 0) or updates its fields and categories.
// An update doesn't touch the status and owner. The slug is chosen on creation.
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
				telegram, instagram, status, owner_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id, created_at, updated_at`,
			c.Slug, c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram, c.Instagram,
			c.Status, c.OwnerID).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
		if err != nil {
			return err
		}
	} else {
		tag, err := tx.Exec(ctx, `UPDATE companies SET name = $2, tagline = $3, description = $4, city = $5, website = $6,
				email = $7, phone = $8, telegram = $9, instagram = $10, updated_at = now() WHERE id = $1`,
			c.ID, c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram, c.Instagram)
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

// ---------- edits of published profiles ----------

// CompanyFields is what a representative can change in a profile.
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
	Categories  []string `json:"categories"`
}

func (c *Company) Fields() CompanyFields {
	return CompanyFields{c.Name, c.Tagline, c.Description, c.City, c.Website, c.Email, c.Phone, c.Telegram,
		c.Instagram, slices.Clone(c.Categories)}
}

func (f CompanyFields) applyTo(c *Company) {
	c.Name, c.Tagline, c.Description, c.City = f.Name, f.Tagline, f.Description, f.City
	c.Website, c.Email, c.Phone, c.Telegram, c.Instagram = f.Website, f.Email, f.Phone, f.Telegram, f.Instagram
	c.Categories = slices.Clone(f.Categories)
}

// Equal compares the fields; the order of categories doesn't matter.
func (f CompanyFields) Equal(o CompanyFields) bool {
	a, b := slices.Clone(f.Categories), slices.Clone(o.Categories)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b) && f.Name == o.Name && f.Tagline == o.Tagline && f.Description == o.Description &&
		f.City == o.City && f.Website == o.Website && f.Email == o.Email && f.Phone == o.Phone && f.Telegram == o.Telegram &&
		f.Instagram == o.Instagram
}

// Draft is a profile edit under review (pending) or rejected.
type Draft struct {
	Fields CompanyFields `json:"fields"`
	Status string        `json:"status"`
	Note   string        `json:"note"` // reason for the last rejection
	At     time.Time     `json:"at"`
}

// Draft returns a profile edit; ErrNotFound if there is none.
func (s *Store) Draft(ctx context.Context, companyID int64) (*Draft, error) {
	d := &Draft{}
	err := s.db.QueryRow(ctx, `SELECT draft, draft_status, draft_note, draft_at FROM companies WHERE id = $1 AND draft IS NOT NULL`,
		companyID).Scan(&d.Fields, &d.Status, &d.Note, &d.At)
	return d, notFound(err)
}

// SubmitDraft queues an edit for review. The previous rejection reason is kept for the moderator.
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

// ErrStale means the edit was changed while the moderator was looking at it.
var ErrStale = errors.New("правка изменилась")

// ResolveDraft approves or rejects the edit submitted at the time at. Approval
// copies it to the profile; rejection leaves the edit to the representative with the reason.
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

// DraftReview is an edit in the moderation queue next to the current version of the profile.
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
		if errors.Is(err, ErrNotFound) { // the edit has been withdrawn
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, DraftReview{Company: *c, Draft: *d})
	}
	return out, nil
}

// SetCompanyStatus changes the profile status. Publication clears the rejection reason,
// rejection stores note; a return to moderation keeps the previous reason
// so the moderator can see what they asked to fix.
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

// ---------- requests ----------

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

// Requests selects requests: where is a condition on r (request) and c (company).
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

// RequestsToOwner lists incoming requests to the representative's companies.
func (s *Store) RequestsToOwner(ctx context.Context, ownerID int64) ([]Request, error) {
	return s.requests(ctx, `c.owner_id = $1`, ownerID)
}

// RequestsByUser lists requests the user has sent.
func (s *Store) RequestsByUser(ctx context.Context, userID int64) ([]Request, error) {
	return s.requests(ctx, `r.user_id = $1`, userID)
}

func (s *Store) AllRequests(ctx context.Context) ([]Request, error) {
	return s.requests(ctx, `true`)
}

// Outreach is a company without a representative and an email that has received requests.
// It learns about them only if the administrator messages it, e.g. in a direct message.
type Outreach struct {
	CompanyID   int64     `json:"companyId"`
	CompanySlug string    `json:"companySlug"`
	CompanyName string    `json:"companyName"`
	Instagram   string    `json:"instagram"`
	Telegram    string    `json:"telegram"`
	Phone       string    `json:"phone"`
	Website     string    `json:"website"`
	InviteToken string    `json:"inviteToken"`
	Total       int       `json:"total"` // all requests to the company
	Fresh       int       `json:"fresh"` // those the company hasn't been told about yet
	Since       time.Time `json:"since"` // the earliest of those
}

// OutreachQueue lists companies to message about their requests, oldest first.
// Profiles without an invite code get one: it is sent in the message.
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
		// NULLIF: if a code was issued concurrently, the existing one is kept.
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

// MarkRelayed records that the company has been told about all its requests so far.
func (s *Store) MarkRelayed(ctx context.Context, companyID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE requests SET relayed_at = now() WHERE company_id = $1 AND relayed_at IS NULL`, companyID)
	return err
}

// ---------- reviews ----------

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

// UpsertReview saves a user's review; a repeated review replaces the previous one.
// verified is set if the user has sent the company a request.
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

// CompanyReviews lists the visible reviews of a company.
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

// ---------- profile claims ----------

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

// ResolveClaim approves or rejects a claim. Approval makes its author
// the company representative and rejects the other claims on it.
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

// ErrBadInvite means the invite code didn't work: it is wrong, already used, or the profile has a representative.
var ErrBadInvite = errors.New("код приглашения не подошёл")

// ClaimByInvite makes the user the profile's representative by an invite code.
// The code is single-use; other claims on the profile are rejected.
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
