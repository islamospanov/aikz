# aikz — AI companies of Kazakhstan

A directory of companies that build AI solutions in Kazakhstan: chatbots, computer vision, LLM integrations, automation. Clients compare companies by service, city and reviews and send a request without signing up. Companies claim their profile and receive the requests in a dashboard and by email.

**Live:** https://aikz.1sky.dev · in Russian, Kazakh, English, Thai and Chinese · [README in Russian](README.ru.md)

![Home page](docs/screenshot.webp)

**Stack:** Go 1.27 (standard library HTTP, pgx), PostgreSQL 16, React 19 + TypeScript + Vite, Claude API, Docker, Kubernetes (k3s), Flux, GitHub Actions.

## Features

- **Catalog.** Search by name, description and service, filters by service and city, rating from reviews. Search also matches translated descriptions and service names in every language.
- **Requests.** A client sends a request from the company page without an account. It is stored first and then emailed, so a mail outage never loses a lead.
- **Lead relay.** Many companies are listed from public data and have no email. For them the admin gets a ready message with a one-time invite link and a button that opens Instagram Direct or Telegram. Whoever opens the link with a verified email becomes the company's representative and sees all past requests.
- **Moderation.** New companies and edits to published profiles wait for approval. The moderator sees a field-by-field diff, and a decision is rejected if the representative changed the edit while it was being reviewed (optimistic concurrency).
- **Reviews.** One per user per company, 1–5 stars, a "contacted via the catalog" badge if the author sent a request, replies from the company.
- **Machine translation.** Published profiles are translated into the other four languages by Claude in a background worker; failed attempts back off up to once a day. The translation is a separate field in the API, so the edit form always works with the original text.
- **SEO without SSR framework.** The frontend is an SPA, but the Go server renders public pages with content, `hreflang`, canonical URLs and schema.org markup, and embeds the initial API data for React to hydrate from. Also `sitemap.xml`, `robots.txt` and `llms.txt`, generated from the database.
- **Privacy-friendly analytics.** Visitors, searches with no results, traffic sources and `utm_*`, a funnel from visit to request, and contact clicks per company. Collected by the site itself, without cookies or third-party scripts; bots and admins are excluded.
- **MCP server.** `cmd/aikz-mcp` lets Claude Code read a company's website and create or update its profile through the same API and validation as the web form, with duplicate detection by name, website and Instagram.

## Architecture

```mermaid
flowchart LR
    Browser -->|HTTPS| CF[Cloudflare Tunnel]
    CF --> App[aikz: Go server]
    App -->|SQL| PG[(PostgreSQL)]
    App -->|SMTP| Mail[Resend]
    App -->|translation| Claude[Claude API]
    CC[Claude Code] -->|MCP, stdio| MCP[aikz-mcp] -->|JSON API| App
```

One Go binary serves the JSON API under `/api/`, the built frontend and the server-rendered public pages. Migrations run on startup.

```
cmd/aikz            entry point: config from environment, migrations, HTTP server
cmd/aikz-mcp        MCP server for Claude Code
internal/server     HTTP handlers, access control, page rendering, analytics
internal/store      all SQL queries
internal/db         connection pool and migrations (migrations/NNNN_*.sql)
internal/auth       password hashing and session tokens
internal/translate  background translation worker on the Claude API
internal/i18n       translations, localized URLs, dates
internal/mail       SMTP client
internal/seed       demo data for local runs
web/                React frontend
```

## Design decisions

