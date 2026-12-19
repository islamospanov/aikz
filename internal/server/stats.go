package server

import (
	"net/http"
	"net/url"
	"regexp"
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

// addEvent записывает просмотр страницы или поиск. Ботов и администраторов не считаем.
func (s *Server) addEvent(r *http.Request, u *store.User) (any, error) {
	var in struct {
		Kind, Path, Referrer, Source, Medium, Campaign string
		Entry                                          bool
		Query, Category, City                          string
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.throttle(r, "event", 120, time.Minute); err != nil {
		return nil, err
	}
	ok := map[string]bool{"ok": true}
	ua := clip(r.UserAgent(), 400)
	if ua == "" || reBot.MatchString(ua) || u.Admin() {
		return ok, nil
	}
	e := store.Event{Kind: in.Kind, IP: clip(s.clientIP(r), 64), UserAgent: ua}
	if u != nil {
		e.UserID = &u.ID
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
