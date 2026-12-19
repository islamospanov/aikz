// Package server — HTTP API и раздача собранного фронта.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"aikz/internal/i18n"
	"aikz/internal/mail"
	"aikz/internal/store"
)

const cookieName = "aikz_session"

// Refresher обходит источники новостей по просьбе админа.
type Refresher interface {
	Refresh(ctx context.Context) (int, error)
}

type Config struct {
	Store      *store.Store
	Mailer     *mail.Mailer
	News       Refresher
	BaseURL    string // внешний адрес, для ссылок в письмах и флага Secure у cookie
	WebDir     string // собранный фронт (web/dist)
	TrustProxy bool   // брать адрес клиента из заголовков прокси
}

type Server struct {
	Config
	mux   *http.ServeMux
	limit *limiter
}

func New(cfg Config) *Server {
	s := &Server{Config: cfg, mux: http.NewServeMux(), limit: newLimiter()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	s.mux.ServeHTTP(w, r)
}

// Кому доступен маршрут.
const (
	anyone = iota
	signedIn
	verified // вошёл и подтвердил почту
	adminOnly
)

type handler func(r *http.Request, u *store.User) (any, error)

func (s *Server) routes() {
	h := s.handle
	h("POST /api/auth/register", anyone, s.register)
	h("POST /api/auth/login", anyone, s.login)
	h("POST /api/auth/logout", anyone, s.logout)
	h("POST /api/auth/forgot", anyone, s.forgotPassword)
	h("POST /api/auth/reset", anyone, s.resetPassword)
	h("POST /api/auth/verify", anyone, s.verifyEmail)
	h("POST /api/auth/verify/resend", signedIn, s.resendVerification)
	h("GET /api/me", anyone, func(r *http.Request, u *store.User) (any, error) { return u, nil })

	h("GET /api/catalog", anyone, s.catalog)
	h("GET /api/companies", anyone, s.listCompanies)
	h("GET /api/companies/{slug}", anyone, s.getCompany)
	h("POST /api/companies", verified, s.createCompany)
	h("PUT /api/companies/{id}", signedIn, s.updateCompany)
	h("POST /api/companies/{id}/claim", verified, s.claimCompany)
	h("POST /api/companies/{id}/requests", anyone, s.createRequest)
	h("POST /api/companies/{id}/reviews", verified, s.createReview)
	h("POST /api/reviews/{id}/reply", signedIn, s.replyReview)
	h("GET /api/my", signedIn, s.cabinet)
	h("GET /api/news", anyone, s.listNews)
	h("POST /api/events", anyone, s.addEvent)

	h("GET /api/admin/overview", adminOnly, s.adminOverview)
	h("GET /api/admin/stats", adminOnly, s.adminStats)
	h("POST /api/admin/companies/{id}/status", adminOnly, s.adminCompanyStatus)
	h("POST /api/admin/companies/{id}/draft", adminOnly, s.adminResolveDraft)
	h("POST /api/admin/companies/{id}/relayed", adminOnly, s.adminRelayed)
	h("DELETE /api/admin/companies/{id}", adminOnly, s.adminDeleteCompany)
	h("POST /api/admin/claims/{id}", adminOnly, s.adminResolveClaim)
	h("POST /api/admin/reviews/{id}/hidden", adminOnly, s.adminHideReview)
	h("POST /api/admin/news/{id}/hidden", adminOnly, s.adminHideNews)
	h("POST /api/admin/sources", adminOnly, s.adminAddSource)
	h("DELETE /api/admin/sources/{id}", adminOnly, s.adminDeleteSource)
	h("POST /api/admin/news/refresh", adminOnly, s.adminRefreshNews)

	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	s.mux.HandleFunc("GET /sitemap.xml", s.sitemap)
	s.mux.HandleFunc("GET /robots.txt", s.robots)
	s.mux.HandleFunc("GET /llms.txt", s.llms)
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "нет такого метода"})
			return
		}
		s.web(w, r)
	})
}

// httpError — ошибка, текст которой можно показать пользователю. Переводится при ответе.
type httpError struct {
	code   int
	format string
	args   []any
}

func (e *httpError) Error() string { return i18n.T(i18n.RU, e.format, e.args...) }

func fail(code int, format string, args ...any) error {
	return &httpError{code: code, format: format, args: args}
}

// lang — язык запроса к API: фронт передаёт его заголовком.
func lang(r *http.Request) string { return i18n.Parse(r.Header.Get("X-Lang")) }

// link — полный адрес страницы на нужном языке, для писем.
func (s *Server) link(lang, path string) string { return s.BaseURL + i18n.Path(lang, path) }

// setCookie — значение контекста, через которое обработчик просит поставить cookie.
type cookieKey struct{}

func (s *Server) handle(pattern string, access int, fn handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		// Запросы, меняющие данные, принимаем только как JSON: простая HTML-форма
		// с чужого сайта такой запрос не отправит (защита от CSRF вместе с SameSite).
		if r.Method != http.MethodGet {
			if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
				writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "нужен Content-Type: application/json"})
				return
			}
		}
		var user *store.User
		if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
			u, err := s.Store.UserBySession(r.Context(), c.Value)
			if err == nil {
				user = u
			} else if !errors.Is(err, store.ErrNotFound) {
				s.fail(w, r, err)
				return
			}
		}
		if access >= signedIn && user == nil {
			s.fail(w, r, fail(http.StatusUnauthorized, "войдите в аккаунт"))
			return
		}
		if access == verified && !user.EmailVerified && !user.Admin() {
			s.fail(w, r, fail(http.StatusForbidden, "подтвердите почту: ссылка в письме, которое мы отправили при регистрации"))
			return
		}
		if access == adminOnly && !user.Admin() {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "только для администратора"})
			return
		}
		var cookie *http.Cookie
		r = r.WithContext(context.WithValue(r.Context(), cookieKey{}, &cookie))
		out, err := fn(r, user)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if cookie != nil {
			http.SetCookie(w, cookie)
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, out)
	})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var he *httpError
	switch {
	case errors.As(err, &he):
		writeJSON(w, he.code, map[string]string{"error": i18n.T(lang(r), he.format, he.args...)})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": i18n.T(lang(r), "не найдено")})
	default:
		slog.Error("запрос", "method", r.Method, "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": i18n.T(lang(r), "что-то сломалось, попробуйте позже")})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// decode читает тело запроса в v. Лишние поля — ошибка.
func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fail(http.StatusBadRequest, "запрос не разобран")
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// setSession просит обёртку поставить cookie сессии; пустой token её стирает.
func (s *Server) setSession(r *http.Request, token string, expires time.Time) {
	c := &http.Cookie{
		Name: cookieName, Value: token, Path: "/", Expires: expires, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.BaseURL, "https://"),
	}
	if token == "" {
		c.MaxAge = -1
	}
	*r.Context().Value(cookieKey{}).(**http.Cookie) = c
}

func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
			return ip
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// throttle ограничивает частоту действия с одного адреса.
func (s *Server) throttle(r *http.Request, action string, n int, window time.Duration) error {
	if !s.limit.allow(action+"|"+s.clientIP(r), n, window) {
		return fail(http.StatusTooManyRequests, "слишком часто, попробуйте позже")
	}
	return nil
}

// limiter — счётчик событий по ключу в скользящем окне, в памяти процесса.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{hits: map[string][]time.Time{}} }

func (l *limiter) allow(key string, n int, window time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.hits) > 50_000 { // не даём карте расти без конца
		l.hits = map[string][]time.Time{}
	}
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= n {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}
