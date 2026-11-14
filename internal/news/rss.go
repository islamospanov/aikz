package news

import (
	"encoding/xml"
	"errors"
	"html"
	"regexp"
	"strings"
	"time"
)

// Item — статья из ленты источника.
type Item struct {
	URL       string
	Title     string
	Text      string // без разметки
	Published time.Time
}

type feed struct {
	// RSS 2.0
	Items []struct {
		Title   string `xml:"title"`
		Link    string `xml:"link"`
		Desc    string `xml:"description"`
		Content string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
		PubDate string `xml:"pubDate"`
		Date    string `xml:"http://purl.org/dc/elements/1.1/ date"`
	} `xml:"channel>item"`
	// Atom
	Entries []struct {
		Title string `xml:"title"`
		Links []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Summary   string `xml:"summary"`
		Content   string `xml:"content"`
		Published string `xml:"published"`
		Updated   string `xml:"updated"`
	} `xml:"entry"`
}

// Parse разбирает RSS 2.0 или Atom. Статьи без ссылки или заголовка пропускает.
func Parse(data []byte) ([]Item, error) {
	var f feed
	if err := xml.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	var out []Item
	add := func(link, title, text, date string) {
		link, title = strings.TrimSpace(link), Plain(title)
		if title == "" || !(strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://")) {
			return
		}
		out = append(out, Item{URL: link, Title: title, Text: Plain(text), Published: parseDate(date)})
	}
	for _, it := range f.Items {
		text := it.Content
		if text == "" {
			text = it.Desc
		}
		date := it.PubDate
		if date == "" {
			date = it.Date
		}
		add(it.Link, it.Title, text, date)
	}
	for _, e := range f.Entries {
		link := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		text := e.Content
		if text == "" {
			text = e.Summary
		}
		date := e.Published
		if date == "" {
			date = e.Updated
		}
		add(link, e.Title, text, date)
	}
	if len(out) == 0 && len(f.Items)+len(f.Entries) == 0 {
		return nil, errors.New("в ленте нет статей: это не RSS и не Atom?")
	}
	return out, nil
}

var dateLayouts = []string{
	time.RFC1123Z, time.RFC1123, time.RFC3339, time.RFC822Z, time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", "2006-01-02 15:04:05",
}

// parseDate возвращает нулевое время, если дату не разобрать.
func parseDate(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

var (
	reDrop  = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpace = regexp.MustCompile(`\s+`)
)

// Plain убирает из текста HTML-разметку и лишние пробелы.
func Plain(s string) string {
	s = reDrop.ReplaceAllString(s, " ")
	s = reTag.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(html.UnescapeString(s), "\u00a0", " ")
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

// Excerpt обрезает текст до n символов по границе слова.
func Excerpt(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:—-") + "…"
}

var (
	// «ИИ» и «AI» — только отдельным словом и в верхнем регистре.
	reAbbr = regexp.MustCompile(`(^|[^\p{L}\d])(ИИ|AI|LLM|GPT|ML)([^\p{L}\d]|$)`)
	reWord = regexp.MustCompile(`(?i)искусственн\S* интеллект|нейросет|нейронн\S* сет|машинн\S* обучен|генеративн|` +
		`чат-?бот|языков\S* модел|artificial intelligence|machine learning|neural net|chatgpt|openai|anthropic|` +
		`claude|gemini|deepseek|copilot|жасанды интеллект`)
)

// AboutAI — грубый отбор по ключевым словам, когда модель недоступна.
func AboutAI(title, text string) bool {
	s := title + " " + Excerpt(text, 1500)
	return reAbbr.MatchString(s) || reWord.MatchString(s)
}
