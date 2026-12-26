// Package seed creates demo companies for local development.
//
// The companies are fictional and marked as demo: real profiles are added
// by the administrator through the site, so the catalog has no unverified information.
package seed

import (
	"context"

	"aikz/internal/store"
)

const note = "\n\nЭто демо-карточка для разработки: компания вымышленная."

var demo = []store.Company{
	{Name: "Демо: Сөйле AI", Tagline: "Голосовые и текстовые ассистенты на казахском и русском для колл-центров",
		Description: "Делаем ассистентов, которые отвечают клиентам по телефону и в мессенджерах на казахском и русском, а сложные вопросы передают оператору вместе с кратким пересказом разговора.",
		City:        "Алматы", Website: "https://example.com", Email: "hello@example.com", Categories: []string{"chatbots", "speech"}},
	{Name: "Демо: Жазба", Tagline: "Разбор договоров, счетов и обращений: извлекаем данные из документов",
		Description: "Автоматизируем работу с документами: распознаём сканы, извлекаем реквизиты и суммы, сверяем с учётной системой и раскладываем обращения граждан по темам.",
		City:        "Астана", Website: "https://example.com", Phone: "+7 700 000 00 01", Categories: []string{"nlp", "automation"}},
	{Name: "Демо: Қырағы Vision", Tagline: "Компьютерное зрение для производства, складов и торговых залов",
		Description: "Ставим видеоаналитику на конвейер и склад: контроль брака, подсчёт продукции, соблюдение техники безопасности. Работаем с уже установленными камерами.",
		City:        "Караганда", Website: "https://example.com", Telegram: "example", Categories: []string{"vision", "analytics"}},
	{Name: "Демо: Steppe LLM", Tagline: "Внедряем языковые модели в продукты: поиск по базе знаний, агенты, оценка качества",
		Description: "Помогаем продуктовым командам встроить LLM: поиск по внутренним документам, агенты для поддержки и продаж, наборы тестов для проверки качества ответов до запуска.",
		City:        "Алматы", Website: "https://example.com", Email: "team@example.com", Categories: []string{"genai", "consulting"}},
	{Name: "Демо: Болжам", Tagline: "Прогноз спроса и остатков для розницы и дистрибуции",
		Description: "Строим модели прогноза продаж по магазинам и товарам, подсказываем объём закупки и находим аномалии в данных. Подключаемся к 1С и к выгрузкам из касс.",
		City:        "Шымкент", Website: "https://example.com", Phone: "+7 700 000 00 02", Categories: []string{"analytics", "automation"}},
}

// Demo adds demo companies if the catalog is empty.
func Demo(ctx context.Context, st *store.Store) error {
	existing, err := st.Companies(ctx, store.CompanyFilter{})
	if err != nil || len(existing) > 0 {
		return err
	}
	for _, c := range demo {
		c.Description += note
		c.Status = store.StatusPublished
		if err := st.SaveCompany(ctx, &c); err != nil {
			return err
		}
	}
	return nil
}
