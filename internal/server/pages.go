package server

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"aikz/internal/i18n"
	"aikz/internal/store"
)

const siteName = "ИИ-компании Казахстана"

//go:embed pages.html
var pagesHTML string

// pages — шаблоны по языкам: t, date и ссылки уже знают свой язык.
var pages = func() map[string]*template.Template {
	out := map[string]*template.Template{}
	for _, lang := range i18n.Langs {
		out[lang] = template.Must(template.New("").Funcs(template.FuncMap{
			"t":    func(ru string, args ...any) string { return i18n.T(lang, ru, args...) },
			"date": func(t time.Time) string { return i18n.Date(lang, t) },
			"year": func(y *int) int { return *y }, // иначе %d напечатает адрес
			"base": func() string { return i18n.Prefix(lang) },
			"home": func() string { return i18n.Path(lang, "/") },
			"logo": func() template.HTML {
				return template.HTML(strings.NewReplacer("<kz>", `<span class="logo-kz">`, "</kz>", "</span>").
					Replace(i18n.T(lang, "ИИ-компании <kz>Казахстана</kz>")))
			},
			"lines": func(s string) []string {
				return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
			},
		}).Parse(pagesHTML))
	}
	return out
}()

var ogLocales = map[string]string{i18n.RU: "ru_RU", i18n.KK: "kk_KZ", i18n.EN: "en_US", i18n.TH: "th_TH", i18n.ZH: "zh_CN"}

// alternate — та же страница на другом языке.
type alternate struct{ Lang, URL, Path, Label string }

var langLabels = map[string]string{i18n.RU: "RU", i18n.KK: "ҚАЗ", i18n.EN: "EN", i18n.TH: "ไทย", i18n.ZH: "中文"}

// bootQuery — ответ API, вложенный в страницу: React берёт его вместо первого запроса.
// Key совпадает с queryKey в web/src.
type bootQuery struct {
	Key  []any `json:"key"`
	Data any   `json:"data"`
}

// page — публичная страница: что попадёт в <head> и в #root.
type page struct {
	Lang, OGLocale                string
	Alternates                    []alternate
	Site, Title, Description, URL string
	NoIndex                       bool
	LD                            any // разметка schema.org
	Boot                          []bootQuery

	H1, Lead  string
	Home      bool   // главная, без услуги и города в адресе
	Service   string // slug услуги
	Catalog   *catalogData
	Companies []store.Company
	News      []store.News

	Company *store.Company
	City    *store.City
	Reviews []store.Review
}

// ServiceName — название услуги по slug, для шаблона.
func (p *page) ServiceName(slug string) string {
	for _, c := range p.Catalog.Categories {
		if c.Slug == slug {
			return c.Name
		}
	}
	return slug
}

// CityName — название города на языке страницы.
func (p *page) CityName(ru string) string { return i18n.City(p.Lang, ru) }

func (p *page) t(ru string, args ...any) string { return i18n.T(p.Lang, ru, args...) }

type ld = map[string]any

// publicPage собирает страницу для поиска. ErrNotFound — такой страницы нет.
func (s *Server) publicPage(r *http.Request, lang, path string) (*page, error) {
	ctx := r.Context()
	p := &page{Lang: lang, OGLocale: ogLocales[lang], Site: i18n.T(lang, siteName), URL: s.link(lang, path)}
	for _, l := range i18n.Langs {
		p.Alternates = append(p.Alternates, alternate{Lang: l, URL: s.link(l, path), Path: i18n.Path(l, path), Label: langLabels[l]})
	}
	if path == "/news" {
		return p, s.newsPage(ctx, p)
	}
	var err error
	if p.Catalog, err = s.catalogData(ctx, lang); err != nil {
		return nil, err
	}
	kind, slug, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	switch {
	case kind == "companies" && slug != "":
		return p, s.companyPage(ctx, p, slug)
	case path == "/", (kind == "services" || kind == "cities") && slug != "":
		return p, s.catalogPage(r, p, kind, slug)
	}
	return nil, store.ErrNotFound
}

func (s *Server) newsPage(ctx context.Context, p *page) (err error) {
	p.H1 = p.t("Новости об искусственном интеллекте")
	p.Title = p.H1 + " — " + p.Site
	p.Lead = p.t("Собираем из казахстанских и мировых изданий. Короткое резюме пишет ИИ, полный текст — по ссылке на источник.")
	p.Description = p.Lead
	if p.News, err = s.Store.ListNews(ctx, 0, 20, false); err != nil {
		return err
	}
	p.Boot = []bootQuery{{[]any{"news", "feed", false}, ld{"pages": []any{p.News}, "pageParams": []int{0}}}}
	return nil
}

