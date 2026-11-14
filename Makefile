.PHONY: run web web-dev db db-stop test build

DATABASE_URL ?= postgres://aikz:aikz@127.0.0.1:5434/aikz?sslmode=disable
# Админ для локального запуска. На проде задать свои AIKZ_ADMIN_EMAIL и AIKZ_ADMIN_PASSWORD.
ADMIN_EMAIL ?= admin@example.com
ADMIN_PASSWORD ?= adminadmin

# API и собранный фронт на http://localhost:8080. Демо-компании — AIKZ_DEMO=1.
run: db web
	AIKZ_DATABASE_URL='$(DATABASE_URL)' AIKZ_ADMIN_EMAIL='$(ADMIN_EMAIL)' AIKZ_ADMIN_PASSWORD='$(ADMIN_PASSWORD)' AIKZ_DEMO=1 go run ./cmd/aikz

# Фронт с горячей перезагрузкой на http://localhost:5173, /api проксируется на :8080.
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
