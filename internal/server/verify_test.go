package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"aikz/internal/auth"
	"aikz/internal/store"
)

const companyBody = `{"name":"Тест %d","tagline":"Проверяем модерацию карточек","description":"Описание компании для теста модерации, не короче тридцати символов.",
	"city":"Алматы","website":"example.kz","categories":["genai"]}`

func TestEmailVerification(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	email := fmt.Sprintf("verify-%d@example.com", time.Now().UnixNano())

	w := call(s, "POST", "/api/auth/register", `{"email":"`+email+`","name":"Тест","password":"password1"}`, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"emailVerified":false`) {
		t.Fatalf("регистрация: %d %s", w.Code, w.Body)
	}
	session := sessionCookie(w)

	// Without verification you can't submit a company, but you can request the email again.
	if w := call(s, "POST", "/api/companies", fmt.Sprintf(companyBody, 1), session); w.Code != 403 {
		t.Fatalf("компания без подтверждения: %d %s", w.Code, w.Body)
	}
	if w := call(s, "POST", "/api/auth/verify/resend", `{}`, session); w.Code != 200 {
		t.Fatalf("повторное письмо: %d %s", w.Code, w.Body)
	}

	u, err := st.UserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.CreateEmailVerification(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreateEmailVerification(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := call(s, "POST", "/api/auth/verify", `{"token":"`+first+`"}`, nil); w.Code != 400 {
		t.Fatalf("старая ссылка: %d %s", w.Code, w.Body)
	}

	// The link was opened on another device: verification also signs the user in.
	w = call(s, "POST", "/api/auth/verify", `{"token":"`+token+`"}`, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"emailVerified":true`) || sessionCookie(w) == nil {
		t.Fatalf("подтверждение: %d %s", w.Code, w.Body)
	}
	if w := call(s, "POST", "/api/auth/verify", `{"token":"`+token+`"}`, nil); w.Code != 400 {
		t.Fatalf("повторное подтверждение: %d %s", w.Code, w.Body)
	}
	// The earlier session sees the verification too.
	if w := call(s, "GET", "/api/me", "", session); !strings.Contains(w.Body.String(), `"emailVerified":true`) {
		t.Fatalf("me после подтверждения: %s", w.Body)
	}
	if w := call(s, "POST", "/api/companies", fmt.Sprintf(companyBody, time.Now().UnixNano()), session); w.Code != 200 {
		t.Fatalf("компания после подтверждения: %d %s", w.Code, w.Body)
	}
}

