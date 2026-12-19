package server

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"aikz/internal/i18n"
	"aikz/internal/store"
)

var (
	reTitle = regexp.MustCompile(`<title>[^<]*</title>`)
	reDesc  = regexp.MustCompile(`<meta name="description" content="[^"]*"\s*/?>`)
)

// web отдаёт файлы фронта. Любой другой адрес — index.html: маршруты разбирает
// браузер. В публичные страницы (каталог, услуги, города, компании) сервер
// сразу вставляет <head> и содержимое: многие роботы не выполняют JavaScript.
func (s *Server) web(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + r.URL.Path)
	if clean != "/" {
		file := filepath.Join(s.WebDir, filepath.FromSlash(clean))
		if st, err := os.Stat(file); err == nil && !st.IsDir() {
			if strings.HasPrefix(clean, "/assets/") { // в именах файлов сборки есть хеш
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFile(w, r, file)
			return
		}
		if path.Ext(clean) != "" {
			http.NotFound(w, r)
			return
		}
	}
	// Файл маленький, читаем на каждый запрос: пересборка фронта видна без перезапуска сервера.
	data, err := os.ReadFile(filepath.Join(s.WebDir, "index.html"))
	if err != nil {
		http.Error(w, "фронт не собран: выполните make web", http.StatusServiceUnavailable)
		return
	}
	code := http.StatusOK
	lang, clean := i18n.Split(clean)
	p := &page{Lang: lang, Site: i18n.T(lang, siteName), Title: i18n.T(lang, siteName), NoIndex: true}
	if !privatePage(clean) {
		if clean == "/news" { // ленту новостей убрали в декабре 2026
			http.Redirect(w, r, i18n.Path(lang, "/"), http.StatusMovedPermanently)
			return
		}
		if to := oldFilterURL(r, clean); to != "" {
			http.Redirect(w, r, i18n.Prefix(lang)+to, http.StatusMovedPermanently)
			return
		}
		switch found, err := s.publicPage(r, lang, clean); {
		case err == nil:
			p = found
		case errors.Is(err, store.ErrNotFound):
			// Тело то же: автор неопубликованной карточки увидит её, когда браузер сходит в API.
			code = http.StatusNotFound
		default:
			slog.Error("страница", "path", clean, "err", err)
			code = http.StatusInternalServerError
		}
	}
	// Вошедшему данные могут отличаться (свой отзыв, право правки): пусть браузер запросит их сам.
	if _, err := r.Cookie(cookieName); err == nil {
		p.Boot = nil
	}
	var head, body bytes.Buffer
	err = pages[lang].ExecuteTemplate(&head, "head", p)
	if err == nil && p.Catalog != nil {
		err = pages[lang].ExecuteTemplate(&body, "body", p)
	}
	if err != nil {
		slog.Error("шаблон страницы", "path", clean, "err", err)
		http.Error(w, "что-то сломалось, попробуйте позже", http.StatusInternalServerError)
		return
	}
	out := reDesc.ReplaceAllLiteralString(string(data), "")
	out = reTitle.ReplaceAllLiteralString(out, head.String())
	out = strings.Replace(out, `<html lang="ru">`, `<html lang="`+lang+`">`, 1)
	out = strings.Replace(out, `<div id="root"></div>`, `<div id="root">`+body.String()+`</div>`, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(code)
	w.Write([]byte(out))
}

// privatePage — страницы без содержимого для поиска: вход, кабинет, формы, админка.
func privatePage(path string) bool {
	switch path {
	case "/add", "/login", "/forgot", "/reset", "/verify", "/cabinet", "/admin", "/admin/stats":
		return true
	}
	return strings.HasPrefix(path, "/companies/") && strings.HasSuffix(path, "/edit")
}

// oldFilterURL — новый адрес для прежних ссылок вида /?category=chatbots.
func oldFilterURL(r *http.Request, path string) string {
	q := r.URL.Query()
	category := q.Get("category")
	if path != "/" || category == "" {
		return ""
	}
	q.Del("category")
	to := "/services/" + url.PathEscape(category)
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	return to
}
