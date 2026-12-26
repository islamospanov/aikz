package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"aikz/internal/auth"
	"aikz/internal/store"
)

// The city is optional: a profile without one is published, appears in the catalog
// and doesn't add an empty city to the filter.
func TestCompanyWithoutCity(t *testing.T) {
	s, st := testServer(t)
	n := time.Now().UnixNano()
	hash, err := auth.HashPassword("password1")
	if err != nil {
		t.Fatal(err)
	}
	adminEmail := fmt.Sprintf("admin-city-%d@example.com", n)
	if err := st.EnsureAdmin(t.Context(), adminEmail, hash); err != nil {
		t.Fatal(err)
	}
	admin := sessionCookie(call(s, "POST", "/api/auth/login", `{"email":"`+adminEmail+`","password":"password1"}`, nil))

	var in map[string]any
	if err := json.Unmarshal(fmt.Appendf(nil, companyBody, n), &in); err != nil {
		t.Fatal(err)
	}
	delete(in, "city")
	body, _ := json.Marshal(in)
	w := call(s, "POST", "/api/companies", string(body), admin)
	var c store.Company
	json.Unmarshal(w.Body.Bytes(), &c)
	if w.Code != 200 || c.City != "" || c.Status != store.StatusPublished {
		t.Fatalf("карточка без города: %d %s", w.Code, w.Body)
	}
	t.Cleanup(func() { st.DeleteCompany(t.Context(), c.ID) })

	if w := call(s, "GET", "/api/companies", "", nil); !strings.Contains(w.Body.String(), c.Slug) {
		t.Error("карточки без города нет в каталоге")
	}
	cities, err := st.Cities(t.Context(), "ru")
	if err != nil {
		t.Fatal(err)
	}
	for _, city := range cities {
		if city.Name == "" {
			t.Error("пустой город попал в фильтр")
		}
	}
}
