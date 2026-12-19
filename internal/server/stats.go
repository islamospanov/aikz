package server

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"aikz/internal/store"
)

// Боты, которые выполняют JavaScript или сами шлют запросы; остальные до счётчика не доходят.
var reBot = regexp.MustCompile(`(?i)bot\b|bot/|crawl|spider|slurp|headless|lighthouse|preview|facebookexternalhit|curl/|wget/|python|go-http-client`)

// clip убирает управляющие символы и лишние пробелы и обрезает строку до max символов.
func clip(v string, max int) string {
	v = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, strings.ToValidUTF8(v, ""))
	v = strings.Join(strings.Fields(v), " ")
	if r := []rune(v); len(r) > max {
		return string(r[:max])
	}
	return v
}

// referrerHost — домен без www из адреса, с которого пришли. Свой сайт — не источник.
func (s *Server) referrerHost(v string) string {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if own, err := url.Parse(s.BaseURL); err == nil && strings.EqualFold(own.Host, u.Host) {
		return ""
	}
	return clip(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), 200)
}

var channels = []string{"website", "email", "phone", "telegram", "instagram"}

// newEvent заполняет посетителя. false — бот или администратор, их не считаем.
func (s *Server) newEvent(r *http.Request, u *store.User, kind string) (store.Event, bool) {
	ua := clip(r.UserAgent(), 400)
	if ua == "" || reBot.MatchString(ua) || u.Admin() {
		return store.Event{}, false
	}
	e := store.Event{Kind: kind, IP: clip(s.clientIP(r), 64), UserAgent: ua}
	if u != nil {
		e.UserID = &u.ID
	}
	return e, true
}

// countRequest отмечает отправленную заявку. Заявка уже сохранена: сбой статистики её не отменяет.
func (s *Server) countRequest(r *http.Request, u *store.User, companyID int64) {
	e, ok := s.newEvent(r, u, store.EventRequest)
	if !ok {
		return
	}
	e.CompanyID = &companyID
	if err := s.Store.AddEvent(r.Context(), e); err != nil {
		slog.Error("статистика заявки", "company", companyID, "err", err)
	}
}

// addEvent записывает событие из браузера. Отправку заявки сервер отмечает сам.
func (s *Server) addEvent(r *http.Request, u *store.User) (any, error) {
	var in struct {
		Kind, Path, Referrer, Source, Medium, Campaign string
		Entry                                          bool
		Query, Category, City                          string
		Company                                        int64
		Channel                                        string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "event", 120, time.Minute); err != nil {
		return nil, err
	}
	ok := map[string]bool{"ok": true}
	e, count := s.newEvent(r, u, in.Kind)
	if !count {
		return ok, nil
	}
	switch in.Kind {
	case store.EventView:
		// Параметры адреса не храним: там бывает код приглашения.
		path, _, _ := strings.Cut(in.Path, "?")
		path, _, _ = strings.Cut(path, "#")
		if !strings.HasPrefix(path, "/") {
			return nil, fail(http.StatusBadRequest, "нужен адрес страницы")
		}
		e.Path = clip(path, 300)
		if in.Entry {
			e.Entry = true
			e.Referrer = s.referrerHost(in.Referrer)
			e.UTMSource, e.UTMMedium, e.UTMCampaign = clip(in.Source, 100), clip(in.Medium, 100), clip(in.Campaign, 100)
		}
	case store.EventSearch:
		e.Query, e.Category, e.City = clip(in.Query, 200), clip(in.Category, 100), clip(in.City, 100)
		if e.Query == "" && e.Category == "" && e.City == "" {
			return nil, fail(http.StatusBadRequest, "пустой поиск")
		}
		// Число результатов считаем сами, а не берём из браузера.
		found, err := s.Store.Companies(r.Context(), store.CompanyFilter{
			Status: store.StatusPublished, Query: e.Query, Category: e.Category, City: e.City,
		})
		if err != nil {
			return nil, err
		}
		e.Results = len(found)
	case store.EventContact, store.EventForm:
		if in.Kind == store.EventContact {
			if !slices.Contains(channels, in.Channel) {
				return nil, fail(http.StatusBadRequest, "неизвестный контакт")
			}
			e.Channel = in.Channel
		}
		if in.Company <= 0 {
			return nil, store.ErrNotFound
		}
		c, err := s.Store.Company(r.Context(), store.CompanyFilter{ID: in.Company, Status: store.StatusPublished})
		if err != nil {
			return nil, err
		}
		e.CompanyID = &c.ID
	default:
		return nil, fail(http.StatusBadRequest, "неизвестное событие")
	}
	return ok, s.Store.AddEvent(r.Context(), e)
}

func (s *Server) adminStats(r *http.Request, _ *store.User) (any, error) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			return nil, fail(http.StatusBadRequest, "период — от 1 до 365 дней")
		}
		days = n
	}
	return s.Store.Stats(r.Context(), days)
}
