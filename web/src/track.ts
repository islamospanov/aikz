import { useEffect } from "react";
import { useLocation } from "react-router-dom";
import { api } from "./api";

// Statistics must not get in the way of the site: sending errors are not shown.
const send = (event: Record<string, unknown>) => void api("POST", "/events", event).catch(() => {});

let lastView = "";
let lastSearch = "";
const formsStarted = new Set<number>();

export type Channel = "website" | "email" | "phone" | "telegram" | "instagram";

export const trackContact = (company: number, channel: Channel) => send({ kind: "contact", company, channel });

/** The person started filling in a request; once per visit for each company. */
export function trackForm(company: number) {
  if (formsStarted.has(company)) return;
  formsStarted.add(company);
  send({ kind: "form", company });
}

/** Counts page views. The source and utm_* tags are taken only from the first page of a visit. */
export function TrackViews() {
  const { pathname } = useLocation();
  useEffect(() => {
    if (pathname === lastView) return; // StrictMode runs effects twice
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

/** Records a search once the person stops typing: unfinished words are useless in statistics. */
export function useTrackSearch(query: string, category: string, city: string) {
  useEffect(() => {
    if (!query && !category && !city) return;
    const timer = setTimeout(() => {
      const key = JSON.stringify([query, category, city]);
      if (key === lastSearch) return; // back to the same results
      lastSearch = key;
      send({ kind: "search", query, category, city });
    }, 1200);
    return () => clearTimeout(timer);
  }, [query, category, city]);
}
