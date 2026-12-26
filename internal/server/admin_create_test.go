package server

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"aikz/internal/auth"
	"aikz/internal/store"
)

// An administrator's profile is published at once and without a representative:
// the site marks it as not confirmed by the company.
func TestAdminCreatePublished(t *testing.T) {
	s, st := testServer(t)
	n := time.Now().UnixNano()
	hash, err := auth.HashPassword("password1")
	if err != nil {
		t.Fatal(err)
	}
	adminEmail := fmt.Sprintf("admin-create-%d@example.com", n)
	if err := st.EnsureAdmin(t.Context(), adminEmail, hash); err != nil {
		t.Fatal(err)
	}
	admin := sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+adminEmail+`","password":"password1"}`, nil))

	w := call(s, "POST", "/api/companies", fmt.Sprintf(companyBody, n), admin)
	var c store.Company
	json.Unmarshal(w.Body.Bytes(), &c)
	if w.Code != 200 || c.Status != store.StatusPublished || c.Claimed {
		t.Fatalf("карточка администратора: %d %s", w.Code, w.Body)
	}
	t.Cleanup(func() { st.DeleteCompany(t.Context(), c.ID) })
}
