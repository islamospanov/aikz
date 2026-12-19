package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"aikz/internal/store"
)

const testIndex = `<html><head><title>x</title><meta name="description" content="x"></head><body><div id="root"></div></body></html>`

func TestPublicPages(t *testing.T) {
	s, st := testServer(t)
	s.WebDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(s.WebDir, "index.html"), []byte(testIndex), 0o600); err != nil {
		t.Fatal(err)
	}
	n := time.Now().UnixNano()
	city := fmt.Sprintf("Город %d", n)
	year := 2019
	add := func(name, status string) *store.Company {
		t.Helper()
		c := &store.Company{Name: fmt.Sprintf("%s %d", name, n), Tagline: "Боты </script><b>", Description: "Первый абзац\nВторой абзац",
			City: city, Phone: "+7 700 000 00 01", FoundedYear: &year, Status: status, Categories: []string{"chatbots"}}
		if err := st.SaveCompany(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.DeleteCompany(context.Background(), c.ID) })
		return c
	}
	pub, pending := add("Страница", store.StatusPublished), add("Черновик", store.StatusPending)
	citySlug := store.Slugify(city)

	for _, tc := range []struct {
		path     string
		code     int
		contains []string
	}{
		{"/", 200, []string{pub.Name, `href="http://aikz.test/"`, faq["ru"][0].Q, `id="boot"`}},
		{"/services/chatbots", 200, []string{pub.Name, "Чат-боты и ассистенты: компании Казахстана", `href="http://aikz.test/services/chatbots"`}},
		{"/cities/" + citySlug, 200, []string{pub.Name, "ИИ-компании: " + city}},
		{"/companies/" + pub.Slug, 200, []string{"<h1>" + pub.Name, "<p>Второй абзац</p>", "/cities/" + citySlug, `"@type":"Organization"`}},
		{"/kk", 200, []string{pub.Name, `href="http://aikz.test/kk"`, `hreflang="en" href="http://aikz.test/en"`, `hreflang="x-default" href="http://aikz.test/"`, faq["kk"][0].Q, "Чат-боттар мен ассистенттер"}},
		{"/en/services/chatbots", 200, []string{"Chatbots and assistants: companies in Kazakhstan", `href="http://aikz.test/en/services/chatbots"`, `href="/en/companies/` + pub.Slug}},
		{"/en/companies/" + pub.Slug, 200, []string{"In business since 2019", "Not confirmed by the company", "/en/cities/" + citySlug}},
		{"/th/companies/" + pub.Slug, 200, []string{"ดำเนินงานตั้งแต่ปี 2019", `<meta property="og:locale" content="th_TH">`}},
		{"/zh/services/vision", 200, []string{"计算机视觉：哈萨克斯坦公司"}},
		{"/zh", 200, []string{faq["zh"][0].Q, `hreflang="th" href="http://aikz.test/th"`}},
		{"/en/login", 200, []string{"noindex", "AI companies of Kazakhstan"}},
		{"/en/nope", 404, []string{"noindex"}},
		{"/login", 200, []string{"noindex", `<div id="root"></div>`}},
		{"/companies/" + pending.Slug, 404, []string{"noindex"}},
		{"/services/nope", 404, []string{"noindex"}},
		{"/cities/nope", 404, []string{"noindex"}},
		{"/nope", 404, []string{"noindex"}},
	} {
		w := call(s, "GET", tc.path, "", nil)
		body := w.Body.String()
		if w.Code != tc.code {
			t.Errorf("%s: код %d, нужен %d", tc.path, w.Code, tc.code)
		}
		for _, want := range tc.contains {
			if !strings.Contains(body, want) {
				t.Errorf("%s: нет %q", tc.path, want)
			}
		}
		if strings.Contains(body, pending.Name) {
			t.Errorf("%s: видна неопубликованная компания", tc.path)
		}
		if strings.Contains(body, "Боты </script>") || strings.Contains(body, "ZgotmplZ") {
			t.Errorf("%s: текст не экранирован", tc.path)
		}
		for _, m := range regexp.MustCompile(`(?s)<script type="application/[^>]*>(.*?)</script>`).FindAllStringSubmatch(body, -1) {
			if !json.Valid([]byte(m[1])) {
				t.Errorf("%s: в script не JSON: %.200s", tc.path, m[1])
			}
		}
	}

	w := call(s, "GET", "/?category=chatbots&q=бот", "", nil)
	if loc := w.Header().Get("Location"); w.Code != 301 || !strings.HasPrefix(loc, "/services/chatbots?q=") {
		t.Errorf("старая ссылка на услугу: %d %s", w.Code, loc)
	}
	for path, want := range map[string]string{"/news": "/", "/th/news": "/th"} {
		if w := call(s, "GET", path, "", nil); w.Code != 301 || w.Header().Get("Location") != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Header().Get("Location"))
		}
	}
	llms := call(s, "GET", "/llms.txt", "", nil).Body.String()
	if !strings.Contains(llms, "/companies/"+pub.Slug) || strings.Contains(llms, pending.Name) {
		t.Error("llms.txt: не те компании")
	}
	if sm := call(s, "GET", "/sitemap.xml", "", nil).Body.String(); !strings.Contains(sm, "/services/chatbots<") || !strings.Contains(sm, "/cities/"+citySlug+"<") {
		t.Error("в карте сайта нет услуги или города")
	}
}
