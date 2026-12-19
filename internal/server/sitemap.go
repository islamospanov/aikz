package server

import (
	"encoding/xml"
	"log/slog"
	"net/http"
	"time"
)

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// sitemap отдаёт карту сайта для поисковиков: каталог, новости и опубликованные компании.
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	pages, err := s.Store.CompanyPages(r.Context())
	if err != nil {
		slog.Error("карта сайта", "err", err)
		http.Error(w, "что-то сломалось, попробуйте позже", http.StatusInternalServerError)
		return
	}
	set := struct {
		XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []sitemapURL `xml:"url"`
	}{URLs: []sitemapURL{{Loc: s.BaseURL + "/"}, {Loc: s.BaseURL + "/news"}}}
	for _, p := range pages {
		set.URLs = append(set.URLs, sitemapURL{
			Loc:     s.BaseURL + "/companies/" + p.Slug,
			LastMod: p.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	body, err := xml.Marshal(set)
	if err != nil {
		slog.Error("карта сайта", "err", err)
		http.Error(w, "что-то сломалось, попробуйте позже", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(xml.Header))
	w.Write(body)
}

// robots отдаёт правила для поисковых роботов. Остальной /api/ закрывать нельзя:
// страницы рисует браузер, и без данных робот увидит их пустыми.
func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte("User-agent: *\nDisallow: /api/admin/\nDisallow: /admin\nDisallow: /cabinet\n\nSitemap: " + s.BaseURL + "/sitemap.xml\n"))
}
