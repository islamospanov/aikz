// aikz — каталог ИИ-компаний Казахстана: карточки, заявки и отзывы.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"aikz/internal/auth"
	"aikz/internal/db"
	"aikz/internal/mail"
	"aikz/internal/news"
	"aikz/internal/seed"
	"aikz/internal/server"
	"aikz/internal/store"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(); err != nil {
		slog.Error("остановлен", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbURL := os.Getenv("AIKZ_DATABASE_URL")
	if dbURL == "" {
		return errors.New("задайте AIKZ_DATABASE_URL")
	}
	pool, err := db.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	st := store.New(pool)
	if err := st.PurgeSessions(ctx); err != nil {
		return err
	}

	if email, password := strings.ToLower(os.Getenv("AIKZ_ADMIN_EMAIL")), os.Getenv("AIKZ_ADMIN_PASSWORD"); email != "" {
		if err := auth.ValidatePassword(password); err != nil {
			return errors.New("AIKZ_ADMIN_PASSWORD: " + err.Error())
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		if err := st.EnsureAdmin(ctx, email, hash); err != nil {
			return err
		}
	} else {
		slog.Warn("AIKZ_ADMIN_EMAIL не задан: администратора нет, модерировать некому")
	}
	if os.Getenv("AIKZ_DEMO") == "1" {
		if err := seed.Demo(ctx, st); err != nil {
			return err
		}
	}

	// Лента новостей: на сайте её сейчас нет, сбор по умолчанию выключен.
	// Вход в Claude API — по ключу или через federation (токен пода, без ключа); переменные ANTHROPIC_* читает сам SDK. Без доступа — отбор по ключевым словам и начало текста вместо резюме.
	var sum news.Summarizer
	if os.Getenv("ANTHROPIC_API_KEY") != "" || os.Getenv("ANTHROPIC_FEDERATION_RULE_ID") != "" {
		sum = news.NewClaude(os.Getenv("AIKZ_MODEL"))
	} else {
		slog.Warn("нет доступа к Claude API (ANTHROPIC_API_KEY или ANTHROPIC_FEDERATION_RULE_ID): новости без ИИ-резюме")
	}
	fetcher := news.NewFetcher(st, sum)
	if interval := env("AIKZ_NEWS_INTERVAL", "off"); interval != "off" {
		d, err := time.ParseDuration(interval)
		if err != nil || d < time.Minute {
			return errors.New("AIKZ_NEWS_INTERVAL: нужен интервал от 1m или off")
		}
		go fetcher.Run(ctx, d)
	}

	addr := env("AIKZ_ADDR", ":8080")
	srv := &http.Server{
		Addr: addr,
		Handler: server.New(server.Config{
			Store: st,
			Mailer: &mail.Mailer{
				Addr: os.Getenv("AIKZ_SMTP_ADDR"), User: os.Getenv("AIKZ_SMTP_USER"),
				Password: os.Getenv("AIKZ_SMTP_PASSWORD"), From: os.Getenv("AIKZ_SMTP_FROM"),
			},
			News:       fetcher,
			BaseURL:    strings.TrimRight(env("AIKZ_BASE_URL", "http://localhost"+addr), "/"),
			WebDir:     env("AIKZ_WEB_DIR", "web/dist"),
			TrustProxy: os.Getenv("AIKZ_TRUST_PROXY") == "1",
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	slog.Info("слушаю", "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
