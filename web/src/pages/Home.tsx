import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useDeferredValue } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { api, type Company, type NewsItem, plural, useCatalog, useTitle } from "../api";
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
    ? `${service.name}: компании Казахстана`
    : cityPage
      ? `ИИ-компании: ${cityPage.name}`
      : "Кто внедряет ИИ в Казахстане";
  const lead = service
    ? service.intro
    : cityPage
      ? `Кто внедряет и интегрирует ИИ: ${cityPage.name}. Выберите услугу, сравните компании по отзывам и оставьте заявку.`
      : "Компании, которые делают чат-ботов, компьютерное зрение, аналитику, автоматизацию и интеграцию ИИ. Сравните по отзывам и оставьте заявку — без звонков и поиска контактов.";
  useTitle(
    service
      ? `${h1} — отзывы и заявка`
      : cityPage
        ? `${h1} — услуги, отзывы и заявка`
        : "ИИ-компании Казахстана: у кого заказать внедрение и интеграцию ИИ",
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
              placeholder="Название или задача: «чат-бот», «прогноз спроса»"
              aria-label="Поиск по компаниям"
            />
            {(catalog.data?.cities.length ?? 0) > 1 && (
              <select value={city} onChange={(e) => navigate(url(category, e.target.value), { replace: true })} aria-label="Город">
                <option value="">Все города</option>
                {catalog.data!.cities.map((c) => (
                  <option key={c.slug}>{c.name}</option>
                ))}
              </select>
            )}
          </div>
          <div className="chips" role="group" aria-label="Услуги">
            <Link className={category ? "chip" : "chip is-on"} to={url("", city)}>
              Все услуги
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
            {filtered ? "Найдено" : "Компании"}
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
                  <p>По такому запросу компаний нет.</p>
                  <Link className="btn btn-ghost" to="/">
                    Сбросить фильтры
                  </Link>
                </>
              ) : (
                <>
                  <p>В каталоге пока нет компаний.</p>
                  <Link className="btn" to="/add">
                    Добавить первую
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
              {plural(companies.data.length, "компания", "компании", "компаний")} в списке. Не нашли свою?{" "}
              <Link to="/add">Добавьте её</Link> — это бесплатно.
            </p>
          )}
          {catalog.data && catalog.data.cities.length > 0 && (
            <>
              <h2 className="section-title">По городам</h2>
              <div className="chips">
                {catalog.data.cities.map((c) => (
                  <Link key={c.slug} className="chip" to={`/cities/${c.slug}`}>
                    {c.name}
                  </Link>
                ))}
              </div>
            </>
          )}
          {home && catalog.data && (
            <>
              <h2 className="section-title">Частые вопросы</h2>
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
          <h2 className="section-title">Новости ИИ</h2>
          {news.isPending ? (
            <Loading />
          ) : news.isError ? (
            <Failure error={news.error} />
          ) : news.data.length === 0 ? (
            <p className="muted">Лента собирается, загляните чуть позже.</p>
          ) : (
            <>
              <div className="news-list compact">
                {news.data.map((n) => (
                  <NewsRow key={n.id} item={{ ...n, summary: "" }} />
                ))}
              </div>
              <Link to="/news" className="more">
                Все новости →
              </Link>
            </>
          )}
        </aside>
      </div>
    </>
  );
}
