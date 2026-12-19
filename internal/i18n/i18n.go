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
	TH = "th"
	ZH = "zh" // упрощённый китайский
)

// Langs — все языки; первый — основной, его адреса без префикса.
var Langs = []string{RU, KK, EN, TH, ZH}

// column — место языка в строке таблиц messages и cities.
var column = map[string]int{KK: 0, EN: 1, TH: 2, ZH: 3}

// pick берёт перевод из таблицы, а если его нет — русский текст.
func pick(table map[string][4]string, lang, ru string) string {
	if i, ok := column[lang]; ok {
		if s := table[ru][i]; s != "" {
			return s
		}
	}
	return ru
}

// Parse возвращает язык, если он известен, иначе русский.
func Parse(v string) string {
	if slices.Contains(Langs, v) {
		return v
	}
	return RU
}

// Prefix — начало адреса страниц на этом языке: "", "/kk", "/en".
func Prefix(lang string) string {
	if lang == RU {
		return ""
	}
	return "/" + lang
}

// Path — адрес страницы на этом языке. Главная — "/", "/kk", "/en".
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
	return ok && !slices.Contains(tr[:], "")
}

func lookup(lang, ru string) string {
	return pick(messages, lang, ru)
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
	return pick(cities, lang, ru)
}

var months = map[string][12]string{
	RU: {"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	KK: {"қаңтар", "ақпан", "наурыз", "сәуір", "мамыр", "маусым", "шілде", "тамыз", "қыркүйек", "қазан", "қараша", "желтоқсан"},
	TH: {"มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน", "พฤษภาคม", "มิถุนายน", "กรกฎาคม", "สิงหาคม", "กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม"},
}

// Date — дата так же, как её пишет фронт (formatDate в web/src/api.ts).
func Date(lang string, t time.Time) string {
	switch lang {
	case KK:
		return fmt.Sprintf("%d ж. %d %s", t.Year(), t.Day(), months[KK][t.Month()-1])
	case EN:
		return t.Format("2 January 2006")
	case TH:
		return fmt.Sprintf("%d %s %d", t.Day(), months[TH][t.Month()-1], t.Year())
	case ZH:
		return t.Format("2006年1月2日")
	}
	return fmt.Sprintf("%d %s %d г.", t.Day(), months[RU][t.Month()-1], t.Year())
}
