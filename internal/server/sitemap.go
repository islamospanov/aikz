package server

import (
	"encoding/xml"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"aikz/internal/i18n"
	"aikz/internal/store"
)

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// sitemap serves the sitemap for search engines: the catalog, services and cities that have
// companies, and published companies, in every language.
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	cat, companies, err := s.listed(r)
	if err != nil {
		slog.Error("карта сайта", "err", err)
		http.Error(w, "что-то сломалось, попробуйте позже", http.StatusInternalServerError)
		return
	}
	set := struct {
		XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []sitemapURL `xml:"url"`
	}{}
	add := func(path, lastMod string) {
		for _, lang := range i18n.Langs {
			set.URLs = append(set.URLs, sitemapURL{Loc: s.link(lang, path), LastMod: lastMod})
		}
	}
	add("/", "")
	for _, c := range cat.Categories {
		add("/services/"+c.Slug, "")
	}
	for _, c := range cat.Cities {
		add("/cities/"+c.Slug, "")
	}
	for _, c := range companies {
		add("/companies/"+c.Slug, c.UpdatedAt.UTC().Format(time.RFC3339))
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

// robots serves the rules for crawlers. The rest of /api/ must stay open:
// the browser renders the pages, and without data a crawler would see them empty.
func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte("User-agent: *\nDisallow: /api/admin/\nDisallow: /admin\nDisallow: /cabinet\n\nSitemap: " + s.BaseURL + "/sitemap.xml\n"))
}

// listed returns published companies and the catalog with only the services that have companies.
func (s *Server) listed(r *http.Request) (*catalogData, []store.Company, error) {
	cat, err := s.catalogData(r.Context(), i18n.RU)
	if err != nil {
		return nil, nil, err
	}
	companies, err := s.Store.Companies(r.Context(), store.CompanyFilter{Status: store.StatusPublished, Lang: i18n.RU})
	cat.Categories = slices.DeleteFunc(cat.Categories, func(c store.Category) bool {
		return !slices.ContainsFunc(companies, func(co store.Company) bool { return slices.Contains(co.Categories, c.Slug) })
	})
	return cat, companies, err
}

// llms serves a Markdown summary of the catalog (llmstxt.org). There is no guarantee
// AI assistants read it: their main source is the pages themselves.
func (s *Server) llms(w http.ResponseWriter, r *http.Request) {
	cat, companies, err := s.listed(r)
	if err != nil {
		slog.Error("llms.txt", "err", err)
		http.Error(w, "что-то сломалось, попробуйте позже", http.StatusInternalServerError)
		return
	}
	var b strings.Builder
	link := func(name, path, note string) {
		fmt.Fprintf(&b, "- [%s](%s%s)", strings.NewReplacer("[", "(", "]", ")").Replace(clip(name, 200)), s.BaseURL, path)
		if note != "" {
			b.WriteString(": " + clip(note, 300))
		}
		b.WriteString("\n")
	}
	b.WriteString("# " + siteName + "\n\n> Каталог компаний, которые внедряют ИИ в Казахстане: услуги, отзывы, контакты и заявка.\n\n## Услуги\n\n")
	for _, c := range cat.Categories {
		link(c.Name, "/services/"+c.Slug, c.Intro)
	}
	b.WriteString("\n## Города\n\n")
	for _, c := range cat.Cities {
		link(c.Name, "/cities/"+c.Slug, "")
	}
	b.WriteString("\n## Компании\n\n")
	for _, c := range companies {
		link(c.Name, "/companies/"+c.Slug, strings.Trim(c.City+". "+c.Shown().Tagline, ". "))
	}
	b.WriteString("\n## Вопросы и ответы\n\n")
	for _, f := range faq[i18n.RU] {
		b.WriteString("### " + f.Q + "\n\n" + f.A + "\n\n")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(b.String()))
}
