package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"aikz/internal/auth"
	"aikz/internal/i18n"
)

// Эти ошибки видит только администратор или автор поддельного запроса, их не переводим.
var untranslated = []string{
	"%s", "неизвестный статус", "проверьте адрес ленты", "такой источник уже есть", "сбор новостей выключен",
	"представитель успел изменить правку — обновите страницу и посмотрите новую версию",
	"нужен адрес страницы", "пустой поиск", "неизвестный контакт", "неизвестное событие", "период — от 1 до 365 дней",
}

// constString собирает строку из литералов, в том числе сложенных через +.
func constString(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		return s, err == nil && e.Kind == token.STRING
	case *ast.BinaryExpr:
		a, ok1 := constString(e.X)
		b, ok2 := constString(e.Y)
		return a + b, ok1 && ok2
	}
	return "", false
}

// TestTranslations: у каждого текста из кода и шаблонов есть перевод с теми же подстановками.
func TestTranslations(t *testing.T) {
	texts := map[string]bool{siteName: true, "пароль слишком длинный": true}
	for _, m := range regexp.MustCompile(`\(?\bt "([^"]+)"`).FindAllStringSubmatch(pagesHTML, -1) {
		texts[m[1]] = true
	}
	if err := auth.ValidatePassword("short"); err != nil {
		texts[err.Error()] = true
	}
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn := ""
			switch x := call.Fun.(type) {
			case *ast.Ident:
				fn = x.Name
			case *ast.SelectorExpr:
				fn = x.Sel.Name
			}
			// номер аргумента с русским текстом
			arg, ok := map[string]int{"fail": 1, "T": 1, "t": 0, "text": 0}[fn]
			if ok && arg < len(call.Args) {
				if s, ok := constString(call.Args[arg]); ok {
					texts[s] = true
				}
			}
			return true
		})
	}
	if len(texts) < 80 {
		t.Fatalf("нашлось всего %d текстов: поиск по коду сломан", len(texts))
	}
	verbs := regexp.MustCompile(`%[a-z]`)
	for s := range texts {
		if slices.Contains(untranslated, s) {
			continue
		}
		if !i18n.Has(s) {
			t.Errorf("нет перевода: %q", s)
			continue
		}
		for _, lang := range i18n.Langs {
			if got := i18n.T(lang, s); !slices.Equal(verbs.FindAllString(got, -1), verbs.FindAllString(s, -1)) {
				t.Errorf("%s: другие подстановки в переводе %q: %q", lang, s, got)
			}
		}
	}
	for _, lang := range i18n.Langs {
		if len(faq[lang]) != len(faq[i18n.RU]) {
			t.Errorf("%s: в частых вопросах %d, а на русском %d", lang, len(faq[lang]), len(faq[i18n.RU]))
		}
	}
}

func TestAPILanguage(t *testing.T) {
	s, _ := testServer(t)
	get := func(lang, method, path, body string) string {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Lang", lang)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Body.String()
	}
	if got := get("en", http.MethodGet, "/api/my", ""); !strings.Contains(got, "sign in to your account") {
		t.Errorf("ошибка на английском: %s", got)
	}
	if got := get("kk", http.MethodPost, "/api/auth/register", `{"email":"x@example.com","name":"","password":"password"}`); !strings.Contains(got, "«Аты» өрісінің") {
		t.Errorf("название поля на казахском: %s", got)
	}
	if got := get("xx", http.MethodGet, "/api/my", ""); !strings.Contains(got, "войдите в аккаунт") {
		t.Errorf("неизвестный язык: %s", got)
	}
	if got := get("en", http.MethodGet, "/api/catalog", ""); !strings.Contains(got, "Computer vision") {
		t.Errorf("услуги на английском: %.200s", got)
	}
}