| Decision | Why |
|---|---|
| Standard library router and plain SQL with pgx, no ORM | The domain is small; explicit queries are easier to review, tune and test against a real database. |
| Server-rendered public pages next to the SPA | Many search engines and AI crawlers don't run JavaScript. A full SSR framework would mean a second runtime; Go templates cover the few public page types. |
| Opaque session tokens in an `HttpOnly`, `SameSite=Lax` cookie, only a SHA-256 hash stored | Sessions can be revoked (all of them are closed after a password reset), and a database leak doesn't leak live sessions. |
| CSRF protection by requiring `Content-Type: application/json` | A cross-site HTML form can't send that content type, so no token plumbing is needed in the frontend. |
| PBKDF2-SHA256, 600 000 iterations, from the standard library | OWASP recommendation without a third-party dependency; constant-time comparison, and the hash is checked even for unknown emails so response time doesn't reveal accounts. |
| Store first, notify later | Requests, moderation decisions and claims are committed before email is sent in the background. |
| Claude API through workload identity federation in production | No long-lived API key in the cluster: the pod exchanges its Kubernetes service account token for short-lived credentials. |
| Analytics in an `events` table instead of a third-party service | No cookie banner, no external scripts, and the data can be joined with companies and requests to build per-company funnels. |

## Security

- Access control is declared per route (`anyone`, `signedIn`, `verified`, `adminOnly`) and ownership is checked in every handler that changes a company or review.
- All SQL is parameterized; search input is escaped for `ILIKE`.
- Password reset and email verification tokens are single-use, short-lived, stored as hashes and passed after `#` so they never reach server or proxy logs.
- Rate limits on registration, login, password reset, requests and reviews, plus a honeypot field against form bots.
- Email headers are sanitized against injection; links to company websites are restricted to `http` and `https`.
- `nosniff`, `X-Frame-Options: DENY` and a strict referrer policy on every response; the container runs as non-root on a distroless image.

## Running locally

Requires Go 1.27, Node.js and Docker.

| Command | What it does |
|---|---|
| `make run` | Postgres in Docker on port 5434, builds the frontend, starts the server at `http://localhost:8080` with demo companies |
| `make web-dev` | Vite dev server with hot reload at `http://localhost:5173` (needs `make run`) |
| `make test` | `go vet` and the test suite against a real Postgres |
| `make build` | frontend into `web/dist` and the `bin/aikz` binary |

Local admin: `admin@example.com` / `adminadmin`.

## Configuration

| Variable | Purpose |
|---|---|
| `AIKZ_DATABASE_URL` | PostgreSQL connection string, required |
| `AIKZ_ADDR` | listen address, default `:8080` |
| `AIKZ_BASE_URL` | public URL for email links, canonical URLs and the sitemap; `https://` also sets the `Secure` cookie flag |
| `AIKZ_WEB_DIR` | built frontend, default `web/dist` |
| `AIKZ_ADMIN_EMAIL`, `AIKZ_ADMIN_PASSWORD` | admin account, created or updated on startup |
| `AIKZ_SMTP_ADDR`, `AIKZ_SMTP_USER`, `AIKZ_SMTP_PASSWORD`, `AIKZ_SMTP_FROM` | outgoing mail; without them emails are only logged |
| `ANTHROPIC_API_KEY` | Claude API key for translation |
| `ANTHROPIC_FEDERATION_RULE_ID`, `ANTHROPIC_ORGANIZATION_ID`, `ANTHROPIC_SERVICE_ACCOUNT_ID`, `ANTHROPIC_WORKSPACE_ID`, `ANTHROPIC_IDENTITY_TOKEN_FILE` | keyless access to the Claude API through workload identity federation |
| `AIKZ_MODEL` | translation model, default `claude-haiku-5-5` |
| `AIKZ_TRUST_PROXY` | `1` to take the client address from `CF-Connecting-IP` / `X-Forwarded-For` behind Cloudflare |
| `AIKZ_DEMO` | `1` to seed demo companies into an empty catalog |

## Deployment

Every push to `main` runs `gofmt`, `go vet` and the tests in GitHub Actions against a Postgres service container, then builds a multi-stage Docker image (Node build, Go build, distroless runtime) and pushes it to GitHub Container Registry. Flux in a self-hosted k3s cluster picks up the newest image tag and rolls it out. Traffic reaches the cluster through Cloudflare Tunnel, so no ports are open on the server.

## License

All rights reserved. The code is published for viewing only, see [LICENSE](LICENSE).
