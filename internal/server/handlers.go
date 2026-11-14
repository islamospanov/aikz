package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aikz/internal/auth"
	"aikz/internal/store"
)

// text обрезает пробелы и проверяет длину поля в символах.
func text(field, v string, min, max int) (string, error) {
	v = strings.TrimSpace(v)
	n := utf8.RuneCountInString(v)
	if n < min {
		if min == 1 {
			return "", fail(http.StatusBadRequest, "заполните поле «%s»", field)
		}
		return "", fail(http.StatusBadRequest, "поле «%s» короче %d символов", field, min)
	}
	if n > max {
		return "", fail(http.StatusBadRequest, "поле «%s» длиннее %d символов", field, max)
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
		return nil, fail(http.StatusBadRequest, "%s", err)
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	u, err := s.Store.CreateUser(r.Context(), addr, name, hash)
	if errors.Is(err, store.ErrConflict) {
		return nil, fail(http.StatusConflict, "аккаунт с такой почтой уже есть — войдите")
	}
	if err != nil {
		return nil, err
	}
	return u, s.startSession(r, u)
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
	link := s.BaseURL + "/reset#" + token
	if !s.Mailer.Enabled() {
		slog.Info("почта выключена, ссылка для сброса пароля", "email", addr, "link", link)
		return ok, nil
	}
	go func() {
		body := fmt.Sprintf("Здравствуйте, %s!\n\n"+
			"Кто-то, скорее всего вы, попросил сбросить пароль в каталоге ИИ-компаний Казахстана.\n\n"+
			"Чтобы задать новый пароль, откройте ссылку (действует %d минут, сработает один раз):\n%s\n\n"+
			"Если вы не просили сброс, просто удалите это письмо: пароль останется прежним.\n",
			u.Name, int(store.PasswordResetTTL.Minutes()), link)
		if err := s.Mailer.Send(addr, "", "Сброс пароля", body); err != nil {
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
		return nil, fail(http.StatusBadRequest, "%s", err)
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

func (s *Server) catalog(r *http.Request, _ *store.User) (any, error) {
	cats, err := s.Store.Categories(r.Context())
	if err != nil {
		return nil, err
	}
	cities, err := s.Store.Cities(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"categories": cats, "cities": cities}, nil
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
	return map[string]any{"company": c, "reviews": reviews, "canManage": manage}, nil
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
	FoundedYear *int     `json:"foundedYear"`
	Categories  []string `json:"categories"`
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
	if c.Website == "" && c.Email == "" && c.Phone == "" && c.Telegram == "" {
		return fail(http.StatusBadRequest, "укажите хотя бы один контакт: сайт, почту, телефон или Telegram")
	}
	c.FoundedYear = in.FoundedYear
	if y := in.FoundedYear; y != nil && (*y < 1950 || *y > time.Now().Year()) {
		return fail(http.StatusBadRequest, "проверьте год основания")
	}

	cats, err := s.Store.Categories(r.Context())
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
	if err := s.apply(r, &in, c); err != nil {
		return nil, err
	}
	if err := s.Store.SaveCompany(r.Context(), c); err != nil {
		return nil, err
	}
	// Отклонённая карточка после правки возвращается на модерацию.
	if c.Status == store.StatusRejected && !u.Admin() {
		c.Status = store.StatusPending
		if err := s.Store.SetCompanyStatus(r.Context(), c.ID, c.Status); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// published находит опубликованную компанию из пути запроса.
func (s *Server) published(r *http.Request) (*store.Company, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return s.Store.Company(r.Context(), store.CompanyFilter{ID: id, Status: store.StatusPublished})
}

func (s *Server) claimCompany(r *http.Request, u *store.User) (any, error) {
	var in struct{ Comment string }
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
	comment, err := text("Кто вы в компании", in.Comment, 10, 1000)
	if err != nil {
		return nil, err
	}
	if err := s.Store.CreateClaim(r.Context(), c.ID, u.ID, comment); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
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
	if c.Email != "" {
		// Письмо — удобство: заявка уже сохранена и видна в кабинете, сбой почты её не теряет.
		go func() {
			body := fmt.Sprintf("Здравствуйте!\n\nКомпании «%s» оставили заявку в каталоге ИИ-компаний Казахстана.\n\n"+
				"Имя: %s\nКонтакт: %s\n\n%s\n\nСтраница компании: %s/companies/%s\n", c.Name, name, contact, message, s.BaseURL, c.Slug)
			replyTo := ""
			if a, err := mail.ParseAddress(contact); err == nil {
				replyTo = a.Address
			}
			if err := s.Mailer.Send(c.Email, replyTo, "Новая заявка: "+name, body); err != nil {
				slog.Error("письмо о заявке", "company", c.Slug, "err", err)
			}
		}()
	}
	return map[string]bool{"ok": true}, nil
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
	return s.Store.ListNews(r.Context(), max(offset, 0), limit, u.Admin() && q.Get("hidden") == "1")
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
	return map[string]any{"companies": companies, "claims": claims, "requests": requests, "reviews": reviews, "sources": sources}, nil
}

func (s *Server) adminCompanyStatus(r *http.Request, _ *store.User) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct{ Status string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{store.StatusPending, store.StatusPublished, store.StatusRejected}, in.Status) {
		return nil, fail(http.StatusBadRequest, "неизвестный статус")
	}
	return map[string]bool{"ok": true}, s.Store.SetCompanyStatus(r.Context(), id, in.Status)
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
