package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aikz/internal/auth"
	"aikz/internal/store"
)

func TestStats(t *testing.T) {
	s, st := testServer(t)
	s.TrustProxy = true
	ctx := t.Context()
	n := time.Now().UnixNano()
	const browser = "Mozilla/5.0 (X11; Linux x86_64) Firefox/150.0"
	hash, _ := auth.HashPassword("password1")
	adminEmail, userEmail := fmt.Sprintf("admin-stats-%d@example.com", n), fmt.Sprintf("stats-%d@example.com", n)
	if err := st.EnsureAdmin(ctx, adminEmail, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, userEmail, "Тест", hash, "ru"); err != nil {
		t.Fatal(err)
	}
	login := func(email string) *http.Cookie {
		return sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+email+`","password":"password1"}`, nil))
	}
	admin, user := login(adminEmail), login(userEmail)

	// Each run has its own address: the database is shared, and limits and visitors are counted by address.
	send := func(ip, ua, body string, cookie *http.Cookie) int {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/events", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", ua)
		r.Header.Set("CF-Connecting-IP", fmt.Sprintf("%s-%d", ip, n))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	path, source, query := fmt.Sprintf("/companies/stats-%d", n), fmt.Sprintf("reels-%d", n), fmt.Sprintf("Дрон %d", n)
	view := `{"kind":"view","path":"` + path + `?invite=secret","entry":true,"source":"` + source + `","referrer":"https://www.google.com/search?q=x"}`
	search := `{"kind":"search","query":"` + query + `"}`

	for _, c := range []struct {
		ip, ua, body string
		cookie       *http.Cookie
		code         int
	}{
		{"a", browser, view, nil, 200},
		{"a", browser, view, nil, 200},
		{"b", browser, view, nil, 200},
		{"bot", "Mozilla/5.0 (compatible; Googlebot/2.1)", view, nil, 200}, // not counted
		{"adm", browser, view, admin, 200},                                 // not counted
		{"a", browser, search, nil, 200},
		{"b", browser, strings.ToLower(search), user, 200},
		{"a", browser, `{"kind":"search","query":"a\u0000b` + fmt.Sprint(n) + `"}`, nil, 200},
		{"a", browser, `{"kind":"search"}`, nil, 400},
		{"a", browser, `{"kind":"view","path":"evil"}`, nil, 400},
		{"a", browser, `{"kind":"other"}`, nil, 400},
	} {
		if got := send(c.ip, c.ua, c.body, c.cookie); got != c.code {
			t.Errorf("событие %s: %d, ждали %d", c.body, got, c.code)
		}
	}

	if w := call(s, "GET", "/api/admin/stats", "", user); w.Code != 403 {
		t.Fatalf("статистика не админу: %d", w.Code)
	}
	if w := call(s, "GET", "/api/admin/stats?days=0", "", admin); w.Code != 400 {
		t.Fatalf("период 0: %d", w.Code)
	}
	// The summary lists are truncated and the database is shared: check only our own rows for today.
	var got store.Stats
	w := call(s, "GET", "/api/admin/stats?days=7", "", admin)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("статистика: %d %s", w.Code, w.Body)
	}
	if len(got.Days) != 7 || got.Days[6].Views < 3 || got.Days[6].Visitors < 2 {
		t.Errorf("дни: %+v", got.Days)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Error("в статистику попал код приглашения")
	}
	found := 0
	for _, p := range got.Pages {
		if p.Path == path {
			found++
			if p.Views != 3 || p.Visitors != 2 {
				t.Errorf("страница: %+v", p)
			}
		}
	}
	for _, x := range got.Sources {
		if x.Source == source {
			found++
			if x.Visitors != 2 {
				t.Errorf("источник: %+v", x)
			}
		}
	}
	for _, q := range got.Empty {
		if q.Query == strings.ToLower(query) {
			found++
			if q.Count != 2 || q.Visitors != 2 || len(q.Emails) != 1 || q.Emails[0] != userEmail {
				t.Errorf("поиск без результатов: %+v", q)
			}
		}
	}
	if found != 3 {
		t.Errorf("в сводке нашлось %d строк из 3: %s", found, w.Body)
	}
}

