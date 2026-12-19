// Package i18n — языки сайта. Ключ перевода — русский текст: он же показывается,
// если перевода нет. Тексты фронта лежат отдельно, в web/src/messages.ts.
package i18n

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	RU = "ru"
	KK = "kk"
	EN = "en"
)

// Langs — все языки; первый — основной, его адреса без префикса.
var Langs = []string{RU, KK, EN}

// Parse возвращает язык, если он известен, иначе русский.
func Parse(v string) string {
	if slices.Contains(Langs, v) {
		return v
	}
	return RU
}

// Prefix — начало адреса страниц на этом языке: "", "/kk" или "/en".
func Prefix(lang string) string {
	if lang == RU {
		return ""
	}
	return "/" + lang
}

// Path — адрес страницы на этом языке. Главная — "/", "/kk" или "/en".
func Path(lang, path string) string {
	if path == "/" && lang != RU {
		return Prefix(lang)
	}
	return Prefix(lang) + path
}

// Split отделяет язык от адреса: /kk/news → kk, /news.
func Split(path string) (lang, rest string) {
	for _, l := range Langs[1:] {
		if path == "/"+l {
			return l, "/"
		}
		if rest, ok := strings.CutPrefix(path, "/"+l+"/"); ok {
			return l, "/" + rest
		}
	}
	return RU, path
}

// Label — аргумент T, который тоже нужно перевести, например название поля.
type Label string

// Has сообщает, есть ли перевод на все языки.
func Has(ru string) bool {
	tr, ok := messages[ru]
	return ok && tr[0] != "" && tr[1] != ""
}

func lookup(lang, ru string) string {
	tr, ok := messages[ru]
	switch {
	case ok && lang == KK:
		return tr[0]
	case ok && lang == EN:
		return tr[1]
	}
	return ru
}

// T переводит текст и подставляет в него args, как fmt.Sprintf.
func T(lang, ru string, args ...any) string {
	format := lookup(lang, ru)
	if len(args) == 0 {
		return format
	}
	args = slices.Clone(args)
	for i, a := range args {
		if l, ok := a.(Label); ok {
			args[i] = lookup(lang, string(l))
		}
	}
	return fmt.Sprintf(format, args...)
}

// City — название города на нужном языке. В базе города записаны по-русски.
func City(lang, ru string) string {
	tr, ok := cities[ru]
	switch {
	case ok && lang == KK:
		return tr[0]
	case ok && lang == EN:
		return tr[1]
	}
	return ru
}

var months = map[string][12]string{
	RU: {"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	KK: {"қаңтар", "ақпан", "наурыз", "сәуір", "мамыр", "маусым", "шілде", "тамыз", "қыркүйек", "қазан", "қараша", "желтоқсан"},
}

// Date — дата так же, как её пишет фронт (formatDate в web/src/api.ts).
func Date(lang string, t time.Time) string {
	switch lang {
	case KK:
		return fmt.Sprintf("%d ж. %d %s", t.Year(), t.Day(), months[KK][t.Month()-1])
	case EN:
		return t.Format("2 January 2006")
	}
	return fmt.Sprintf("%d %s %d г.", t.Day(), months[RU][t.Month()-1], t.Year())
}
