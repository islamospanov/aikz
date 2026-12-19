package server

import (
	"context"
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
	"time"

	"aikz/internal/store"
)

func TestSitemap(t *testing.T) {
	s, st := testServer(t)
	ctx := t.Context()
	n := time.Now().UnixNano()
	add := func(name, status string) string {
		t.Helper()
		c := &store.Company{Name: fmt.Sprintf("%s %d", name, n), Status: status}
		if err := st.SaveCompany(ctx, c); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.DeleteCompany(context.Background(), c.ID) })
		return "http://aikz.test/companies/" + c.Slug
	}
	published, pending := add("Sitemap published", store.StatusPublished), add("Sitemap pending", store.StatusPending)

	w := call(s, "GET", "/sitemap.xml", "", nil)
	if ct := w.Header().Get("Content-Type"); w.Code != 200 || !strings.HasPrefix(ct, "application/xml") {
		t.Fatalf("карта сайта: %d %s", w.Code, ct)
	}
	var got struct {
		XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []sitemapURL `xml:"url"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	lastMod := map[string]string{}
	for _, u := range got.URLs {
		lastMod[u.Loc] = u.LastMod
	}
	for _, loc := range []string{"http://aikz.test/", "http://aikz.test/news", published} {
		if _, ok := lastMod[loc]; !ok {
			t.Errorf("в карте нет %s", loc)
		}
	}
	if _, err := time.Parse(time.RFC3339, lastMod[published]); err != nil {
		t.Errorf("lastmod: %v", err)
	}
	if _, ok := lastMod[pending]; ok {
		t.Error("в карту попала неопубликованная компания")
	}
}

func TestRobots(t *testing.T) {
	w := call(New(Config{BaseURL: "https://aikz.test"}), "GET", "/robots.txt", "", nil)
	if ct := w.Header().Get("Content-Type"); w.Code != 200 || !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("robots.txt: %d %s", w.Code, ct)
	}
	want := "User-agent: *\nDisallow: /api/admin/\nDisallow: /admin\nDisallow: /cabinet\n\nSitemap: https://aikz.test/sitemap.xml\n"
	if got := w.Body.String(); got != want {
		t.Errorf("robots.txt:\n%s", got)
	}
}
