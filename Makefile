.PHONY: run web web-dev db db-stop test build

DATABASE_URL ?= postgres://aikz:aikz@127.0.0.1:5434/aikz?sslmode=disable
# Admin account for local runs. In production set your own AIKZ_ADMIN_EMAIL and AIKZ_ADMIN_PASSWORD.
ADMIN_EMAIL ?= admin@example.com
ADMIN_PASSWORD ?= adminadmin

# API and the built frontend at http://localhost:8080. AIKZ_DEMO=1 adds demo companies.
run: db web
	AIKZ_DATABASE_URL='$(DATABASE_URL)' AIKZ_ADMIN_EMAIL='$(ADMIN_EMAIL)' AIKZ_ADMIN_PASSWORD='$(ADMIN_PASSWORD)' AIKZ_DEMO=1 go run ./cmd/aikz

# Frontend with hot reload at http://localhost:5173, /api is proxied to :8080.
web-dev:
	cd web && npm run dev

web:
	cd web && npm install --no-audit --no-fund && npm run build

db:
	docker compose up -d --wait db

db-stop:
	docker compose stop db

test: db
	go vet ./...
	AIKZ_TEST_DATABASE_URL='$(DATABASE_URL)' go test ./...

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/aikz ./cmd/aikz
