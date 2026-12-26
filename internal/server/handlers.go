package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aikz/internal/auth"
	"aikz/internal/i18n"
	"aikz/internal/store"
)

// text trims spaces and checks the field length in characters.
func text(field, v string, min, max int) (string, error) {
	v = strings.TrimSpace(v)
	n := utf8.RuneCountInString(v)
	if n < min {
		if min == 1 {
			return "", fail(http.StatusBadRequest, "заполните поле «%s»", i18n.Label(field))
		}
		return "", fail(http.StatusBadRequest, "поле «%s» короче %d символов", i18n.Label(field), min)
	}
	if n > max {
		return "", fail(http.StatusBadRequest, "поле «%s» длиннее %d символов", i18n.Label(field), max)
	}
	return v, nil
}

func email(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	a, err := mail.ParseAddress(v)
	if err != nil || a.Address != v || len(v) > 200 || !strings.Contains(v[strings.LastIndexByte(v, '@')+1:], ".") {
		return "", fail(http.StatusBadRequest, "проверьте адрес почты")
	}
	return v, nil
}

// ---------- sign-in ----------

func (s *Server) register(r *http.Request, _ *store.User) (any, error) {
	var in struct{ Email, Name, Password string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "register", 5, time.Hour); err != nil {
		return nil, err
	}
	addr, err := email(in.Email)
	if err != nil {
		return nil, err
	}
	name, err := text("Имя", in.Name, 2, 60)
	if err != nil {
		return nil, err
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return nil, fail(http.StatusBadRequest, "%s", i18n.Label(err.Error()))
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	u, err := s.Store.CreateUser(r.Context(), addr, name, hash, lang(r))
	if errors.Is(err, store.ErrConflict) {
		return nil, fail(http.StatusConflict, "аккаунт с такой почтой уже есть — войдите")
	}
	if err != nil {
		return nil, err
	}
	if err := s.sendVerification(r, u); err != nil {
		return nil, err
	}
	return u, s.startSession(r, u)
}

// sendVerification sends an email verification link. Without SMTP it logs the link.
func (s *Server) sendVerification(r *http.Request, u *store.User) error {
	token, err := s.Store.CreateEmailVerification(r.Context(), u.ID)
	if err != nil {
		return err
	}
	// The token goes after #, as in the password reset link: it never reaches the server or proxy logs.
	link := s.link(lang(r), "/verify") + "#" + token
	if !s.Mailer.Enabled() {
		slog.Info("почта выключена, ссылка для подтверждения почты", "email", u.Email, "link", link)
		return nil
	}
	s.notify(u.Email, i18n.T(lang(r), "Подтвердите почту"), i18n.T(lang(r), "Здравствуйте, %s!\n\n"+
		"Вы зарегистрировались в каталоге ИИ-компаний Казахстана. Чтобы подтвердить почту, откройте ссылку "+
		"(действует %d часа, сработает один раз):\n%s\n\n"+
		"Без подтверждения нельзя добавить компанию, получить доступ к карточке и оставить отзыв.\n\n"+
		"Если вы не регистрировались, просто удалите это письмо.\n",
		u.Name, int(store.EmailVerificationTTL.Hours()), link))
	return nil
}

// notify sends an email in the background: the action is already saved, a mail failure doesn't undo it.
func (s *Server) notify(to, subject, body string) {
	go func() {
		if err := s.Mailer.Send(to, "", subject, body); err != nil {
			slog.Error("письмо", "subject", subject, "err", err)
		}
	}()
}

// notifyAdmins tells administrators about new work in the moderation queue.
func (s *Server) notifyAdmins(r *http.Request, subject, body string) {
	emails, err := s.Store.AdminEmails(r.Context())
	if err != nil {
		slog.Error("адреса администраторов", "err", err)
		return
	}
	for _, to := range emails {
		s.notify(to, subject, body+"\nОчередь модерации: "+s.BaseURL+"/admin\n")
	}
}

// verifyEmail verifies the email by the token from the message and signs the user in:
// the link may be opened on another device, and it has already proved ownership of the email.
func (s *Server) verifyEmail(r *http.Request, _ *store.User) (any, error) {
	var in struct{ Token string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "verify", 10, 10*time.Minute); err != nil {
		return nil, err
	}
	u, err := s.Store.VerifyEmail(r.Context(), strings.TrimSpace(in.Token))
	if errors.Is(err, store.ErrNotFound) {
		return nil, fail(http.StatusBadRequest, "ссылка устарела или уже использована — войдите и запросите новую")
	}
	if err != nil {
		return nil, err
	}
	return u, s.startSession(r, u)
}

func (s *Server) resendVerification(r *http.Request, u *store.User) (any, error) {
	if u.EmailVerified {
		return map[string]bool{"ok": true}, nil
	}
	if !s.limit.allow("verify-email|"+u.Email, 3, time.Hour) {
		return nil, fail(http.StatusTooManyRequests, "письмо уже отправлено — проверьте почту и папку «Спам»")
	}
	return map[string]bool{"ok": true}, s.sendVerification(r, u)
}

func (s *Server) login(r *http.Request, _ *store.User) (any, error) {
	var in struct{ Email, Password string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "login", 10, 10*time.Minute); err != nil {
		return nil, err
	}
	u, err := s.Store.UserByEmail(r.Context(), strings.ToLower(strings.TrimSpace(in.Email)))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	// Check the hash even for an unknown email, so response time doesn't reveal whether it exists.
	if !auth.CheckPassword(u.PasswordHash, in.Password) || err != nil {
		return nil, fail(http.StatusUnauthorized, "неверная почта или пароль")
	}
	if err := s.Store.SetUserLang(r.Context(), u.ID, lang(r)); err != nil {
		return nil, err
	}
	return u, s.startSession(r, u)
}

// forgotPassword sends a password reset link. The response is always the same,
// so it can't be used to find out whether an account with this email exists.
func (s *Server) forgotPassword(r *http.Request, _ *store.User) (any, error) {
	var in struct{ Email string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "forgot", 5, time.Hour); err != nil {
		return nil, err
	}
	addr, err := email(in.Email)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{"ok": true}
	// At most three emails per hour to one address, whatever the IP: don't let anyone flood someone else's inbox.
	if !s.limit.allow("forgot-email|"+addr, 3, time.Hour) {
		return ok, nil
	}
	u, err := s.Store.UserByEmail(r.Context(), addr)
	if errors.Is(err, store.ErrNotFound) {
		return ok, nil
	}
	if err != nil {
		return nil, err
	}
	token, err := s.Store.CreatePasswordReset(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	// The token goes after #: this part of the URL is not sent to the server and stays out of proxy logs.
	link := s.link(lang(r), "/reset") + "#" + token
	if !s.Mailer.Enabled() {
		slog.Info("почта выключена, ссылка для сброса пароля", "email", addr, "link", link)
		return ok, nil
	}
	lang := lang(r)
	go func() {
		body := i18n.T(lang, "Здравствуйте, %s!\n\n"+
			"Кто-то, скорее всего вы, попросил сбросить пароль в каталоге ИИ-компаний Казахстана.\n\n"+
			"Чтобы задать новый пароль, откройте ссылку (действует %d минут, сработает один раз):\n%s\n\n"+
			"Если вы не просили сброс, просто удалите это письмо: пароль останется прежним.\n",
			u.Name, int(store.PasswordResetTTL.Minutes()), link)
		if err := s.Mailer.Send(addr, "", i18n.T(lang, "Сброс пароля"), body); err != nil {
			slog.Error("письмо о сбросе пароля", "err", err)
		}
	}()
	return ok, nil
}

// resetPassword sets a new password by the token from the email and signs the user in.
func (s *Server) resetPassword(r *http.Request, _ *store.User) (any, error) {
	var in struct{ Token, Password string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "reset", 10, 10*time.Minute); err != nil {
		return nil, err
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return nil, fail(http.StatusBadRequest, "%s", i18n.Label(err.Error()))
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	u, err := s.Store.ResetPassword(r.Context(), strings.TrimSpace(in.Token), hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fail(http.StatusBadRequest, "ссылка устарела или уже использована — запросите новую")
	}
	if err != nil {
		return nil, err
	}
	return u, s.startSession(r, u)
}

func (s *Server) startSession(r *http.Request, u *store.User) error {
	token, expires, err := s.Store.CreateSession(r.Context(), u.ID)
	if err != nil {
		return err
	}
	s.setSession(r, token, expires)
	return nil
}

func (s *Server) logout(r *http.Request, _ *store.User) (any, error) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Store.DeleteSession(r.Context(), c.Value); err != nil {
			return nil, err
		}
	}
	s.setSession(r, "", time.Time{})
	return map[string]bool{"ok": true}, nil
}

// ---------- catalog ----------

// catalogData holds services, cities and the FAQ: shared by all catalog pages.
type catalogData struct {
	Categories []store.Category `json:"categories"`
	Cities     []store.City     `json:"cities"`
	FAQ        []question       `json:"faq"`
}

func (s *Server) catalogData(ctx context.Context, lang string) (*catalogData, error) {
	cats, err := s.Store.Categories(ctx, lang)
	if err != nil {
		return nil, err
	}
	cities, err := s.Store.Cities(ctx, lang)
	if err != nil {
		return nil, err
	}
	return &catalogData{Categories: cats, Cities: cities, FAQ: faq[lang]}, nil
}

func (s *Server) catalog(r *http.Request, _ *store.User) (any, error) {
	return s.catalogData(r.Context(), lang(r))
}

func (s *Server) listCompanies(r *http.Request, _ *store.User) (any, error) {
	q := r.URL.Query()
	return s.Store.Companies(r.Context(), store.CompanyFilter{
		Status:   store.StatusPublished,
		Query:    strings.TrimSpace(q.Get("q")),
		Category: q.Get("category"),
		City:     q.Get("city"),
		Lang:     lang(r),
	})
}

func canManage(u *store.User, c *store.Company) bool {
	return u != nil && (u.Admin() || (c.OwnerID != nil && *c.OwnerID == u.ID))
}

func (s *Server) getCompany(r *http.Request, u *store.User) (any, error) {
	c, err := s.Store.Company(r.Context(), store.CompanyFilter{Slug: r.PathValue("slug"), Lang: lang(r)})
	if err != nil {
		return nil, err
	}
	manage := canManage(u, c)
	if c.Status != store.StatusPublished && !manage {
		return nil, store.ErrNotFound
	}
	reviews, err := s.Store.CompanyReviews(r.Context(), c.ID)
	if err != nil {
		return nil, err
	}
	for i := range reviews {
		reviews[i].Mine = u != nil && reviews[i].UserID == u.ID
	}
	// Only the representative and administrators see an edit under review.
	var draft *store.Draft
	if manage {
		if draft, err = s.Store.Draft(r.Context(), c.ID); errors.Is(err, store.ErrNotFound) {
			draft = nil
		} else if err != nil {
			return nil, err
		}
	}
	return map[string]any{"company": c, "reviews": reviews, "canManage": manage, "draft": draft}, nil
}

type companyInput struct {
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

var instagramName = regexp.MustCompile(`^[a-z0-9._]{1,30}$`)

// instagram turns a handle or a profile link into a lowercase handle without @.
func instagram(v string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "", nil
	}
	if i := strings.Index(v, "instagram.com/"); i >= 0 {
		v = v[i+len("instagram.com/"):]
		if j := strings.IndexAny(v, "/?#"); j >= 0 {
			v = v[:j]
		}
	}
	v = strings.TrimPrefix(v, "@")
	if !instagramName.MatchString(v) || slices.Contains([]string{"p", "reel", "reels", "stories", "explore"}, v) {
		return "", fail(http.StatusBadRequest, "проверьте Instagram: нужен ник или ссылка на профиль")
	}
	return v, nil
}

// apply validates the fields and copies them to c.
func (s *Server) apply(r *http.Request, in *companyInput, c *store.Company) (err error) {
	if c.Name, err = text("Название", in.Name, 2, 100); err != nil {
		return err
	}
	if c.Tagline, err = text("Коротко о компании", in.Tagline, 10, 160); err != nil {
		return err
	}
	if c.Description, err = text("Описание", in.Description, 30, 5000); err != nil {
		return err
	}
	if c.City, err = text("Город", in.City, 0, 60); err != nil {
		return err
	}
	if c.Phone, err = text("Телефон", in.Phone, 0, 40); err != nil {
		return err
	}
	if c.Telegram, err = text("Telegram", in.Telegram, 0, 60); err != nil {
		return err
	}
	c.Telegram = strings.TrimPrefix(strings.TrimPrefix(c.Telegram, "https://t.me/"), "@")
	if c.Instagram, err = instagram(in.Instagram); err != nil {
		return err
	}

	c.Website = strings.TrimSpace(in.Website)
	if c.Website != "" {
		if !strings.Contains(c.Website, "://") {
			c.Website = "https://" + c.Website
		}
		u, err := url.Parse(c.Website)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.Contains(u.Host, ".") || len(c.Website) > 200 {
			return fail(http.StatusBadRequest, "проверьте адрес сайта")
		}
	}
	c.Email = ""
	if strings.TrimSpace(in.Email) != "" {
		if c.Email, err = email(in.Email); err != nil {
			return err
		}
	}
	if c.Website == "" && c.Email == "" && c.Phone == "" && c.Telegram == "" && c.Instagram == "" {
		return fail(http.StatusBadRequest, "укажите хотя бы один контакт: сайт, почту, телефон, Telegram или Instagram")
	}

	cats, err := s.Store.Categories(r.Context(), i18n.RU)
	if err != nil {
		return err
	}
	c.Categories = c.Categories[:0]
	for _, cat := range cats {
		if slices.Contains(in.Categories, cat.Slug) {
			c.Categories = append(c.Categories, cat.Slug)
		}
	}
	if len(c.Categories) == 0 {
		return fail(http.StatusBadRequest, "выберите хотя бы одну услугу")
	}
	return nil
}

// createCompany: an administrator publishes a profile at once and without a representative,
// others submit it and become the representative after moderation.
func (s *Server) createCompany(r *http.Request, u *store.User) (any, error) {
	var in companyInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c := &store.Company{Status: store.StatusPublished}
	if !u.Admin() {
		if err := s.throttle(r, "company", 5, 24*time.Hour); err != nil {
			return nil, err
		}
		c.Status, c.OwnerID = store.StatusPending, &u.ID
	}
	if err := s.apply(r, &in, c); err != nil {
		return nil, err
	}
	if err := s.Store.SaveCompany(r.Context(), c); err != nil {
		return nil, err
	}
	if c.Status == store.StatusPending {
		city := ""
		if c.City != "" {
			city = ", " + c.City
		}
		s.notifyAdmins(r, "Новая компания на модерации: "+c.Name, fmt.Sprintf(
			"%s (%s) подал(а) компанию «%s»%s.\n\n%s\n", u.Name, u.Email, c.Name, city, c.Tagline))
	}
	return c, nil
}

func (s *Server) updateCompany(r *http.Request, u *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in companyInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c, err := s.Store.Company(r.Context(), store.CompanyFilter{ID: id})
	if err != nil {
		return nil, err
	}
	if !canManage(u, c) {
		return nil, fail(http.StatusForbidden, "это не ваша компания")
	}
	before := c.Fields()
	if err := s.apply(r, &in, c); err != nil {
		return nil, err
	}
	// A representative's edits to a published profile are moderated: until a decision
	// the catalog keeps the previous version. Administrators edit directly.
	if c.Status == store.StatusPublished && !u.Admin() {
		return s.submitDraft(r, u, c, before)
	}
	if err := s.Store.SaveCompany(r.Context(), c); err != nil {
		return nil, err
	}
	if !u.Admin() {
		// An unpublished profile is edited directly, the old draft is no longer needed.
		if err := s.Store.DiscardDraft(r.Context(), c.ID); err != nil {
			return nil, err
		}
	}
	// A rejected profile goes back to moderation after an edit.
	if c.Status == store.StatusRejected && !u.Admin() {
		c.Status = store.StatusPending
		if err := s.Store.SetCompanyStatus(r.Context(), c.ID, c.Status, ""); err != nil {
			return nil, err
		}
		s.notifyAdmins(r, "Компания снова на модерации: "+c.Name, fmt.Sprintf(
			"%s поправил(а) отклонённую карточку «%s».\n\nПрошлая причина отказа: %s\n", u.Name, c.Name, c.ModerationNote))
	}
	return c, nil
}

// submitDraft queues an edit of a published profile for review. If the representative
// changed everything back, the draft is simply removed.
func (s *Server) submitDraft(r *http.Request, u *store.User, edited *store.Company, before store.CompanyFields) (any, error) {
	ctx := r.Context()
	after := edited.Fields()
	if after.Equal(before) {
		if err := s.Store.DiscardDraft(ctx, edited.ID); err != nil {
			return nil, err
		}
	} else {
		prev, err := s.Store.Draft(ctx, edited.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err := s.Store.SubmitDraft(ctx, edited.ID, after); err != nil {
			return nil, err
		}
		body := fmt.Sprintf("%s (%s) поправил(а) опубликованную карточку «%s». До решения в каталоге прежняя версия.\n",
			u.Name, u.Email, before.Name)
		if prev != nil && prev.Note != "" {
			body += "\nПрошлая причина отказа: " + prev.Note + "\n"
		}
		s.notifyAdmins(r, "Правка карточки на модерации: "+before.Name, body)
	}
	// Return the profile as it is in the catalog.
	return s.Store.Company(ctx, store.CompanyFilter{ID: edited.ID})
}

// published finds the published company from the request path.
func (s *Server) published(r *http.Request) (*store.Company, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return s.Store.Company(r.Context(), store.CompanyFilter{ID: id, Status: store.StatusPublished})
}

// claimCompany handles a "this is my company" claim. With the code from an invite
// the administrator sent to the company (e.g. in a direct message) access is granted at once:
// only someone who reads the company's messages could have received the code.
func (s *Server) claimCompany(r *http.Request, u *store.User) (any, error) {
	var in struct{ Comment, Invite string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c, err := s.published(r)
	if err != nil {
		return nil, err
	}
	if c.Claimed {
		return nil, fail(http.StatusConflict, "у этой компании уже есть представитель")
	}
	invite := strings.TrimSpace(in.Invite)
	minComment := 10
	if invite != "" {
		minComment = 0
	}
	comment, err := text("Кто вы в компании", in.Comment, minComment, 1000)
	if err != nil {
		return nil, err
	}
	if invite != "" {
		if err := s.throttle(r, "invite", 10, 10*time.Minute); err != nil {
			return nil, err
		}
		err := s.Store.ClaimByInvite(r.Context(), c.ID, u.ID, invite, comment)
		if errors.Is(err, store.ErrBadInvite) {
			return nil, fail(http.StatusBadRequest, "ссылка из приглашения устарела — отправьте заявку на доступ без неё, мы проверим её вручную")
		}
		if err != nil {
			return nil, err
		}
		s.notifyAdmins(r, "Компания подтвердила карточку: "+c.Name, fmt.Sprintf(
			"%s (%s) стал(а) представителем «%s» по ссылке из приглашения.\n\n%s/companies/%s\n", u.Name, u.Email, c.Name, s.BaseURL, c.Slug))
		return map[string]bool{"ok": true, "approved": true}, nil
	}
	if err := s.Store.CreateClaim(r.Context(), c.ID, u.ID, comment); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true, "approved": false}, nil
}

func (s *Server) createRequest(r *http.Request, u *store.User) (any, error) {
	var in struct{ Name, Contact, Message, Website string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	// Website is a honeypot field: people don't see it, only bots fill it in.
	if in.Website != "" {
		return map[string]bool{"ok": true}, nil
	}
	if err := s.throttle(r, "request", 10, time.Hour); err != nil {
		return nil, err
	}
	c, err := s.published(r)
	if err != nil {
		return nil, err
	}
	name, err := text("Имя", in.Name, 2, 80)
	if err != nil {
		return nil, err
	}
	contact, err := text("Телефон или почта", in.Contact, 5, 120)
	if err != nil {
		return nil, err
	}
	message, err := text("Задача", in.Message, 20, 3000)
	if err != nil {
		return nil, err
	}
	var userID *int64
	if u != nil {
		userID = &u.ID
	}
	if err := s.Store.CreateRequest(r.Context(), c.ID, userID, name, contact, message); err != nil {
		return nil, err
	}
	s.countRequest(r, u, c.ID)
	if c.Email != "" {
		// The email is a convenience: the request is already saved and visible in the dashboard, a mail failure doesn't lose it.
		lang := s.companyLang(r, c)
		go func() {
			body := i18n.T(lang, "Здравствуйте!\n\nКомпании «%s» оставили заявку в каталоге ИИ-компаний Казахстана.\n\n"+
				"Имя: %s\nКонтакт: %s\n\n%s\n\nСтраница компании: %s\n", c.Name, name, contact, message, s.link(lang, "/companies/"+c.Slug))
			replyTo := ""
			if a, err := mail.ParseAddress(contact); err == nil {
				replyTo = a.Address
			}
			if err := s.Mailer.Send(c.Email, replyTo, i18n.T(lang, "Новая заявка: %s", name), body); err != nil {
				slog.Error("письмо о заявке", "company", c.Slug, "err", err)
			}
		}()
	} else if !c.Claimed {
		// The administrator relays requests by hand to companies without an email and a representative.
		s.notifyAdmins(r, "Заявку нужно передать: "+c.Name, fmt.Sprintf(
			"Компании «%s» оставили заявку, но у неё нет почты и представителя. "+
				"Напишите компании — готовый текст и ссылка-приглашение в разделе «Передать заявки».\n", c.Name))
	}
	return map[string]bool{"ok": true}, nil
}

// companyLang is the company's email language: the representative's, or Russian if there is none.
func (s *Server) companyLang(r *http.Request, c *store.Company) string {
	if c.OwnerID == nil {
		return i18n.RU
	}
	owner, err := s.Store.UserByID(r.Context(), *c.OwnerID)
	if err != nil {
		slog.Error("представитель компании", "company", c.Slug, "err", err)
		return i18n.RU
	}
	return owner.Lang
}

func (s *Server) createReview(r *http.Request, u *store.User) (any, error) {
	var in struct {
		Rating int
		Body   string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c, err := s.published(r)
	if err != nil {
		return nil, err
	}
	if c.OwnerID != nil && *c.OwnerID == u.ID {
		return nil, fail(http.StatusForbidden, "нельзя оставить отзыв своей компании")
	}
	if in.Rating < 1 || in.Rating > 5 {
		return nil, fail(http.StatusBadRequest, "поставьте оценку от 1 до 5")
	}
	body, err := text("Отзыв", in.Body, 20, 3000)
	if err != nil {
		return nil, err
	}
	if err := s.throttle(r, "review", 20, time.Hour); err != nil {
		return nil, err
	}
	if err := s.Store.UpsertReview(r.Context(), c.ID, u.ID, in.Rating, body); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func (s *Server) replyReview(r *http.Request, u *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{ Reply string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	rev, err := s.Store.Review(r.Context(), id)
	if err != nil {
		return nil, err
	}
	c, err := s.Store.Company(r.Context(), store.CompanyFilter{ID: rev.CompanyID})
	if err != nil {
		return nil, err
	}
	if !canManage(u, c) {
		return nil, fail(http.StatusForbidden, "отвечать может только представитель компании")
	}
	reply, err := text("Ответ", in.Reply, 0, 2000)
	if err != nil {
		return nil, err
	}
	if err := s.Store.ReplyReview(r.Context(), id, reply); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func (s *Server) cabinet(r *http.Request, u *store.User) (any, error) {
	companies, err := s.Store.Companies(r.Context(), store.CompanyFilter{OwnerID: u.ID})
	if err != nil {
		return nil, err
	}
	for i := range companies {
		d, err := s.Store.Draft(r.Context(), companies[i].ID)
		if err == nil {
			companies[i].DraftStatus = d.Status
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	inbox, err := s.Store.RequestsToOwner(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	sent, err := s.Store.RequestsByUser(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"companies": companies, "inbox": inbox, "sent": sent}, nil
}

// ---------- admin ----------

func (s *Server) adminOverview(r *http.Request, _ *store.User) (any, error) {
	ctx := r.Context()
	companies, err := s.Store.Companies(ctx, store.CompanyFilter{})
	if err != nil {
		return nil, err
	}
	claims, err := s.Store.PendingClaims(ctx)
	if err != nil {
		return nil, err
	}
	requests, err := s.Store.AllRequests(ctx)
	if err != nil {
		return nil, err
	}
	reviews, err := s.Store.AllReviews(ctx)
	if err != nil {
		return nil, err
	}
	drafts, err := s.Store.PendingDrafts(ctx)
	if err != nil {
		return nil, err
	}
	outreach, err := s.Store.OutreachQueue(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"companies": companies, "drafts": drafts, "claims": claims, "requests": requests, "reviews": reviews,
		"outreach": outreach}, nil
}

// adminRelayed: the administrator has messaged the company about its requests, remove it from the queue
// until the next request.
func (s *Server) adminRelayed(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.Store.MarkRelayed(r.Context(), id)
}

func (s *Server) adminCompanyStatus(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{ Status, Note string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{store.StatusPending, store.StatusPublished, store.StatusRejected}, in.Status) {
		return nil, fail(http.StatusBadRequest, "неизвестный статус")
	}
	note, err := text("Причина отказа", in.Note, 0, 1000)
	if err != nil {
		return nil, err
	}
	c, err := s.Store.Company(r.Context(), store.CompanyFilter{ID: id})
	if err != nil {
		return nil, err
	}
	if err := s.Store.SetCompanyStatus(r.Context(), id, in.Status, note); err != nil {
		return nil, err
	}
	if c.OwnerID != nil && c.Status != in.Status {
		s.notifyOwner(r, c, in.Status, note)
	}
	return map[string]bool{"ok": true}, nil
}

// adminResolveDraft approves or rejects a profile edit. at is the submission time of the edit
// the moderator saw: if the representative has changed it since, the decision is not applied.
func (s *Server) adminResolveDraft(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Approve bool
		At      time.Time
		Note    string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	note, err := text("Причина отказа", in.Note, 0, 1000)
	if err != nil {
		return nil, err
	}
	c, err := s.Store.Company(r.Context(), store.CompanyFilter{ID: id})
	if err != nil {
		return nil, err
	}
	err = s.Store.ResolveDraft(r.Context(), id, in.At, in.Approve, note)
	if errors.Is(err, store.ErrStale) {
		return nil, fail(http.StatusConflict, "представитель успел изменить правку — обновите страницу и посмотрите новую версию")
	}
	if err != nil {
		return nil, err
	}
	if c.OwnerID != nil {
		s.notifyOwnerDraft(r, c, in.Approve, note)
	}
	return map[string]bool{"ok": true}, nil
}

func (s *Server) notifyOwnerDraft(r *http.Request, c *store.Company, approved bool, note string) {
	owner, err := s.Store.UserByID(r.Context(), *c.OwnerID)
	if err != nil {
		slog.Error("представитель компании", "company", c.Slug, "err", err)
		return
	}
	page := s.link(owner.Lang, "/companies/"+c.Slug)
	if approved {
		s.notify(owner.Email, i18n.T(owner.Lang, "Изменения опубликованы: %s", c.Name), i18n.T(owner.Lang, "Здравствуйте, %s!\n\n"+
			"Изменения в карточке «%s» прошли проверку и уже в каталоге:\n%s\n", owner.Name, c.Name, page))
		return
	}
	reason := i18n.T(owner.Lang, "Модератор не указал причину.")
	if note != "" {
		reason = i18n.T(owner.Lang, "Причина: %s", note)
	}
	s.notify(owner.Email, i18n.T(owner.Lang, "Изменения не прошли проверку: %s", c.Name), i18n.T(owner.Lang, "Здравствуйте, %s!\n\n"+
		"Изменения в карточке «%s» не прошли проверку. %s\n\n"+
		"В каталоге осталась прежняя версия. Поправьте изменения — после сохранения они снова уйдут на модерацию:\n%s\n",
		owner.Name, c.Name, reason, page+"/edit"))
}

// notifyOwner tells the representative the moderator's decision on the profile.
func (s *Server) notifyOwner(r *http.Request, c *store.Company, status, note string) {
	owner, err := s.Store.UserByID(r.Context(), *c.OwnerID)
	if err != nil {
		slog.Error("представитель компании", "company", c.Slug, "err", err)
		return
	}
	page := s.link(owner.Lang, "/companies/"+c.Slug)
	switch status {
	case store.StatusPublished:
		s.notify(owner.Email, i18n.T(owner.Lang, "Компания опубликована: %s", c.Name), i18n.T(owner.Lang, "Здравствуйте, %s!\n\n"+
			"Карточка «%s» прошла проверку и появилась в каталоге ИИ-компаний Казахстана:\n%s\n\n"+
			"Заявки клиентов будут приходить в кабинет и на почту компании.\n", owner.Name, c.Name, page))
	case store.StatusRejected:
		reason := i18n.T(owner.Lang, "Модератор не указал причину.")
		if note != "" {
			reason = i18n.T(owner.Lang, "Причина: %s", note)
		}
		s.notify(owner.Email, i18n.T(owner.Lang, "Компания не прошла проверку: %s", c.Name), i18n.T(owner.Lang, "Здравствуйте, %s!\n\n"+
			"Карточка «%s» не прошла проверку. %s\n\n"+
			"Поправьте карточку — после сохранения она снова уйдёт на модерацию:\n%s\n", owner.Name, c.Name, reason, page+"/edit"))
	}
}

func (s *Server) adminDeleteCompany(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.Store.DeleteCompany(r.Context(), id)
}

func (s *Server) adminResolveClaim(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{ Approve bool }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.Store.ResolveClaim(r.Context(), id, in.Approve)
}

func (s *Server) adminHideReview(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{ Hidden bool }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.Store.SetReviewHidden(r.Context(), id, in.Hidden)
}