// catalogPage — главная, страница услуги (/services/<slug>) или города (/cities/<slug>).
func (s *Server) catalogPage(r *http.Request, p *page, kind, slug string) (err error) {
	ctx, q := r.Context(), r.URL.Query()
	f := store.CompanyFilter{Status: store.StatusPublished, Query: strings.TrimSpace(q.Get("q")), City: q.Get("city")}
	switch kind {
	case "services":
		i := -1
		for j, c := range p.Catalog.Categories {
			if c.Slug == slug {
				i = j
			}
		}
		if i < 0 {
			return store.ErrNotFound
		}
		c := p.Catalog.Categories[i]
		f.Category, p.Service = c.Slug, c.Slug
		p.H1 = p.t("%s: компании Казахстана", c.Name)
		p.Title = p.t("%s — отзывы и заявка", p.H1)
		p.Lead, p.Description = c.Intro, c.Intro
	case "cities":
		f.City = ""
		for _, c := range p.Catalog.Cities {
			if c.Slug == slug {
				f.City = c.Name
				break
			}
		}
		if f.City == "" {
			return store.ErrNotFound
		}
		city := i18n.City(p.Lang, f.City)
		p.H1 = p.t("ИИ-компании: %s", city)
		p.Title = p.t("%s — услуги, отзывы и заявка", p.H1)
		p.Lead = p.t("Кто внедряет и интегрирует ИИ: %s. Выберите услугу, сравните компании по отзывам и оставьте заявку.", city)
		p.Description = p.Lead
	default:
		p.Home = true
		p.Title = p.t("ИИ-компании Казахстана: у кого заказать внедрение и интеграцию ИИ")
		p.Description = p.t("Каталог компаний, которые внедряют искусственный интеллект в Казахстане: услуги, отзывы клиентов, заявка в один шаг и лента новостей об ИИ.")
		p.H1 = p.t("Кто внедряет ИИ в Казахстане")
		p.Lead = p.t("Компании, которые делают чат-ботов, компьютерное зрение, аналитику, автоматизацию и интеграцию ИИ. Сравните по отзывам и оставьте заявку — без звонков и поиска контактов.")
	}
	if p.Companies, err = s.Store.Companies(ctx, f); err != nil {
		return err
	}
	if p.News, err = s.Store.ListNews(ctx, 0, 5, false); err != nil {
		return err
	}
	// Пустая страница услуги в поиске бесполезна: откроем её, когда появятся компании.
	p.NoIndex = !p.Home && len(p.Companies) == 0
	p.Boot = []bootQuery{
		{[]any{"catalog"}, p.Catalog},
		{[]any{"companies", f.Query, f.Category, f.City}, p.Companies},
		{[]any{"news", "home"}, p.News},
	}
	items := []ld{}
	for i, c := range p.Companies {
		items = append(items, ld{"@type": "ListItem", "position": i + 1, "name": c.Name, "url": s.link(p.Lang, "/companies/"+c.Slug)})
	}
	p.LD = ld{"@context": "https://schema.org", "@graph": []ld{
		{"@type": "WebSite", "@id": s.BaseURL + "/#site", "url": s.BaseURL + "/", "name": p.Site, "inLanguage": i18n.Langs},
		{"@type": "CollectionPage", "url": p.URL, "name": p.H1, "description": p.Description, "inLanguage": p.Lang,
			"isPartOf":   ld{"@id": s.BaseURL + "/#site"},
			"mainEntity": ld{"@type": "ItemList", "numberOfItems": len(items), "itemListElement": items}},
	}}
	return nil
}

func (s *Server) companyPage(ctx context.Context, p *page, slug string) error {
	c, err := s.Store.Company(ctx, store.CompanyFilter{Slug: slug, Status: store.StatusPublished})
	if err != nil {
		return err
	}
	p.Company = c
	if p.Reviews, err = s.Store.CompanyReviews(ctx, c.ID); err != nil {
		return err
	}
	for i := range p.Catalog.Cities {
		if p.Catalog.Cities[i].Name == c.City {
			p.City = &p.Catalog.Cities[i]
		}
	}
	p.Title = p.t("%s — услуги ИИ, отзывы и контакты", c.Name)
	p.Description = c.Tagline
	if c.City != "" {
		p.Description += ". " + p.CityName(c.City)
	}
	p.Boot = []bootQuery{
		{[]any{"catalog"}, p.Catalog},
		{[]any{"company", c.Slug}, ld{"company": c, "reviews": p.Reviews, "canManage": false, "draft": nil}},
	}

	org := ld{"@type": "Organization", "@id": p.URL + "#company", "name": c.Name, "description": c.Tagline, "mainEntityOfPage": p.URL}
	set := func(key, v string) {
		if v != "" {
			org[key] = v
		}
	}
	set("url", c.Website)
	set("email", c.Email)
	set("telephone", c.Phone)
	if c.City != "" {
		org["address"] = ld{"@type": "PostalAddress", "addressLocality": p.CityName(c.City)}
	}
	if c.FoundedYear != nil {
		org["foundingDate"] = fmt.Sprint(*c.FoundedYear)
	}
	services := []string{}
	for _, slug := range c.Categories {
		services = append(services, p.ServiceName(slug))
	}
	org["knowsAbout"] = services
	same := []string{}
	if c.Telegram != "" {
		same = append(same, "https://t.me/"+c.Telegram)
	}
	if c.Instagram != "" {
		same = append(same, "https://www.instagram.com/"+c.Instagram+"/")
	}
	if len(same) > 0 {
		org["sameAs"] = same
	}
	if c.Reviews > 0 {
		org["aggregateRating"] = ld{"@type": "AggregateRating", "ratingValue": fmt.Sprintf("%.1f", c.Rating), "reviewCount": c.Reviews, "bestRating": 5, "worstRating": 1}
	}
	p.LD = ld{"@context": "https://schema.org", "@graph": []ld{
		org,
		{"@type": "WebPage", "url": p.URL, "name": p.Title, "inLanguage": p.Lang, "dateModified": c.UpdatedAt.UTC().Format(time.RFC3339), "mainEntity": ld{"@id": p.URL + "#company"}},
		{"@type": "BreadcrumbList", "itemListElement": []ld{
			{"@type": "ListItem", "position": 1, "name": p.Site, "item": s.link(p.Lang, "/")},
			{"@type": "ListItem", "position": 2, "name": c.Name, "item": p.URL},
		}},
	}}
	return nil
}
