package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	EventView    = "view"
	EventSearch  = "search"
	EventContact = "contact" // clicked a contact on the profile
	EventForm    = "form"    // started filling in a request
	EventRequest = "request" // sent a request
)

// Event is a page view, a catalog search or an action on a company profile.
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
	Channel                           string // for contact: website, email, phone, telegram, instagram
}

func (s *Store) AddEvent(ctx context.Context, e Event) error {
	_, err := s.db.Exec(ctx, `INSERT INTO events (kind, ip, user_agent, user_id, path, referrer,
			utm_source, utm_medium, utm_campaign, entry, query, category, city, results, company_id, channel)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
		e.Kind, e.IP, e.UserAgent, e.UserID, e.Path, e.Referrer,
		e.UTMSource, e.UTMMedium, e.UTMCampaign, e.Entry, e.Query, e.Category, e.City, e.Results, e.CompanyID, e.Channel)
	return err
}

// Stats is a summary of the last days, including today.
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

// StatsFunnel is how many visitors reached each step. All steps count only those who opened a profile.
type StatsFunnel struct {
	Cards    int `json:"cards"`    // opened at least one profile
	Leads    int `json:"leads"`    // clicked a contact or sent a request
	Contacts int `json:"contacts"` // clicked a contact
	Forms    int `json:"forms"`    // started a request
	Requests int `json:"requests"` // sent a request
}

// StatsCard is the same for one company; the numbers are visitors.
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
	Day      string `json:"day"` // YYYY-MM-DD
	Views    int    `json:"views"`
	Visitors int    `json:"visitors"`
}

// StatsSearch is identical queries grouped together (case-insensitive).
type StatsSearch struct {
	Query    string    `json:"query"`
	Category string    `json:"category"`
	City     string    `json:"city"`
	Count    int       `json:"count"`
	Visitors int       `json:"visitors"`
	LastAt   time.Time `json:"lastAt"`
	Emails   []string  `json:"emails"` // signed-in users who searched
}

type StatsSource struct {
	Source   string `json:"source"` // utm_source tag, domain, or empty for a direct visit
	Medium   string `json:"medium"`
	Campaign string `json:"campaign"`
	Visitors int    `json:"visitors"`
}

type StatsPage struct {
	Path     string `json:"path"`
	Views    int    `json:"views"`
	Visitors int    `json:"visitors"`
}

// statsSince is the start of a period of $1 days: midnight Kazakhstan time.
const statsSince = `(date_trunc('day', now() AT TIME ZONE 'Asia/Almaty') - ($1::int - 1) * interval '1 day') AT TIME ZONE 'Asia/Almaty'`

// cardVisitors is what each visitor did on each company's profile. For a view
// the company is found by the page path. Representatives are not counted on their own profile.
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
	// Days without visits are needed too, otherwise the chart would collapse the gaps.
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

// statsRows reads report rows; returns an empty list instead of nil so that JSON has [].
func statsRows[T any](ctx context.Context, s *Store, sql string, days int) ([]T, error) {
	rows, err := s.db.Query(ctx, sql, days)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]T{}, rows, pgx.RowToStructByPos[T])
}
