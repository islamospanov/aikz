import { createElement, Fragment, type ReactNode } from "react";
import { messages } from "./messages";

export type Lang = "ru" | "kk" | "en" | "th" | "zh";
export const LANGS: { code: Lang; label: string; name: string }[] = [
  { code: "ru", label: "RU", name: "Русский" },
  { code: "kk", label: "ҚАЗ", name: "Қазақша" },
  { code: "en", label: "EN", name: "English" },
  { code: "th", label: "ไทย", name: "ไทย" },
  { code: "zh", label: "中文", name: "中文" },
];

/**
 * The page language comes from the URL: /kk/…, /en/… and so on, no prefix means Russian. The switcher
 * opens another URL with a reload, so the language never changes while a page is open.
 */
export const lang: Lang = (/^\/(kk|en|th|zh)(?=\/|$)/.exec(window.location.pathname)?.[1] as Lang | undefined) ?? "ru";
document.documentElement.lang = lang;

export const prefix = (l: Lang) => (l === "ru" ? "" : "/" + l);

/** The URL of the same page in another language; path has no prefix, as in useLocation. */
export const langPath = (l: Lang, path: string) => (l !== "ru" && path === "/" ? prefix(l) : prefix(l) + path);

export type Key = keyof typeof messages;
type Params = Record<string, string | number>;

const fill = (text: string, params?: Params) =>
  params ? text.replace(/\{(\w+)\}/g, (all, name: string) => String(params[name] ?? all)) : text;

// Position of the language in a messages row.
const column = { kk: 0, en: 1, th: 2, zh: 3 } as const;

const raw = (key: Key): string => (lang === "ru" ? key : messages[key][column[lang]]);

/** Translation. The key is the Russian text, {name} is a placeholder. A key missing from messages.ts is a build error. */
export const t = (key: Key, params?: Params) => fill(raw(key), params);

/** Translation with markup: "Text <a>link</a>" and { a: (text) => <Link …>{text}</Link> }. */
export function rich(key: Key, tags: Record<string, (text: string) => ReactNode>, params?: Params): ReactNode {
  // After split the parts come in threes: plain text, tag name, tag content.
  const parts = raw(key).split(/<(\w+)>(.*?)<\/\1>/);
  const out: ReactNode[] = [];
  for (let i = 0; i < parts.length; i += 3) {
    out.push(fill(parts[i], params));
    if (i + 2 < parts.length) out.push(tags[parts[i + 1]](fill(parts[i + 2], params)));
  }
  return createElement(Fragment, null, ...out);
}

export function plural(n: number, one: string, few: string, many: string) {
  const d = n % 10;
  const h = n % 100;
  if (d === 1 && h !== 11) return `${n} ${one}`;
  if (d >= 2 && d <= 4 && (h < 12 || h > 14)) return `${n} ${few}`;
  return `${n} ${many}`;
}

const nouns = {
  reviews: { ru: ["отзыв", "отзыва", "отзывов"], kk: " пікір", th: " รีวิว", zh: "条评价", en: ["review", "reviews"] },
  companies: { ru: ["компания", "компании", "компаний"], kk: " компания", th: " บริษัท", zh: "家公司", en: ["company", "companies"] },
} as const;

/** A number with a noun: "3 отзыва", "3 пікір", "3 reviews". */
export function count(n: number, noun: keyof typeof nouns) {
  const w = nouns[noun];
  if (lang === "ru") return plural(n, w.ru[0], w.ru[1], w.ru[2]);
  if (lang === "en") return `${n} ${w.en[n === 1 ? 0 : 1]}`;
  return n + w[lang]; // no plural forms; Chinese has no space either
}

// Kazakh dates are formatted by hand: not every browser has Intl data for kk.
const kkMonths = "қаңтар ақпан наурыз сәуір мамыр маусым шілде тамыз қыркүйек қазан қараша желтоқсан".split(" ");
// So are Thai ones: Intl adds the era to the year and uses the Buddhist calendar by default.
const thMonths = "มกราคม กุมภาพันธ์ มีนาคม เมษายน พฤษภาคม มิถุนายน กรกฎาคม สิงหาคม กันยายน ตุลาคม พฤศจิกายน ธันวาคม".split(" ");
const locale = { ru: "ru-RU", kk: "ru-RU", en: "en-GB", th: "th-TH", zh: "zh-CN" }[lang];
const dateFmt = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric" });
const rel = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });

export function formatDate(iso: string) {
  const d = new Date(iso);
  if (lang === "th") return `${d.getDate()} ${thMonths[d.getMonth()]} ${d.getFullYear()}`;
  return lang === "kk" ? `${d.getFullYear()} ж. ${d.getDate()} ${kkMonths[d.getMonth()]}` : dateFmt.format(d);
}

export function timeAgo(iso: string) {
  const min = Math.round((Date.now() - new Date(iso).getTime()) / 60_000);
  const ago = (n: number, unit: "minute" | "hour" | "day", kk: string) =>
    lang !== "kk" ? rel.format(-n, unit) : unit === "day" && n === 1 ? "кеше" : `${n} ${kk} бұрын`;
  if (min < 60) return ago(Math.max(min, 1), "minute", "минут");
  if (min < 24 * 60) return ago(Math.round(min / 60), "hour", "сағат");
  if (min < 7 * 24 * 60) return ago(Math.round(min / 1440), "day", "күн");
  return formatDate(iso);
}
