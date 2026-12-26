package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"aikz/internal/auth"
	"aikz/internal/db"
	"aikz/internal/store"
)

// testServer starts a server on the database from AIKZ_TEST_DATABASE_URL; without it the test is skipped.
func testServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	url := os.Getenv("AIKZ_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AIKZ_TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	return New(Config{Store: st, BaseURL: "http://aikz.test"}), st
}

func call(s *Server, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func sessionCookie(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName && c.Value != "" {
			return c
		}
	}
	return nil
}

func TestPasswordReset(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	email := fmt.Sprintf("reset-%d@example.com", time.Now().UnixNano())
	hash, _ := auth.HashPassword("old-password")
	u, err := st.CreateUser(ctx, email, "Тест", hash, "ru")
	if err != nil {
		t.Fatal(err)
	}
	oldToken, _, err := st.CreateSession(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	oldSession := &http.Cookie{Name: cookieName, Value: oldToken}

	// The response is the same for existing and unknown emails.
	for _, addr := range []string{email, "nobody-" + email} {
		if w := call(s, "POST", "/api/auth/forgot", `{"email":"`+addr+`"}`, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
			t.Fatalf("forgot %s: %d %s", addr, w.Code, w.Body)
		}
	}

	// A new link cancels the previous one.
	first, err := st.CreatePasswordReset(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreatePasswordReset(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := call(s, "POST", "/api/auth/reset", `{"token":"`+first+`","password":"new-password"}`, nil); w.Code != 400 {
		t.Fatalf("старый токен: %d %s", w.Code, w.Body)
	}

	if w := call(s, "POST", "/api/auth/reset", `{"token":"`+token+`","password":"short"}`, nil); w.Code != 400 {
		t.Fatalf("короткий пароль: %d %s", w.Code, w.Body)
	}

	w := call(s, "POST", "/api/auth/reset", `{"token":"`+token+`","password":"new-password"}`, nil)
	if w.Code != 200 {
		t.Fatalf("сброс: %d %s", w.Code, w.Body)
	}
	newSession := sessionCookie(w)
	if newSession == nil {
		t.Fatal("после сброса нет cookie сессии")
	}
	if w := call(s, "GET", "/api/my", "", newSession); w.Code != 200 {
		t.Fatalf("новая сессия: %d %s", w.Code, w.Body)
	}
	if w := call(s, "GET", "/api/my", "", oldSession); w.Code != 401 {
		t.Fatalf("старая сессия должна закрыться: %d", w.Code)
	}

	// The link is single-use.
	if w := call(s, "POST", "/api/auth/reset", `{"token":"`+token+`","password":"other-password"}`, nil); w.Code != 400 {
		t.Fatalf("повторный сброс: %d %s", w.Code, w.Body)
	}

	if w := call(s, "POST", "/api/auth/login", `{"email":"`+email+`","password":"old-password"}`, nil); w.Code != 401 {
		t.Fatalf("старый пароль: %d", w.Code)
	}
	if w := call(s, "POST", "/api/auth/login", `{"email":"`+email+`","password":"new-password"}`, nil); w.Code != 200 {
		t.Fatalf("новый пароль: %d %s", w.Code, w.Body)
	}
}
