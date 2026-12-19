package server

import (
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"aikz/internal/store"
)

const siteName = "ИИ-компании Казахстана"

//go:embed pages.html
var pagesHTML string

var months = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"date": func(t time.Time) string {
		return fmt.Sprintf("%d %s %d г.", t.Day(), months[t.Month()-1], t.Year())
	},
	"lines": func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
	},
}).Parse(pagesHTML))

// bootQuery — ответ API, вложенный в страницу: React берёт его вместо первого запроса.
// Key совпадает с queryKey в web/src.
type bootQuery struct {
	Key  []any `json:"key"`
	Data any   `json:"data"`
}

// page — публичная страница: что попадёт в <head> и в #root.
type page struct {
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

type ld = map[string]any

// publicPage собирает страницу для поиска. ErrNotFound — такой страницы нет.
func (s *Server) publicPage(r *http.Request, path string) (*page, error) {
	ctx := r.Context()
	p := &page{Site: siteName, URL: s.BaseURL + path}
	if path == "/news" {
		return p, s.newsPage(ctx, p)
	}
	var err error
	if p.Catalog, err = s.catalogData(ctx); err != nil {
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
	p.Title = "Новости об искусственном интеллекте — " + siteName
	p.H1 = "Новости об искусственном интеллекте"
	p.Lead = "Собираем из казахстанских и мировых изданий. Короткое резюме пишет ИИ, полный текст — по ссылке на источник."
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
		p.H1 = c.Name + ": компании Казахстана"
		p.Title = p.H1 + " — отзывы и заявка"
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
		p.H1 = "ИИ-компании: " + f.City
		p.Title = p.H1 + " — услуги, отзывы и заявка"
		p.Lead = "Кто внедряет и интегрирует ИИ: " + f.City + ". Выберите услугу, сравните компании по отзывам и оставьте заявку."
		p.Description = p.Lead
	default:
		p.Home = true
		p.Title = "ИИ-компании Казахстана: у кого заказать внедрение и интеграцию ИИ"
		p.Description = "Каталог компаний, которые внедряют искусственный интеллект в Казахстане: услуги, отзывы клиентов, заявка в один шаг и лента новостей об ИИ."
		p.H1 = "Кто внедряет ИИ в Казахстане"
		p.Lead = "Компании, которые делают чат-ботов, компьютерное зрение, аналитику, автоматизацию и интеграцию ИИ. Сравните по отзывам и оставьте заявку — без звонков и поиска контактов."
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
		items = append(items, ld{"@type": "ListItem", "position": i + 1, "name": c.Name, "url": s.BaseURL + "/companies/" + c.Slug})
	}
	p.LD = ld{"@context": "https://schema.org", "@graph": []ld{
		{"@type": "WebSite", "@id": s.BaseURL + "/#site", "url": s.BaseURL + "/", "name": siteName, "inLanguage": "ru"},
		{"@type": "CollectionPage", "url": p.URL, "name": p.H1, "description": p.Description, "inLanguage": "ru",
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
	p.Title = c.Name + " — услуги ИИ, отзывы и контакты"
	p.Description = c.Tagline
	if c.City != "" {
		p.Description += ". " + c.City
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
		org["address"] = ld{"@type": "PostalAddress", "addressLocality": c.City}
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
		{"@type": "WebPage", "url": p.URL, "name": p.Title, "inLanguage": "ru", "dateModified": c.UpdatedAt.UTC().Format(time.RFC3339), "mainEntity": ld{"@id": p.URL + "#company"}},
		{"@type": "BreadcrumbList", "itemListElement": []ld{
			{"@type": "ListItem", "position": 1, "name": siteName, "item": s.BaseURL + "/"},
			{"@type": "ListItem", "position": 2, "name": c.Name, "item": p.URL},
		}},
	}}
	return nil
}
