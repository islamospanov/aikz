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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aikz/internal/auth"
	"aikz/internal/i18n"
	"aikz/internal/store"
)

// text обрезает пробелы и проверяет длину поля в символах.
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

// ---------- вход ----------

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

// sendVerification отправляет ссылку для подтверждения почты. Без SMTP пишет её в лог.
func (s *Server) sendVerification(r *http.Request, u *store.User) error {
	token, err := s.Store.CreateEmailVerification(r.Context(), u.ID)
	if err != nil {
		return err
	}
	// Токен после #, как в ссылке сброса пароля: не уходит на сервер и в логи прокси.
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

// notify отправляет письмо в фоне: само действие уже сохранено, сбой почты его не отменяет.
func (s *Server) notify(to, subject, body string) {
	go func() {
		if err := s.Mailer.Send(to, "", subject, body); err != nil {
			slog.Error("письмо", "subject", subject, "err", err)
		}
	}()
}

// notifyAdmins сообщает администраторам о новой работе в очереди модерации.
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

// verifyEmail подтверждает почту по токену из письма и входит в аккаунт:
// ссылку могли открыть на другом устройстве, а владение почтой она уже доказала.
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
	// Хеш проверяем и для несуществующей почты, чтобы по времени ответа её было не отличить.
	if !auth.CheckPassword(u.PasswordHash, in.Password) || err != nil {
		return nil, fail(http.StatusUnauthorized, "неверная почта или пароль")
	}
	if err := s.Store.SetUserLang(r.Context(), u.ID, lang(r)); err != nil {
		return nil, err
	}
	return u, s.startSession(r, u)
}

// forgotPassword отправляет ссылку для сброса пароля. Ответ всегда один и тот же,
// чтобы по нему нельзя было узнать, есть ли аккаунт с такой почтой.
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
	// Не больше трёх писем в час на один адрес, с каких бы IP ни просили: не даём завалить чужой ящик.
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
	// В ссылке токен после #: эта часть адреса не уходит на сервер и не попадает в логи прокси.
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

// resetPassword ставит новый пароль по токену из письма и сразу входит.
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

// ---------- каталог ----------

// catalogData — услуги, города и частые вопросы: общее для всех страниц каталога.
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
	})
}

func canManage(u *store.User, c *store.Company) bool {
	return u != nil && (u.Admin() || (c.OwnerID != nil && *c.OwnerID == u.ID))
}

func (s *Server) getCompany(r *http.Request, u *store.User) (any, error) {
	c, err := s.Store.Company(r.Context(), store.CompanyFilter{Slug: r.PathValue("slug")})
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
	// Правку на проверке видят только представитель и админ.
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
	FoundedYear *int     `json:"foundedYear"`
	Categories  []string `json:"categories"`
}

var instagramName = regexp.MustCompile(`^[a-z0-9._]{1,30}$`)

// instagram приводит ник или ссылку на профиль к нику без @ в нижнем регистре.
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

// apply проверяет поля и переносит их в c.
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
	if c.City, err = text("Город", in.City, 2, 60); err != nil {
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
	c.FoundedYear = in.FoundedYear
	if y := in.FoundedYear; y != nil && (*y < 1950 || *y > time.Now().Year()) {
		return fail(http.StatusBadRequest, "проверьте год основания")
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

// createCompany: админ публикует карточку сразу и без представителя,
// остальные подают заявку и становятся представителем после модерации.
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
		s.notifyAdmins(r, "Новая компания на модерации: "+c.Name, fmt.Sprintf(
			"%s (%s) подал(а) компанию «%s», %s.\n\n%s\n", u.Name, u.Email, c.Name, c.City, c.Tagline))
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
	// Правки представителя к опубликованной карточке проходят модерацию: до решения
	// в каталоге остаётся прежняя версия. Админ правит сразу.
	if c.Status == store.StatusPublished && !u.Admin() {
		return s.submitDraft(r, u, c, before)
	}
	if err := s.Store.SaveCompany(r.Context(), c); err != nil {
		return nil, err
	}
	if !u.Admin() {
		// Неопубликованную карточку правят напрямую, старая правка больше не нужна.
		if err := s.Store.DiscardDraft(r.Context(), c.ID); err != nil {
			return nil, err
		}
	}
	// Отклонённая карточка после правки возвращается на модерацию.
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

// submitDraft кладёт правку опубликованной карточки на проверку. Если представитель
// вернул всё как было, правка просто убирается.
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
	// Возвращаем карточку как она есть в каталоге.
	return s.Store.Company(ctx, store.CompanyFilter{ID: edited.ID})
}

// published находит опубликованную компанию из пути запроса.
func (s *Server) published(r *http.Request) (*store.Company, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return s.Store.Company(r.Context(), store.CompanyFilter{ID: id, Status: store.StatusPublished})
}

// claimCompany — заявка «это моя компания». С кодом из приглашения, которое
// администратор отправил компании (например, в Direct), доступ открывается сразу:
// код получил только тот, кто читает сообщения компании.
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
	// Website — поле-ловушка: человек его не видит, заполняют только боты.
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
		// Письмо — удобство: заявка уже сохранена и видна в кабинете, сбой почты её не теряет.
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
		// Заявку компании без почты и представителя передаёт администратор вручную.
		s.notifyAdmins(r, "Заявку нужно передать: "+c.Name, fmt.Sprintf(
			"Компании «%s» оставили заявку, но у неё нет почты и представителя. "+
				"Напишите компании — готовый текст и ссылка-приглашение в разделе «Передать заявки».\n", c.Name))
	}
	return map[string]bool{"ok": true}, nil
}

// companyLang — язык писем компании: как у представителя, а без него русский.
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

func (s *Server) listNews(r *http.Request, u *store.User) (any, error) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	return s.Store.ListNews(r.Context(), lang(r), max(offset, 0), limit, u.Admin() && q.Get("hidden") == "1")
}

// ---------- админка ----------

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
	sources, err := s.Store.Sources(ctx)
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
		"sources": sources, "outreach": outreach}, nil
}

// adminRelayed: администратор написал компании о её заявках, убираем её из очереди
// до следующей заявки.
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

// adminResolveDraft одобряет или отклоняет правку карточки. at — время подачи правки,
// которую видел модератор: если представитель успел её изменить, решение не применяется.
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

// notifyOwner сообщает представителю решение модератора по карточке.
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

func (s *Server) adminHideNews(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{ Hidden bool }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.Store.SetNewsHidden(r.Context(), id, in.Hidden)
}

func (s *Server) adminAddSource(r *http.Request, _ *store.User) (any, error) {
	var in struct {
		Name, URL string
		Topical   bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	name, err := text("Название", in.Name, 2, 60)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fail(http.StatusBadRequest, "проверьте адрес ленты")
	}
	err = s.Store.AddSource(r.Context(), name, u.String(), in.Topical)
	if errors.Is(err, store.ErrConflict) {
		return nil, fail(http.StatusConflict, "такой источник уже есть")
	}
	return map[string]bool{"ok": true}, err
}

func (s *Server) adminDeleteSource(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.Store.DeleteSource(r.Context(), id)
}

func (s *Server) adminRefreshNews(r *http.Request, _ *store.User) (any, error) {
	if s.News == nil {
		return nil, fail(http.StatusServiceUnavailable, "сбор новостей выключен")
	}
	n, err := s.News.Refresh(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]int{"added": n}, nil
}
