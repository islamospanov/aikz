package server

import (
	"html"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"aikz/internal/store"
)

var (
	reTitle = regexp.MustCompile(`<title>[^<]*</title>`)
	reDesc  = regexp.MustCompile(`<meta name="description" content="[^"]*"\s*/?>`)
)

// web отдаёт файлы фронта. Любой другой адрес — index.html: маршруты разбирает
// браузер. Для страницы компании в index.html подставляются заголовок и
// описание, чтобы ссылка нормально выглядела в поиске и мессенджерах.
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
	page := string(data)
	if slug, ok := strings.CutPrefix(clean, "/companies/"); ok && !strings.Contains(slug, "/") {
		c, err := s.Store.Company(r.Context(), store.CompanyFilter{Slug: slug, Status: store.StatusPublished})
		if err == nil {
			title := html.EscapeString(c.Name + " — ИИ-компании Казахстана")
			desc := html.EscapeString(c.Tagline)
			page = reTitle.ReplaceAllLiteralString(page, "<title>"+title+"</title>")
			page = reDesc.ReplaceAllLiteralString(page, `<meta name="description" content="`+desc+`">`+
				`<meta property="og:title" content="`+title+`"><meta property="og:description" content="`+desc+`">`)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(page))
}