func TestPasswordResetVerifiesEmail(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	hash, _ := auth.HashPassword("old-password")
	u, err := st.CreateUser(ctx, fmt.Sprintf("reset-verify-%d@example.com", time.Now().UnixNano()), "Тест", hash, "ru")
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreatePasswordReset(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := call(s, "POST", "/api/auth/reset", `{"token":"`+token+`","password":"new-password"}`, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"emailVerified":true`) {
		t.Fatalf("сброс: %d %s", w.Code, w.Body)
	}
}

func TestCompanyModeration(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	n := time.Now().UnixNano()

	hash, _ := auth.HashPassword("password1")
	adminEmail := fmt.Sprintf("admin-%d@example.com", n)
	if err := st.EnsureAdmin(ctx, adminEmail, hash); err != nil {
		t.Fatal(err)
	}
	admin := sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+adminEmail+`","password":"password1"}`, nil))

	ownerEmail := fmt.Sprintf("owner-%d@example.com", n)
	owner := sessionCookie(call(s, "POST", "/api/auth/register", `{"email":"`+ownerEmail+`","name":"Владелец","password":"password1"}`, nil))
	u, _ := st.UserByEmail(ctx, ownerEmail)
	token, _ := st.CreateEmailVerification(ctx, u.ID)
	call(s, "POST", "/api/auth/verify", `{"token":"`+token+`"}`, nil)

	w := call(s, "POST", "/api/companies", fmt.Sprintf(companyBody, n), owner)
	var c store.Company
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.Status != store.StatusPending {
		t.Fatalf("подача: %d %s", w.Code, w.Body)
	}
	// During moderation the representative sees the profile, the catalog doesn't.
	if w := call(s, "GET", "/api/companies/"+c.Slug, "", nil); w.Code != 404 {
		t.Fatalf("чужой видит карточку на модерации: %d", w.Code)
	}

	status := func(st, note string, cookie *http.Cookie) int {
		return call(s, "POST", fmt.Sprintf("/api/admin/companies/%d/status", c.ID), `{"status":"`+st+`","note":"`+note+`"}`, cookie).Code
	}
	if code := status("published", "", owner); code != 403 {
		t.Fatalf("представитель публикует сам: %d", code)
	}
	if code := status("rejected", "Нужен рабочий сайт", admin); code != 200 {
		t.Fatalf("отказ: %d", code)
	}
	company := func() store.Company {
		var d struct{ Company store.Company }
		json.Unmarshal(call(s, "GET", "/api/companies/"+c.Slug, "", owner).Body.Bytes(), &d)
		return d.Company
	}
	if got := company(); got.Status != store.StatusRejected || got.ModerationNote != "Нужен рабочий сайт" {
		t.Fatalf("после отказа: %+v", got)
	}

	// An edit sends the profile back to moderation, the reason stays for the moderator.
	if w := call(s, "PUT", fmt.Sprintf("/api/companies/%d", c.ID), fmt.Sprintf(companyBody, n), owner); w.Code != 200 {
		t.Fatalf("правка: %d %s", w.Code, w.Body)
	}
	if got := company(); got.Status != store.StatusPending || got.ModerationNote != "Нужен рабочий сайт" {
		t.Fatalf("после правки: %+v", got)
	}

	if code := status("published", "", admin); code != 200 {
		t.Fatalf("публикация: %d", code)
	}
	if got := company(); got.Status != store.StatusPublished || got.ModerationNote != "" {
		t.Fatalf("после публикации: %+v", got)
	}
	if w := call(s, "GET", "/api/companies/"+c.Slug, "", nil); w.Code != 200 {
		t.Fatalf("опубликованная карточка не видна: %d", w.Code)
	}
}

// verifiedUser registers a user with a verified email and returns their session.
func verifiedUser(t *testing.T, s *Server, st *store.Store, email string) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	session := sessionCookie(call(s, "POST", "/api/auth/register", `{"email":"`+email+`","name":"Владелец","password":"password1"}`, nil))
	u, err := st.UserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreateEmailVerification(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if w := call(s, "POST", "/api/auth/verify", `{"token":"`+token+`"}`, nil); w.Code != 200 {
		t.Fatalf("подтверждение: %d %s", w.Code, w.Body)
	}
	return session
}

func TestCompanyDraftModeration(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	n := time.Now().UnixNano()

	hash, _ := auth.HashPassword("password1")
	adminEmail := fmt.Sprintf("admin-draft-%d@example.com", n)
	if err := st.EnsureAdmin(ctx, adminEmail, hash); err != nil {
		t.Fatal(err)
	}
	admin := sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+adminEmail+`","password":"password1"}`, nil))
	owner := verifiedUser(t, s, st, fmt.Sprintf("owner-draft-%d@example.com", n))

	var c store.Company
	json.Unmarshal(call(s, "POST", "/api/companies", fmt.Sprintf(companyBody, n), owner).Body.Bytes(), &c)
	if code := call(s, "POST", fmt.Sprintf("/api/admin/companies/%d/status", c.ID), `{"status":"published"}`, admin).Code; code != 200 {
		t.Fatalf("публикация: %d", code)
	}

	type detail struct {
		Company store.Company
		Draft   *store.Draft
	}
	get := func(cookie *http.Cookie) detail {
		var d detail
		json.Unmarshal(call(s, "GET", "/api/companies/"+c.Slug, "", cookie).Body.Bytes(), &d)
		return d
	}
	edit := func(name string) {
		t.Helper()
		body := strings.Replace(fmt.Sprintf(companyBody, n), fmt.Sprintf("Тест %d", n), name, 1)
		if w := call(s, "PUT", fmt.Sprintf("/api/companies/%d", c.ID), body, owner); w.Code != 200 {
			t.Fatalf("правка: %d %s", w.Code, w.Body)
		}
	}
	resolve := func(approve bool, at time.Time, note string) int {
		atJSON, _ := json.Marshal(at)
		return call(s, "POST", fmt.Sprintf("/api/admin/companies/%d/draft", c.ID),
			fmt.Sprintf(`{"approve":%t,"at":%s,"note":"%s"}`, approve, atJSON, note), admin).Code
	}

	// The edit goes to review, the catalog keeps the previous version, others can't see the edit.
	edit("Новое имя")
	if d := get(nil); d.Company.Name != c.Name || d.Draft != nil {
		t.Fatalf("каталог после правки: %+v", d)
	}
	d := get(owner)
	if d.Draft == nil || d.Draft.Status != "pending" || d.Draft.Fields.Name != "Новое имя" {
		t.Fatalf("правка у представителя: %+v", d.Draft)
	}
	if code := call(s, "POST", fmt.Sprintf("/api/admin/companies/%d/draft", c.ID), `{"approve":true}`, owner).Code; code != 403 {
		t.Fatalf("представитель одобряет сам: %d", code)
	}

	// The moderator was looking at an old version of the edit, so the decision is not applied.
	if code := resolve(true, d.Draft.At.Add(-time.Second), ""); code != 409 {
		t.Fatalf("устаревшая правка: %d", code)
	}
	if code := resolve(false, d.Draft.At, "Название не совпадает с сайтом"); code != 200 {
		t.Fatalf("отказ: %d", code)
	}
	if d := get(owner); d.Draft == nil || d.Draft.Status != "rejected" || d.Draft.Note != "Название не совпадает с сайтом" ||
		d.Company.Name != c.Name {
		t.Fatalf("после отказа: %+v", d)
	}

	edit("Ещё новее")
	d = get(owner)
	if d.Draft.Status != "pending" || d.Draft.Note == "" {
		t.Fatalf("повторная подача: %+v", d.Draft)
	}
	if code := resolve(true, d.Draft.At, ""); code != 200 {
		t.Fatalf("одобрение: %d", code)
	}
	if d := get(nil); d.Company.Name != "Ещё новее" {
		t.Fatalf("каталог после одобрения: %+v", d.Company)
	}
	if d := get(owner); d.Draft != nil {
		t.Fatalf("правка осталась после одобрения: %+v", d.Draft)
	}

	// An edit without changes submits nothing.
	edit("Ещё новее")
	if d := get(owner); d.Draft != nil {
		t.Fatalf("пустая правка: %+v", d.Draft)
	}
}
