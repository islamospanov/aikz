// Package i18n holds the site languages. The translation key is the Russian text, which is also shown
// when there is no translation. Frontend texts live separately in web/src/messages.ts.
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
	ZH = "zh" // Simplified Chinese
)

// Langs lists all languages; the first is the default, its URLs have no prefix.
var Langs = []string{RU, KK, EN, TH, ZH}

// column is the position of a language in a row of the messages and cities tables.
var column = map[string]int{KK: 0, EN: 1, TH: 2, ZH: 3}

// pick takes a translation from the table, or the Russian text if there is none.
func pick(table map[string][4]string, lang, ru string) string {
	if i, ok := column[lang]; ok {
		if s := table[ru][i]; s != "" {
			return s
		}
	}
	return ru
}

// Parse returns the language if it is known, otherwise Russian.
func Parse(v string) string {
	if slices.Contains(Langs, v) {
		return v
	}
	return RU
}

// Prefix is the start of page paths in this language: "", "/kk", "/en".
func Prefix(lang string) string {
	if lang == RU {
		return ""
	}
	return "/" + lang
}

// Path is the page path in this language. The home page is "/", "/kk", "/en".
func Path(lang, path string) string {
	if path == "/" && lang != RU {
		return Prefix(lang)
	}
	return Prefix(lang) + path
}

// Split separates the language from the path: /kk/add → kk, /add.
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

// Label is an argument of T that needs translating too, such as a field name.
type Label string

// Has reports whether there is a translation into every language.
func Has(ru string) bool {
	tr, ok := messages[ru]
	return ok && !slices.Contains(tr[:], "")
}

func lookup(lang, ru string) string {
	return pick(messages, lang, ru)
}

// T translates the text and substitutes args into it, like fmt.Sprintf.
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

// City is the city name in the given language. The database stores city names in Russian.
func City(lang, ru string) string {
	return pick(cities, lang, ru)
}

var months = map[string][12]string{
	RU: {"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	KK: {"қаңтар", "ақпан", "наурыз", "сәуір", "мамыр", "маусым", "шілде", "тамыз", "қыркүйек", "қазан", "қараша", "желтоқсан"},
	TH: {"มกราคม", "กุมภาพันธ์", "มีนาคม", "เมษายน", "พฤษภาคม", "มิถุนายน", "กรกฎาคม", "สิงหาคม", "กันยายน", "ตุลาคม", "พฤศจิกายน", "ธันวาคม"},
}

// Date formats a date the same way as the frontend (formatDate in web/src/api.ts).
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
