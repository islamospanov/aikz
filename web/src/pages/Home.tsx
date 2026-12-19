import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useDeferredValue } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api, type Company, type NewsItem, plural, useCatalog } from "../api";
import { useTrackSearch } from "../track";
import { CompanyCard, Failure, Loading, NewsRow } from "../ui";

export function Home() {
  // Фильтры живут в адресе: ссылкой на подборку можно поделиться.
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const category = params.get("category") ?? "";
  const city = params.get("city") ?? "";
  const set = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    setParams(next, { replace: true });
  };

  const catalog = useCatalog();
  const search = useDeferredValue(q.trim());
  useTrackSearch(search, category, city);
  const companies = useQuery({
    queryKey: ["companies", search, category, city],
    queryFn: () => api<Company[]>("GET", "/companies?" + new URLSearchParams({ q: search, category, city })),
    placeholderData: keepPreviousData,
  });
  const news = useQuery({ queryKey: ["news", "home"], queryFn: () => api<NewsItem[]>("GET", "/news?limit=5") });
  const filtered = Boolean(search || category || city);

  return (
    <>
      <section className="hero">
        <div className="wrap">
          <h1>Кто внедряет ИИ в Казахстане</h1>
          <p className="hero-lead">
            Компании, которые делают чат-ботов, компьютерное зрение, аналитику и автоматизацию. Сравните по отзывам и
            оставьте заявку — без звонков и поиска контактов.
          </p>
          <div className="search">
            <input
              type="search"
              value={q}
              onChange={(e) => set("q", e.target.value)}
              placeholder="Название или задача: «чат-бот», «прогноз спроса»"
              aria-label="Поиск по компаниям"
            />
            {(catalog.data?.cities.length ?? 0) > 1 && (
              <select value={city} onChange={(e) => set("city", e.target.value)} aria-label="Город">
                <option value="">Все города</option>
                {catalog.data!.cities.map((c) => (
                  <option key={c}>{c}</option>
                ))}
              </select>
            )}
          </div>
          <div className="chips" role="group" aria-label="Услуги">
            <button className={category ? "chip" : "chip is-on"} onClick={() => set("category", "")}>
              Все услуги
            </button>
            {catalog.data?.categories.map((c) => (
              <button
                key={c.slug}
                className={category === c.slug ? "chip is-on" : "chip"}
                onClick={() => set("category", category === c.slug ? "" : c.slug)}
              >
                {c.name}
              </button>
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
                  <button className="btn btn-ghost" onClick={() => setParams({}, { replace: true })}>
                    Сбросить фильтры
                  </button>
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
