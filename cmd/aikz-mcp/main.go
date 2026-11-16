// Command aikz-mcp — MCP-сервер для Claude Code: ищет, заводит и правит карточки
// компаний через API сайта от имени администратора. Работает по stdio.
//
// Окружение: AIKZ_URL (по умолчанию http://localhost:8080), AIKZ_ADMIN_EMAIL
// и AIKZ_ADMIN_PASSWORD. Подключение к Claude Code — в .mcp.json в корне репозитория.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"aikz/internal/store"
)

const instructions = `Каталог ИИ-компаний Казахстана. Инструменты заводят и правят карточки от имени администратора.

Правила для карточек:
- Только факты из открытых источников, в первую очередь с сайта самой компании. Ничего не выдумывай: нет сведений — оставь поле пустым.
- Тексты пиши своими словами на русском, не копируй чужие описания и отзывы.
- Контакты — только рабочие контакты компании (общая почта, телефон с сайта, её Instagram). Личные телефоны, почты и аккаунты сотрудников не указывай.
- Если карточку заводят по профилю в Instagram, укажи его в поле instagram; описание составь по шапке профиля и постам, а сайт, телефон и Telegram бери оттуда, если они там есть.
- Перед созданием проверь find_companies, нет ли компании в каталоге: ищи по названию, сайту и нику в Instagram.
- Карточка публикуется сразу, без модерации, с меткой «Не подтверждена компанией», пока у неё нет представителя. Поэтому заводи карточку, только когда уверен в сведениях.
- Категории — только slug из списка categories.`

