import { useEffect } from "react";
import { useLocation } from "react-router-dom";
import { api } from "./api";

// Статистика не должна мешать сайту: ошибки отправки не показываем.
const send = (event: Record<string, unknown>) => void api("POST", "/events", event).catch(() => {});

let lastView = "";
let lastSearch = "";
const formsStarted = new Set<number>();

export type Channel = "website" | "email" | "phone" | "telegram" | "instagram";

export const trackContact = (company: number, channel: Channel) => send({ kind: "contact", company, channel });

/** Человек начал заполнять заявку; для одной компании — один раз за заход. */
export function trackForm(company: number) {
  if (formsStarted.has(company)) return;
  formsStarted.add(company);
  send({ kind: "form", company });
}

/** Считает просмотры страниц. Источник и метки utm_* берём только у первой страницы захода. */
export function TrackViews() {
  const { pathname } = useLocation();
  useEffect(() => {
    if (pathname === lastView) return; // StrictMode запускает эффект дважды
    const entry = lastView === "";
    lastView = pathname;
    const params = new URLSearchParams(window.location.search);
    send({
      kind: "view",
      path: pathname,
      entry,
      ...(entry && {
        referrer: document.referrer,
        source: params.get("utm_source") ?? "",
        medium: params.get("utm_medium") ?? "",
        campaign: params.get("utm_campaign") ?? "",
      }),
    });
  }, [pathname]);
  return null;
}

/** Записывает поиск, когда человек перестал печатать: недописанные слова в статистике не нужны. */
export function useTrackSearch(query: string, category: string, city: string) {
  useEffect(() => {
    if (!query && !category && !city) return;
    const timer = setTimeout(() => {
      const key = JSON.stringify([query, category, city]);
      if (key === lastSearch) return; // вернулись к той же выдаче
      lastSearch = key;
      send({ kind: "search", query, category, city });
    }, 1200);
    return () => clearTimeout(timer);
  }, [query, category, city]);
}
