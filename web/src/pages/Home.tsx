import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useDeferredValue } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { api, type Company, type NewsItem, useCatalog, useTitle } from "../api";
import { count, rich, t } from "../i18n";
import { useTrackSearch } from "../track";
import { CompanyCard, Failure, Loading, NewsRow, NotFound } from "../ui";

/**
 * Каталог: главная, страница услуги (/services/:service) и города (/cities/:citySlug).
 * Фильтры живут в адресе: ссылкой на подборку можно поделиться. Город при выбранной
 * услуге и текст поиска — в параметрах. Заголовки и тексты повторяет internal/server/pages.go.
 */
export function Home() {
  const { service: category = "", citySlug } = useParams();
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const catalog = useCatalog();
  const service = catalog.data?.categories.find((c) => c.slug === category);
  const cityPage = catalog.data?.cities.find((c) => c.slug === citySlug);
  const q = params.get("q") ?? "";
  const city = citySlug ? (cityPage?.name ?? "") : (params.get("city") ?? "");
  const home = !category && !citySlug;

  const url = (category: string, city: string) => {
    const next = new URLSearchParams(params);
    next.delete("city");
    const slug = catalog.data?.cities.find((c) => c.name === city)?.slug;
    if (category && city) next.set("city", city);
    const path = category ? `/services/${category}` : slug ? `/cities/${slug}` : "/";
    return path + (next.size ? `?${next}` : "");
  };
  const setQuery = (value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set("q", value);
    else next.delete("q");
    setParams(next, { replace: true });
  };

  const h1 = service
    ? t("{name}: компании Казахстана", { name: service.name })
    : cityPage
      ? t("ИИ-компании: {city}", { city: cityPage.label })
      : t("Кто внедряет ИИ в Казахстане");
  const lead = service
    ? service.intro
    : cityPage
      ? t("Кто внедряет и интегрирует ИИ: {city}. Выберите услугу, сравните компании по отзывам и оставьте заявку.", {
          city: cityPage.label,
        })
      : t("Компании, которые делают чат-ботов, компьютерное зрение, аналитику, автоматизацию и интеграцию ИИ. Сравните по отзывам и оставьте заявку — без звонков и поиска контактов.");
  useTitle(
    service
      ? t("{title} — отзывы и заявка", { title: h1 })
      : cityPage
        ? t("{title} — услуги, отзывы и заявка", { title: h1 })
        : t("ИИ-компании Казахстана: у кого заказать внедрение и интеграцию ИИ"),
  );

  const search = useDeferredValue(q.trim());
  useTrackSearch(search, category, city);
  const companies = useQuery({
    queryKey: ["companies", search, category, city],
    queryFn: () => api<Company[]>("GET", "/companies?" + new URLSearchParams({ q: search, category, city })),
    placeholderData: keepPreviousData,
    enabled: !citySlug || Boolean(cityPage),
  });
  const news = useQuery({ queryKey: ["news", "home"], queryFn: () => api<NewsItem[]>("GET", "/news?limit=5") });
  const filtered = Boolean(search || category || city);

  if (catalog.isError && !home) return <Failure error={catalog.error} />;
  if (!home && !catalog.data) return <Loading />;
  if ((category && !service) || (citySlug && !cityPage)) return <NotFound />;

  return (
    <>
      <section className="hero">
        <div className="wrap">
          <h1>{h1}</h1>
          <p className="hero-lead">{lead}</p>
          <div className="search">
            <input
              type="search"
              value={q}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("Название или задача: «чат-бот», «прогноз спроса»")}
              aria-label={t("Поиск по компаниям")}
            />
            {(catalog.data?.cities.length ?? 0) > 1 && (
              <select value={city} onChange={(e) => navigate(url(category, e.target.value), { replace: true })} aria-label={t("Город")}>
                <option value="">{t("Все города")}</option>
                {catalog.data!.cities.map((c) => (
                  <option key={c.slug} value={c.name}>
                    {c.label}
                  </option>
                ))}
              </select>
            )}
          </div>
          <div className="chips" role="group" aria-label={t("Услуги")}>
            <Link className={category ? "chip" : "chip is-on"} to={url("", city)}>
              {t("Все услуги")}
            </Link>
            {catalog.data?.categories.map((c) => (
              <Link
                key={c.slug}
                className={category === c.slug ? "chip is-on" : "chip"}
                to={url(category === c.slug ? "" : c.slug, city)}
              >
                {c.name}
              </Link>
            ))}
          </div>
        </div>
      </section>

      <div className="wrap home">
        <section>
          <h2 className="section-title">
            {filtered ? t("Найдено") : t("Компании")}
            {companies.data && <span className="count">{companies.data.length}</span>}
          </h2>
          {companies.isPending ? (
            <Loading />
          ) : companies.isError ? (
            <Failure error={companies.error} />
          ) : companies.data.length === 0 ? (
            <div className="empty">
              {filtered ? (
                <>
                  <p>{t("По такому запросу компаний нет.")}</p>
                  <Link className="btn btn-ghost" to="/">
                    {t("Сбросить фильтры")}
                  </Link>
                </>
              ) : (
                <>
                  <p>{t("В каталоге пока нет компаний.")}</p>
                  <Link className="btn" to="/add">
                    {t("Добавить первую")}
                  </Link>
                </>
              )}
            </div>
          ) : (
            <div className="grid" style={{ opacity: companies.isPlaceholderData ? 0.6 : 1 }}>
              {companies.data.map((c) => (
                <CompanyCard key={c.id} company={c} categories={catalog.data?.categories} />
              ))}
            </div>
          )}
          {companies.data && companies.data.length > 0 && (
            <p className="muted add-hint">
              {rich(
                "{companies} в списке. Не нашли свою? <a>Добавьте её</a> — это бесплатно.",
                { a: (s) => <Link to="/add">{s}</Link> },
                { companies: count(companies.data.length, "companies") },
              )}
            </p>
          )}
          {catalog.data && catalog.data.cities.length > 0 && (
            <>
              <h2 className="section-title">{t("По городам")}</h2>
              <div className="chips">
                {catalog.data.cities.map((c) => (
                  <Link key={c.slug} className="chip" to={`/cities/${c.slug}`}>
                    {c.label}
                  </Link>
                ))}
              </div>
            </>
          )}
          {home && catalog.data && (
            <>
              <h2 className="section-title">{t("Частые вопросы")}</h2>
              <div className="faq">
                {catalog.data.faq.map((f) => (
                  <div key={f.q}>
                    <h3>{f.q}</h3>
                    <p>{f.a}</p>
                  </div>
                ))}
              </div>
            </>
          )}
        </section>

        <aside>
          <h2 className="section-title">{t("Новости ИИ")}</h2>
          {news.isPending ? (
            <Loading />
          ) : news.isError ? (
            <Failure error={news.error} />
          ) : news.data.length === 0 ? (
            <p className="muted">{t("Лента собирается, загляните чуть позже.")}</p>
          ) : (
            <>
              <div className="news-list compact">
                {news.data.map((n) => (
                  <NewsRow key={n.id} item={{ ...n, summary: "" }} />
                ))}
              </div>
              <Link to="/news" className="more">
                {t("Все новости →")}
              </Link>
            </>
          )}
        </aside>
      </div>
    </>
  );
}
