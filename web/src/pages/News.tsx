import { useInfiniteQuery } from "@tanstack/react-query";
import { api, type NewsItem, useAct, useMe, useTitle } from "../api";
import { t } from "../i18n";
import { Failure, Loading, NewsRow } from "../ui";

const PAGE = 20;

export function News() {
  const { data: me } = useMe();
  const admin = me?.role === "admin";
  const act = useAct();
  useTitle(`${t("Новости об искусственном интеллекте")} — ${t("ИИ-компании Казахстана")}`);
  const feed = useInfiniteQuery({
    queryKey: ["news", "feed", admin],
    queryFn: ({ pageParam }) =>
      api<NewsItem[]>("GET", `/news?limit=${PAGE}&offset=${pageParam}${admin ? "&hidden=1" : ""}`),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => (last.length === PAGE ? pages.length * PAGE : undefined),
  });
  const items = feed.data?.pages.flat() ?? [];

  return (
    <div className="wrap narrow page">
      <h1>{t("Новости об искусственном интеллекте")}</h1>
      <p className="lead">
        {t(
          "Собираем из казахстанских и мировых изданий. Короткое резюме пишет ИИ, полный текст — по ссылке на источник.",
        )}
      </p>
      {act.error && <p className="error">{act.error}</p>}
      {feed.isPending ? (
        <Loading />
      ) : feed.isError ? (
        <Failure error={feed.error} />
      ) : items.length === 0 ? (
        <p className="muted">{t("Лента собирается, загляните чуть позже.")}</p>
      ) : (
        <div className="news-list">
          {items.map((n) => (
            <NewsRow
              key={n.id}
              item={n}
              action={
                admin && (
                  <button
                    className="link"
                    disabled={act.busy}
                    onClick={() => act.run(() => api("POST", `/admin/news/${n.id}/hidden`, { hidden: !n.hidden }))}
                  >
                    {n.hidden ? t("Вернуть в ленту") : t("Скрыть")}
                  </button>
                )
              }
            />
          ))}
        </div>
      )}
      {feed.hasNextPage && (
        <button className="btn btn-ghost" disabled={feed.isFetchingNextPage} onClick={() => feed.fetchNextPage()}>
          {feed.isFetchingNextPage ? t("Загружаем…") : t("Показать ещё")}
        </button>
      )}
    </div>
  );
}
