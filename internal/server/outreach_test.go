package server

import (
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

func TestInstagramField(t *testing.T) {
	for in, want := range map[string]string{
		"":            "",
		"@Company.KZ": "company.kz",
		"https://www.instagram.com/ai_lab/?hl=ru": "ai_lab",
		"instagram.com/ai_lab/":                   "ai_lab",
	} {
		got, err := instagram(in)
		if err != nil || got != want {
			t.Errorf("instagram(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"https://www.instagram.com/p/Cx1/", "two words", "https://instagram.com/", strings.Repeat("a", 31)} {
		if _, err := instagram(in); err == nil {
			t.Errorf("instagram(%q): ждали ошибку", in)
		}
	}
}

// A company without an email and a representative gets into the relay queue,
// and its employee becomes the representative at once through the invite link.
func TestOutreachInvite(t *testing.T) {
	s, st := testServer(t)
	ctx := t.Context()
	n := time.Now().UnixNano()
	hash, _ := auth.HashPassword("password1")
	adminEmail := fmt.Sprintf("admin-outreach-%d@example.com", n)
	if err := st.EnsureAdmin(ctx, adminEmail, hash); err != nil {
		t.Fatal(err)
	}
	admin := sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+adminEmail+`","password":"password1"}`, nil))

	// Instagram only: this contact is enough.
	body := fmt.Sprintf(`{"name":"Инста %d","tagline":"Делаем чат-ботов для бизнеса","description":"Описание компании для теста приглашений, не короче тридцати символов.",
		"city":"Алматы","instagram":"https://www.instagram.com/insta_%d/","categories":["chatbots"]}`, n, n)
	w := call(s, "POST", "/api/companies", body, admin)
	var c store.Company
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.Instagram != fmt.Sprintf("insta_%d", n) {
		t.Fatalf("карточка с Instagram: %d %s", w.Code, w.Body)
	}
	t.Cleanup(func() { st.DeleteCompany(ctx, c.ID) })

	queue := func() *store.Outreach {
		var o struct{ Outreach []store.Outreach }
		w := call(s, "GET", "/api/admin/overview", "", admin)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &o) != nil {
			t.Fatalf("обзор: %d %s", w.Code, w.Body)
		}
		for _, x := range o.Outreach {
			if x.CompanyID == c.ID {
				return &x
			}
		}
		return nil
	}
	if queue() != nil {
		t.Fatal("в очереди компания без заявок")
	}
	request := `{"name":"Клиент","contact":"client@example.com","message":"Нужен чат-бот для записи клиентов"}`
	for range 2 {
		if w := call(s, "POST", fmt.Sprintf("/api/companies/%d/requests", c.ID), request, nil); w.Code != 200 {
			t.Fatalf("заявка: %d %s", w.Code, w.Body)
		}
	}
	o := queue()
	if o == nil || o.Fresh != 2 || o.Total != 2 || o.InviteToken == "" {
		t.Fatalf("очередь: %+v", o)
	}
	token := o.InviteToken
	if again := queue(); again.InviteToken != token {
		t.Fatal("код приглашения меняется при каждом просмотре")
	}

	// The company has been messaged, so it leaves the queue until the next request.
	if w := call(s, "POST", fmt.Sprintf("/api/admin/companies/%d/relayed", c.ID), `{}`, admin); w.Code != 200 {
		t.Fatalf("отметка: %d %s", w.Code, w.Body)
	}
	if queue() != nil {
		t.Fatal("после отметки компания осталась в очереди")
	}
	call(s, "POST", fmt.Sprintf("/api/companies/%d/requests", c.ID), request, nil)
	if o := queue(); o == nil || o.Fresh != 1 || o.Total != 3 || o.InviteToken != token {
		t.Fatalf("после новой заявки: %+v", o)
	}

	user := func(name string) *http.Cookie {
		email := fmt.Sprintf("%s-%d@example.com", name, n)
		u, err := st.CreateUser(ctx, email, "Тест", hash, "ru")
		if err != nil {
			t.Fatal(err)
		}
		tok, _ := st.CreateEmailVerification(ctx, u.ID)
		if _, err := st.VerifyEmail(ctx, tok); err != nil {
			t.Fatal(err)
		}
		return sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+email+`","password":"password1"}`, nil))
	}
	claim := func(cookie *http.Cookie, invite string) *httptest.ResponseRecorder {
		return call(s, "POST", fmt.Sprintf("/api/companies/%d/claim", c.ID), `{"comment":"","invite":"`+invite+`"}`, cookie)
	}

	stranger, owner := user("stranger"), user("owner")
	if w := claim(stranger, "wrong"); w.Code != 400 {
		t.Fatalf("чужой код: %d %s", w.Code, w.Body)
	}
	if w := claim(owner, token); w.Code != 200 || !strings.Contains(w.Body.String(), `"approved":true`) {
		t.Fatalf("код из приглашения: %d %s", w.Code, w.Body)
	}
	got, _ := st.Company(ctx, store.CompanyFilter{ID: c.ID})
	if !got.Claimed {
		t.Fatal("после приглашения у карточки нет представителя")
	}
	if queue() != nil {
		t.Fatal("подтверждённая компания осталась в очереди")
	}
	// The representative sees requests sent before the confirmation.
	var cab struct{ Inbox []store.Request }
	json.Unmarshal(call(s, "GET", "/api/my", "", owner).Body.Bytes(), &cab)
	if len(cab.Inbox) != 3 {
		t.Fatalf("входящие представителя: %d", len(cab.Inbox))
	}
	// The code is single-use.
	if w := claim(stranger, token); w.Code == 200 {
		t.Fatal("код сработал повторно")
	}
}
