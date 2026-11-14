package news

import "testing"

func TestParseRSS(t *testing.T) {
	items, err := Parse([]byte(`<?xml version="1.0"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel>
<item><title><![CDATA[Банк внедрил <b>ИИ</b>]]></title><link> https://example.kz/a </link>
<description>коротко</description><content:encoded><![CDATA[<p>Полный&nbsp;текст</p><script>x()</script>]]></content:encoded>
<pubDate>Sat, 14 Nov 2026 10:00:00 +0500</pubDate></item>
<item><title>Без ссылки</title></item>
</channel></rss>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("статей: %d, ждали 1", len(items))
	}
	it := items[0]
	if it.URL != "https://example.kz/a" || it.Title != "Банк внедрил ИИ" || it.Text != "Полный текст" {
		t.Errorf("разобрано неверно: %+v", it)
	}
	if it.Published.IsZero() || it.Published.UTC().Hour() != 5 {
		t.Errorf("дата: %v", it.Published)
	}
}

func TestParseAtom(t *testing.T) {
	items, err := Parse([]byte(`<feed xmlns="http://www.w3.org/2005/Atom">
<entry><title>New model</title><link rel="alternate" href="https://example.com/b"/>
<summary>Summary</summary><updated>2026-11-14T10:00:00Z</updated></entry></feed>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].URL != "https://example.com/b" || items[0].Text != "Summary" || items[0].Published.IsZero() {
		t.Errorf("разобрано неверно: %+v", items)
	}
}

func TestParseNotFeed(t *testing.T) {
	if _, err := Parse([]byte(`<html><body>404</body></html>`)); err == nil {
		t.Error("HTML-страница принята за ленту")
	}
}

func TestAboutAI(t *testing.T) {
	yes := []string{"Казахстан принял закон об ИИ", "Kaspi запустил чат-бота", "OpenAI выпустила модель", "Новый стартап в сфере AI"}
	no := []string{"Тарифы на связь вырастут", "Киев и Минск договорились", "MAIL.kz обновил приложение"}
	for _, s := range yes {
		if !AboutAI(s, "") {
			t.Errorf("не распознано: %q", s)
		}
	}
	for _, s := range no {
		if AboutAI(s, "") {
			t.Errorf("ложное срабатывание: %q", s)
		}
	}
}

func TestExcerpt(t *testing.T) {
	if got := Excerpt("один два три четыре", 12); got != "один два…" {
		t.Errorf("Excerpt = %q", got)
	}
}
