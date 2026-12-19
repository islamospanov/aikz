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
 * Язык страницы — из адреса: /kk/…, /en/… и так далее, без префикса — русский. Переключатель
 * открывает другой адрес с перезагрузкой, поэтому язык не меняется, пока страница открыта.
 */
export const lang: Lang = (/^\/(kk|en|th|zh)(?=\/|$)/.exec(window.location.pathname)?.[1] as Lang | undefined) ?? "ru";
document.documentElement.lang = lang;

export const prefix = (l: Lang) => (l === "ru" ? "" : "/" + l);

/** Адрес этой же страницы на другом языке; path — без префикса, как в useLocation. */
export const langPath = (l: Lang, path: string) => (l !== "ru" && path === "/" ? prefix(l) : prefix(l) + path);

export type Key = keyof typeof messages;
type Params = Record<string, string | number>;

const fill = (text: string, params?: Params) =>
  params ? text.replace(/\{(\w+)\}/g, (all, name: string) => String(params[name] ?? all)) : text;

// Место языка в строке messages.
const column = { kk: 0, en: 1, th: 2, zh: 3 } as const;

const raw = (key: Key): string => (lang === "ru" ? key : messages[key][column[lang]]);

/** Перевод. Ключ — русский текст, {имя} — подстановка. Нет ключа в messages.ts — ошибка сборки. */
export const t = (key: Key, params?: Params) => fill(raw(key), params);

/** Перевод с разметкой: "Текст <a>ссылка</a>" и { a: (text) => <Link …>{text}</Link> }. */
export function rich(key: Key, tags: Record<string, (text: string) => ReactNode>, params?: Params): ReactNode {
  // После split части идут по три: обычный текст, имя тега, его содержимое.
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

/** Число с существительным: «3 отзыва», «3 пікір», "3 reviews". */
export function count(n: number, noun: keyof typeof nouns) {
  const w = nouns[noun];
  if (lang === "ru") return plural(n, w.ru[0], w.ru[1], w.ru[2]);
  if (lang === "en") return `${n} ${w.en[n === 1 ? 0 : 1]}`;
  return n + w[lang]; // без форм числа; в китайском и без пробела
}

// Казахские даты пишем сами: не в каждом браузере есть данные Intl для kk.
const kkMonths = "қаңтар ақпан наурыз сәуір мамыр маусым шілде тамыз қыркүйек қазан қараша желтоқсан".split(" ");
// Тайские — тоже сами: Intl добавляет к году эру, а по умолчанию берёт буддийский календарь.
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