func main() {
	c, err := newClient(env("AIKZ_URL", "http://localhost:8080"), os.Getenv("AIKZ_ADMIN_EMAIL"), os.Getenv("AIKZ_ADMIN_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "aikz", Version: "1.0.0"}, &mcp.ServerOptions{Instructions: instructions})
	c.register(server)
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// ---------- клиент API сайта ----------

type client struct {
	base            string
	email, password string
	http            *http.Client

	mu       sync.Mutex
	loggedIn bool

	// creating — по одному create_company за раз: Claude Code вызывает инструменты
	// параллельно, и два вызова для одной компании иначе оба пройдут проверку на дубли.
	creating sync.Mutex
}

func newClient(base, email, password string) (*client, error) {
	if email == "" || password == "" {
		return nil, errors.New("задайте AIKZ_ADMIN_EMAIL и AIKZ_ADMIN_PASSWORD")
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("AIKZ_URL: нужен адрес вида https://example.kz, а не %q", base)
	}
	jar, _ := cookiejar.New(nil)
	return &client{
		base:     strings.TrimRight(base, "/"),
		email:    email,
		password: password,
		http:     &http.Client{Jar: jar, Timeout: 30 * time.Second},
	}, nil
}

// apiError — ответ сайта с кодом ошибки; текст показываем модели как есть.
type apiError struct {
	code int
	msg  string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("сайт ответил %d: %s", e.code, e.msg)
}

// call выполняет запрос от имени администратора. Входит при первом запросе
// и ещё раз, если сессия истекла.
func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	if err := c.ensureLogin(ctx, false); err != nil {
		return err
	}
	err := c.send(ctx, method, path, in, out)
	var ae *apiError
	if errors.As(err, &ae) && ae.code == http.StatusUnauthorized {
		if err := c.ensureLogin(ctx, true); err != nil {
			return err
		}
		err = c.send(ctx, method, path, in, out)
	}
	return err
}

func (c *client) ensureLogin(ctx context.Context, force bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loggedIn && !force {
		return nil
	}
	var u store.User
	if err := c.send(ctx, http.MethodPost, "/api/auth/login", map[string]string{"email": c.email, "password": c.password}, &u); err != nil {
		return fmt.Errorf("вход администратора: %w", err)
	}
	if u.Role != "admin" {
		return fmt.Errorf("%s — не администратор", c.email)
	}
	c.loggedIn = true
	return nil
}

func (c *client) send(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		var e struct{ Error string }
		if json.Unmarshal(data, &e) != nil || e.Error == "" {
			e.Error = strings.TrimSpace(string(data))
		}
		return &apiError{code: res.StatusCode, msg: e.Error}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// allCompanies — все карточки любого статуса, из админки.
func (c *client) allCompanies(ctx context.Context) ([]store.Company, error) {
	var o struct{ Companies []store.Company }
	err := c.call(ctx, http.MethodGet, "/api/admin/overview", nil, &o)
	return o.Companies, err
}

func (c *client) company(ctx context.Context, slug string) (*store.Company, error) {
	var d struct{ Company store.Company }
	if err := c.call(ctx, http.MethodGet, "/api/companies/"+url.PathEscape(slug), nil, &d); err != nil {
		return nil, err
	}
	return &d.Company, nil
}

// ---------- инструменты ----------

// brief — карточка в выдаче поиска: без длинного описания.
type brief struct {
	ID         int64    `json:"id"`
	Slug       string   `json:"slug"`
	Name       string   `json:"name"`
	City       string   `json:"city"`
	Website    string   `json:"website"`
	Instagram  string   `json:"instagram"`
	Status     string   `json:"status"`
	Claimed    bool     `json:"claimed"`
	Categories []string `json:"categories"`
	URL        string   `json:"url"`
}

func (c *client) brief(co store.Company) brief {
	return brief{co.ID, co.Slug, co.Name, co.City, co.Website, co.Instagram, co.Status, co.Claimed, co.Categories, c.pageURL(co.Slug)}
}

func (c *client) pageURL(slug string) string { return c.base + "/companies/" + slug }

// host — адрес сайта без схемы, www и хвоста: для поиска дублей.
func host(site string) string {
	s := strings.ToLower(strings.TrimSpace(site))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	s = strings.TrimPrefix(s, "www.")
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return s
}

// instagramName — ник из ссылки на профиль или из «@ник»; не похоже на ник — пусто.
func instagramName(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if i := strings.Index(v, "instagram.com/"); i >= 0 {
		v = v[i+len("instagram.com/"):]
		if j := strings.IndexAny(v, "/?#"); j >= 0 {
			v = v[:j]
		}
	}
	v = strings.TrimPrefix(v, "@")
	if v == "" || strings.ContainsAny(v, " /:") {
		return ""
	}
	return v
}

func matches(co store.Company, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	h := host(query)
	ig := instagramName(query)
	return strings.Contains(strings.ToLower(co.Name), q) || strings.Contains(co.Slug, q) ||
		(ig != "" && co.Instagram == ig) ||
		(!strings.Contains(q, "instagram.com") && h != "" && host(co.Website) != "" && strings.Contains(host(co.Website), h))
}

// fields — поля карточки во входе инструментов. В update_company пустое поле
// означает «не менять», поэтому все поля там необязательные.
type fields struct {
	Name        string   `json:"name,omitempty" jsonschema:"название компании, 2–100 символов"`
	Tagline     string   `json:"tagline,omitempty" jsonschema:"коротко, чем компания занимается: 10–160 символов"`
	Description string   `json:"description,omitempty" jsonschema:"описание своими словами по фактам с сайта: 30–5000 символов, абзацы через пустую строку"`
	City        string   `json:"city,omitempty" jsonschema:"город в Казахстане, например Алматы или Астана"`
	Website     string   `json:"website,omitempty" jsonschema:"сайт компании"`
	Email       string   `json:"email,omitempty" jsonschema:"общая рабочая почта компании; сюда уходят заявки клиентов"`
	Phone       string   `json:"phone,omitempty" jsonschema:"телефон компании с её сайта"`
	Telegram    string   `json:"telegram,omitempty" jsonschema:"Telegram компании без @"`
	Instagram   string   `json:"instagram,omitempty" jsonschema:"Instagram компании: ник без @ или ссылка на профиль"`
	FoundedYear *int     `json:"foundedYear,omitempty" jsonschema:"год основания"`
	Categories  []string `json:"categories,omitempty" jsonschema:"slug услуг из инструмента categories, хотя бы одна"`
}

func (f fields) merge(co *store.Company) {
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&co.Name, f.Name)
	set(&co.Tagline, f.Tagline)
	set(&co.Description, f.Description)
	set(&co.City, f.City)
	set(&co.Website, f.Website)
	set(&co.Email, f.Email)
	set(&co.Phone, f.Phone)
	set(&co.Telegram, f.Telegram)
	set(&co.Instagram, f.Instagram)
	if f.FoundedYear != nil {
		co.FoundedYear = f.FoundedYear
	}
	if len(f.Categories) > 0 {
		co.Categories = f.Categories
	}
}

type findInput struct {
	Query string `json:"query,omitempty" jsonschema:"часть названия, slug, адрес сайта, ник или ссылка на Instagram; пусто — все карточки"`
}

type slugInput struct {
	Slug string `json:"slug" jsonschema:"slug карточки, из find_companies"`
}

type createInput struct {
	fields
	AllowDuplicate bool `json:"allowDuplicate,omitempty" jsonschema:"создать, даже если нашлась карточка с тем же названием, сайтом или Instagram"`
}

type updateInput struct {
	Slug string `json:"slug" jsonschema:"slug карточки"`
	fields
	Clear []string `json:"clear,omitempty" jsonschema:"поля, которые нужно очистить: website, email, phone, telegram, instagram, foundedYear"`
}

func result(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

func (c *client) register(s *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "categories",
		Description: "Список услуг (категорий) каталога со slug и города опубликованных компаний.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		var cat any
		if err := c.call(ctx, http.MethodGet, "/api/catalog", nil, &cat); err != nil {
			return nil, nil, err
		}
		return result(cat)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "find_companies",
		Description: "Ищет карточки любого статуса (published, pending, rejected) по названию, slug, сайту или Instagram. " +
			"claimed=false — у карточки нет представителя, на сайте она помечена «Не подтверждена компанией».",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in findInput) (*mcp.CallToolResult, any, error) {
		all, err := c.allCompanies(ctx)
		if err != nil {
			return nil, nil, err
		}
		out := []brief{}
		for _, co := range all {
			if matches(co, in.Query) {
				out = append(out, c.brief(co))
			}
		}
		return result(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_company",
		Description: "Карточка компании целиком, со всеми полями.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in slugInput) (*mcp.CallToolResult, any, error) {
		co, err := c.company(ctx, in.Slug)
		if err != nil {
			return nil, nil, err
		}
		return result(co)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "create_company",
		Description: "Заводит карточку компании без представителя. Обязательны name, tagline, description, city, " +
			"categories и хотя бы один контакт (website, email, phone, telegram или instagram). Карточка сразу появляется в каталоге " +
			"с меткой «Не подтверждена компанией». Если нашлась карточка с тем же названием, сайтом или Instagram, вернёт ошибку со списком.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createInput) (*mcp.CallToolResult, any, error) {
		c.creating.Lock()
		defer c.creating.Unlock()
		if !in.AllowDuplicate {
			all, err := c.allCompanies(ctx)
			if err != nil {
				return nil, nil, err
			}
			var dups []string
			for _, co := range all {
				sameName := strings.EqualFold(strings.TrimSpace(co.Name), strings.TrimSpace(in.Name))
				sameSite := host(in.Website) != "" && host(co.Website) == host(in.Website)
				sameInstagram := instagramName(in.Instagram) != "" && co.Instagram == instagramName(in.Instagram)
				if sameName || sameSite || sameInstagram {
					dups = append(dups, fmt.Sprintf("%s (slug %s, сайт %q, instagram %q, %s)", co.Name, co.Slug, co.Website, co.Instagram, co.Status))
				}
			}
			if len(dups) > 0 {
				return nil, nil, fmt.Errorf("похоже, компания уже есть в каталоге: %s. Если это другая компания, повторите с allowDuplicate=true",
					strings.Join(dups, "; "))
			}
		}
		var co store.Company
		if err := c.call(ctx, http.MethodPost, "/api/companies", toBody(in.fields), &co); err != nil {
			return nil, nil, err
		}
		return result(c.brief(co))
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "update_company",
		Description: "Правит карточку: меняет только переданные поля, остальные остаются как были. " +
			"Чтобы очистить необязательное поле, перечисли его в clear. Правка администратора применяется сразу.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateInput) (*mcp.CallToolResult, any, error) {
		co, err := c.company(ctx, in.Slug)
		if err != nil {
			return nil, nil, err
		}
		in.fields.merge(co)
		for _, f := range in.Clear {
			switch f {
			case "website":
				co.Website = ""
			case "email":
				co.Email = ""
			case "phone":
				co.Phone = ""
			case "telegram":
				co.Telegram = ""
			case "instagram":
				co.Instagram = ""
			case "foundedYear":
				co.FoundedYear = nil
			default:
				return nil, nil, fmt.Errorf("clear: поле %q очистить нельзя", f)
			}
		}
		var out store.Company
		if err := c.call(ctx, http.MethodPut, fmt.Sprintf("/api/companies/%d", co.ID), toBody(fieldsOf(co)), &out); err != nil {
			return nil, nil, err
		}
		return result(c.brief(out))
	})
}

// companyBody — тело POST/PUT /api/companies: все поля, без omitempty,
// потому что сервер переписывает карточку целиком.
type companyBody struct {
	Name        string   `json:"name"`
	Tagline     string   `json:"tagline"`
	Description string   `json:"description"`
	City        string   `json:"city"`
	Website     string   `json:"website"`
	Email       string   `json:"email"`
	Phone       string   `json:"phone"`
	Telegram    string   `json:"telegram"`
	Instagram   string   `json:"instagram"`
	FoundedYear *int     `json:"foundedYear"`
	Categories  []string `json:"categories"`
}

func toBody(f fields) companyBody {
	cats := f.Categories
	if cats == nil {
		cats = []string{}
	}
	return companyBody{f.Name, f.Tagline, f.Description, f.City, f.Website, f.Email, f.Phone, f.Telegram, f.Instagram, f.FoundedYear, cats}
}

func fieldsOf(co *store.Company) fields {
	return fields{co.Name, co.Tagline, co.Description, co.City, co.Website, co.Email, co.Phone, co.Telegram, co.Instagram, co.FoundedYear, co.Categories}
}
