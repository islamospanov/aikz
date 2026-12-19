package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	EventView    = "view"
	EventSearch  = "search"
	EventContact = "contact" // нажали на контакт в карточке
	EventForm    = "form"    // начали заполнять заявку
	EventRequest = "request" // отправили заявку
)

// Event — просмотр страницы, поиск по каталогу или действие в карточке компании.
type Event struct {
	Kind                              string
	IP, UserAgent                     string
	UserID                            *int64
	Path, Referrer                    string
	UTMSource, UTMMedium, UTMCampaign string
	Entry                             bool
	Query, Category, City             string
	Results                           int
	CompanyID                         *int64
	Channel                           string // у contact: website, email, phone, telegram, instagram
}

func (s *Store) AddEvent(ctx context.Context, e Event) error {
	_, err := s.db.Exec(ctx, `INSERT INTO events (kind, ip, user_agent, user_id, path, referrer,
			utm_source, utm_medium, utm_campaign, entry, query, category, city, results, company_id, channel)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
		e.Kind, e.IP, e.UserAgent, e.UserID, e.Path, e.Referrer,
		e.UTMSource, e.UTMMedium, e.UTMCampaign, e.Entry, e.Query, e.Category, e.City, e.Results, e.CompanyID, e.Channel)
	return err
}

// Stats — сводка за последние дни, включая сегодняшний.
type Stats struct {
	Views         int           `json:"views"`
	Visitors      int           `json:"visitors"`
	Searches      int           `json:"searches"`
	EmptySearches int           `json:"emptySearches"`
	Days          []StatsDay    `json:"days"`
	Empty         []StatsSearch `json:"empty"`
	Top           []StatsSearch `json:"top"`
	Sources       []StatsSource `json:"sources"`
	Pages         []StatsPage   `json:"pages"`
	Funnel        StatsFunnel   `json:"funnel"`
	Companies     []StatsCard   `json:"companies"`
}

// StatsFunnel — сколько посетителей дошло до каждого шага. Все шаги — из тех, кто открыл карточку.
type StatsFunnel struct {
	Cards    int `json:"cards"`    // открыли хотя бы одну карточку
	Leads    int `json:"leads"`    // нажали на контакт или отправили заявку
	Contacts int `json:"contacts"` // нажали на контакт
	Forms    int `json:"forms"`    // начали заявку
	Requests int `json:"requests"` // отправили заявку
}

// StatsCard — то же по одной компании; числа — посетители.
type StatsCard struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Cards     int    `json:"cards"`
	Contacts  int    `json:"contacts"`
	Forms     int    `json:"forms"`
	Requests  int    `json:"requests"`
	Website   int    `json:"website"`
	Email     int    `json:"email"`
	Phone     int    `json:"phone"`
	Telegram  int    `json:"telegram"`
	Instagram int    `json:"instagram"`
}

type StatsDay struct {
	Day      string `json:"day"` // ГГГГ-ММ-ДД
	Views    int    `json:"views"`
	Visitors int    `json:"visitors"`
}

// StatsSearch — одинаковые запросы, сложенные вместе (без учёта регистра).
type StatsSearch struct {
	Query    string    `json:"query"`
	Category string    `json:"category"`
	City     string    `json:"city"`
	Count    int       `json:"count"`
	Visitors int       `json:"visitors"`
	LastAt   time.Time `json:"lastAt"`
	Emails   []string  `json:"emails"` // кто из вошедших искал
}

type StatsSource struct {
	Source   string `json:"source"` // метка utm_source, домен или пусто — прямой заход
	Medium   string `json:"medium"`
	Campaign string `json:"campaign"`
	Visitors int    `json:"visitors"`
}

type StatsPage struct {
	Path     string `json:"path"`
	Views    int    `json:"views"`
	Visitors int    `json:"visitors"`
}

// statsSince — начало периода из $1 дней: полночь по времени Казахстана.
const statsSince = `(date_trunc('day', now() AT TIME ZONE 'Asia/Almaty') - ($1::int - 1) * interval '1 day') AT TIME ZONE 'Asia/Almaty'`

// cardVisitors — что каждый посетитель делал в карточке каждой компании. У просмотра
// компания определяется по адресу страницы. Представителя в его карточке не считаем.
const cardVisitors = `WITH v AS (
		SELECT c.id, c.slug, c.name, e.ip, e.user_agent,
			bool_or(e.kind = 'contact') AS contact,
			bool_or(e.kind IN ('form', 'request')) AS form,
			bool_or(e.kind = 'request') AS request,
			array_agg(e.channel) AS channels
		FROM events e JOIN companies c ON c.id = COALESCE(e.company_id,
			(SELECT x.id FROM companies x WHERE e.path LIKE '/companies/%' AND x.slug = substr(e.path, 12)))
		WHERE e.kind <> 'search' AND (c.owner_id IS NULL OR e.user_id IS DISTINCT FROM c.owner_id) AND e.at >= ` + statsSince + `
		GROUP BY c.id, c.slug, c.name, e.ip, e.user_agent
	) `

func (s *Store) Stats(ctx context.Context, days int) (*Stats, error) {
	out := &Stats{}
	err := s.db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind = 'view'),
			count(DISTINCT (ip, user_agent)),
			count(*) FILTER (WHERE kind = 'search'),
			count(*) FILTER (WHERE kind = 'search' AND results = 0)
		FROM events WHERE at >= `+statsSince, days).Scan(&out.Views, &out.Visitors, &out.Searches, &out.EmptySearches)
	if err != nil {
		return nil, err
	}
	// Дни без посещений тоже нужны, иначе график сожмёт пустые места.
	if out.Days, err = statsRows[StatsDay](ctx, s, `SELECT to_char(d, 'YYYY-MM-DD'),
			count(e.id) FILTER (WHERE e.kind = 'view'), count(DISTINCT (e.ip, e.user_agent)) FILTER (WHERE e.id IS NOT NULL)
		FROM generate_series(date_trunc('day', now() AT TIME ZONE 'Asia/Almaty') - ($1::int - 1) * interval '1 day',
			date_trunc('day', now() AT TIME ZONE 'Asia/Almaty'), interval '1 day') d
		LEFT JOIN events e ON e.at >= d AT TIME ZONE 'Asia/Almaty' AND e.at < (d + interval '1 day') AT TIME ZONE 'Asia/Almaty'
		GROUP BY d ORDER BY d`, days); err != nil {
		return nil, err
	}
	const search = `SELECT lower(e.query), e.category, e.city, count(*), count(DISTINCT (e.ip, e.user_agent)), max(e.at),
			COALESCE(array_agg(DISTINCT u.email) FILTER (WHERE u.email IS NOT NULL), '{}')
		FROM events e LEFT JOIN users u ON u.id = e.user_id
		WHERE e.kind = 'search' AND e.at >= ` + statsSince
	const searchOrder = ` GROUP BY 1, 2, 3 ORDER BY 5 DESC, 4 DESC, 6 DESC LIMIT `
	if out.Empty, err = statsRows[StatsSearch](ctx, s, search+` AND e.results = 0`+searchOrder+`100`, days); err != nil {
		return nil, err
	}
	if out.Top, err = statsRows[StatsSearch](ctx, s, search+` AND e.results > 0`+searchOrder+`20`, days); err != nil {
		return nil, err
	}
	if out.Sources, err = statsRows[StatsSource](ctx, s, `SELECT COALESCE(NULLIF(utm_source, ''), referrer),
			utm_medium, utm_campaign, count(DISTINCT (ip, user_agent))
		FROM events WHERE kind = 'view' AND entry AND at >= `+statsSince+`
		GROUP BY 1, 2, 3 ORDER BY 4 DESC, 1 LIMIT 20`, days); err != nil {
		return nil, err
	}
	if err = s.db.QueryRow(ctx, cardVisitors+`SELECT count(*), count(*) FILTER (WHERE contact OR request),
			count(*) FILTER (WHERE contact), count(*) FILTER (WHERE form), count(*) FILTER (WHERE request)
		FROM (SELECT bool_or(contact) AS contact, bool_or(form) AS form, bool_or(request) AS request
			FROM v GROUP BY ip, user_agent) t`, days).Scan(&out.Funnel.Cards, &out.Funnel.Leads,
		&out.Funnel.Contacts, &out.Funnel.Forms, &out.Funnel.Requests); err != nil {
		return nil, err
	}
	if out.Companies, err = statsRows[StatsCard](ctx, s, cardVisitors+`SELECT slug, name, count(*),
			count(*) FILTER (WHERE contact), count(*) FILTER (WHERE form), count(*) FILTER (WHERE request),
			count(*) FILTER (WHERE 'website' = ANY(channels)), count(*) FILTER (WHERE 'email' = ANY(channels)),
			count(*) FILTER (WHERE 'phone' = ANY(channels)), count(*) FILTER (WHERE 'telegram' = ANY(channels)),
			count(*) FILTER (WHERE 'instagram' = ANY(channels))
		FROM v GROUP BY id, slug, name ORDER BY 3 DESC, 4 DESC, 2 LIMIT 100`, days); err != nil {
		return nil, err
	}
	out.Pages, err = statsRows[StatsPage](ctx, s, `SELECT path, count(*), count(DISTINCT (ip, user_agent))
		FROM events WHERE kind = 'view' AND at >= `+statsSince+`
		GROUP BY 1 ORDER BY 3 DESC, 2 DESC, 1 LIMIT 20`, days)
	return out, err
}

// statsRows читает строки отчёта; вместо nil — пустой список, чтобы в JSON был [].
func statsRows[T any](ctx context.Context, s *Store, sql string, days int) ([]T, error) {
	rows, err := s.db.Query(ctx, sql, days)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]T{}, rows, pgx.RowToStructByPos[T])
}