func TestReferrerHost(t *testing.T) {
	s := New(Config{BaseURL: "https://aikz.test"})
	for in, want := range map[string]string{
		"": "", "https://www.Google.com/search?q=1": "google.com", "https://aikz.test/news": "", "android-app://x": "",
	} {
		if got := s.referrerHost(in); got != want {
			t.Errorf("referrerHost(%q) = %q, ждали %q", in, got, want)
		}
	}
}

// Profile funnel: view, contact click, started and sent request.
func TestStatsFunnel(t *testing.T) {
	s, st := testServer(t)
	s.TrustProxy = true
	ctx := t.Context()
	n := time.Now().UnixNano()
	hash, _ := auth.HashPassword("password1")
	owner, err := st.CreateUser(ctx, fmt.Sprintf("funnel-%d@example.com", n), "Тест", hash, "ru")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := st.CreateSession(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	ownerCookie := &http.Cookie{Name: cookieName, Value: token}
	newCompany := func(name, status string) *store.Company {
		c := &store.Company{Name: fmt.Sprintf("%s %d", name, n), City: "Алматы", Status: status, OwnerID: &owner.ID}
		if err := st.SaveCompany(ctx, c); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.DeleteCompany(context.Background(), c.ID) })
		return c
	}
	c, hidden := newCompany("Воронка", store.StatusPublished), newCompany("Скрытая", store.StatusPending)
	before, err := st.Stats(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}

	post := func(ip, path, body string, cookie *http.Cookie, code int) {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", "Mozilla/5.0 Firefox/150.0")
		r.Header.Set("CF-Connecting-IP", fmt.Sprintf("f%s-%d", ip, n))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != code {
			t.Errorf("%s %s: %d %s, ждали %d", path, body, w.Code, w.Body, code)
		}
	}
	event := func(ip, body string, cookie *http.Cookie, code int) {
		t.Helper()
		post(ip, "/api/events", body, cookie, code)
	}
	view := `{"kind":"view","path":"/companies/` + c.Slug + `"}`
	contact := func(id int64, channel string) string {
		return fmt.Sprintf(`{"kind":"contact","company":%d,"channel":"%s"}`, id, channel)
	}
	form := fmt.Sprintf(`{"kind":"form","company":%d}`, c.ID)
	requests := fmt.Sprintf("/api/companies/%d/requests", c.ID)

	for _, ip := range []string{"a", "b", "c", "d"} {
		event(ip, view, nil, 200)
	}
	event("a", contact(c.ID, "website"), nil, 200)
	event("a", contact(c.ID, "website"), nil, 200)
	event("a", contact(c.ID, "telegram"), nil, 200)
	event("b", form, nil, 200)
	event("c", form, nil, 200)
	post("c", requests, `{"name":"Клиент","contact":"client@example.com","message":"Нужен чат-бот для записи клиентов"}`, nil, 200)
	post("d", requests, `{"name":"Клиент","contact":"client@example.com","message":"коротко"}`, nil, 400) // not counted
	// The representative is not counted on their own profile.
	event("own", view, ownerCookie, 200)
	event("own", contact(c.ID, "email"), ownerCookie, 200)

	event("a", contact(c.ID, "fax"), nil, 400)
	event("a", contact(0, "website"), nil, 404)
	event("a", contact(hidden.ID, "website"), nil, 404)
	event("a", `{"kind":"request"}`, nil, 400) // only the server records a sent request

	got, err := st.Stats(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := store.StatsCard{Slug: c.Slug, Name: c.Name, Cards: 4, Contacts: 1, Forms: 2, Requests: 1, Website: 1, Telegram: 1}
	found := false
	for _, x := range got.Companies {
		if x.Slug == c.Slug {
			found = true
			if x != want {
				t.Errorf("карточка: %+v, ждали %+v", x, want)
			}
		}
	}
	if !found {
		t.Errorf("компании нет в сводке: %+v", got.Companies)
	}
	b, f := before.Funnel, got.Funnel
	diff := store.StatsFunnel{Cards: f.Cards - b.Cards, Leads: f.Leads - b.Leads, Contacts: f.Contacts - b.Contacts,
		Forms: f.Forms - b.Forms, Requests: f.Requests - b.Requests}
	if diff != (store.StatsFunnel{Cards: 4, Leads: 2, Contacts: 1, Forms: 2, Requests: 1}) {
		t.Errorf("воронка: %+v", diff)
	}
}
