import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { Link, Navigate } from "react-router-dom";
import { api, type Category, useCatalog, useMe } from "../api";
import { plural, timeAgo } from "../i18n";
import { Failure, Loading } from "../ui";
import { loginLink } from "./Auth";

interface Day {
  day: string;
  views: number;
  visitors: number;
}

interface Search {
  query: string;
  category: string;
  city: string;
  count: number;
  visitors: number;
  lastAt: string;
  emails: string[];
}

/** Visitors who reached each step, out of those who opened a profile. */
interface Funnel {
  cards: number;
  leads: number;
  contacts: number;
  forms: number;
  requests: number;
}

interface Card {
  slug: string;
  name: string;
  cards: number;
  contacts: number;
  forms: number;
  requests: number;
  website: number;
  email: number;
  phone: number;
  telegram: number;
  instagram: number;
}

interface StatsData {
  views: number;
  visitors: number;
  searches: number;
  emptySearches: number;
  days: Day[];
  empty: Search[];
  top: Search[];
  sources: { source: string; medium: string; campaign: string; visitors: number }[];
  funnel: Funnel;
  companies: Card[];
  pages: { path: string; views: number; visitors: number }[];
}

const num = new Intl.NumberFormat("ru-RU");
const dayFmt = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", timeZone: "UTC" });
const formatDay = (day: string) => dayFmt.format(new Date(day + "T00:00:00Z"));

export function Stats() {
  const me = useMe();
  const categories = useCatalog().data?.categories;
  const admin = me.data?.role === "admin";
  const [days, setDays] = useState(30);
  const stats = useQuery({
    queryKey: ["stats", days],
    queryFn: () => api<StatsData>("GET", `/admin/stats?days=${days}`),
    enabled: admin,
    placeholderData: keepPreviousData,
  });

  if (me.isPending) return <Loading />;
  if (!me.data) return <Navigate to={loginLink("/admin/stats")} replace />;
  if (!admin) return <Failure error={new Error("Раздел только для администратора")} />;
  if (stats.isPending) return <Loading />;
  if (stats.isError) return <Failure error={stats.error} />;
  const s = stats.data;

  return (
    <div className="wrap page">
      <div className="row between">
        <h1>Статистика</h1>
        <div className="chips" role="group" aria-label="Период">
          {[7, 30, 90].map((n) => (
            <button key={n} className={n === days ? "chip is-on" : "chip"} aria-pressed={n === days} onClick={() => setDays(n)}>
              {plural(n, "день", "дня", "дней")}
            </button>
          ))}
        </div>
      </div>
      <p className="muted stats-note">
        Без ботов и администраторов. Посетитель — это адрес и браузер, поэтому люди в одной сети с одинаковым браузером
        считаются за одного.
      </p>

      <dl className="tiles">
        <Tile label="Посетители" value={s.visitors} />
        <Tile label="Просмотры" value={s.views} />
        <Tile label="Поиски" value={s.searches} />
        <Tile label="Поиски без результатов" value={s.emptySearches} />
      </dl>

      <h2 className="section-title">Посетители по дням</h2>
      <DaysChart days={s.days} />

      <h2 className="section-title">Воронка</h2>
      <FunnelChart visitors={s.visitors} funnel={s.funnel} />

      <h2 className="section-title">Карточки компаний</h2>
      <p className="muted">Числа — посетители. Представитель в своей карточке не считается.</p>
      <Table
        head={["Компания", "Открыли", "Нажали на контакт", "На какой", "Начали заявку", "Отправили"]}
        empty="Карточки пока не открывали."
      >
        {s.companies.map((c) => (
          <tr key={c.slug}>
            <td>
              <Link to={`/companies/${c.slug}`}>{c.name}</Link>
            </td>
            <td>{num.format(c.cards)}</td>
            <td>{num.format(c.contacts)}</td>
            <td>
              {CHANNELS.filter(([key]) => c[key] > 0)
                .map(([key, label]) => `${label} ${num.format(c[key])}`)
                .join(", ")}
            </td>
            <td>{num.format(c.forms)}</td>
            <td>{num.format(c.requests)}</td>
          </tr>
        ))}
      </Table>

      <h2 className="section-title">Искали и не нашли</h2>
      <Searches items={s.empty} categories={categories} empty="Поисков без результатов не было." />

      <h2 className="section-title">Искали и нашли</h2>
      <Searches items={s.top} categories={categories} empty="Поисков пока не было." />

      <h2 className="section-title">Откуда пришли</h2>
      <Table head={["Источник", "Канал", "Кампания", "Посетители"]} empty="Заходов пока не было.">
        {s.sources.map((x) => (
          <tr key={`${x.source}|${x.medium}|${x.campaign}`}>
            <td>{x.source || "Прямой заход"}</td>
            <td>{x.medium}</td>
            <td>{x.campaign}</td>
            <td>{num.format(x.visitors)}</td>
          </tr>
        ))}
      </Table>

      <h2 className="section-title">Страницы</h2>
      <Table head={["Адрес", "Посетители", "Просмотры"]} empty="Просмотров пока не было.">
        {s.pages.map((p) => (
          <tr key={p.path}>
            <td>
              <Link to={p.path}>{p.path}</Link>
            </td>
            <td>{num.format(p.visitors)}</td>
            <td>{num.format(p.views)}</td>
          </tr>
        ))}
      </Table>
    </div>
  );
}

const CHANNELS = [
  ["website", "сайт"],
  ["phone", "телефон"],
  ["telegram", "Telegram"],
  ["instagram", "Instagram"],
  ["email", "почта"],
] as const;

const percent = (part: number, whole: number) => (whole === 0 ? "—" : `${Math.round((part / whole) * 100)}%`);

/** The share is counted from the previous step. */
function FunnelChart({ visitors, funnel: f }: { visitors: number; funnel: Funnel }) {
  if (visitors === 0) return <p className="muted">Посещений пока не было.</p>;
  const steps = [
    { label: "Зашли на сайт", value: visitors, note: "" },
    { label: "Открыли карточку", value: f.cards, note: `${percent(f.cards, visitors)} от зашедших` },
    { label: "Нажали на контакт или отправили заявку", value: f.leads, note: `${percent(f.leads, f.cards)} от открывших` },
  ];
  return (
    <div className="card">
      <ol className="funnel">
        {steps.map((s) => (
          <li key={s.label}>
            <div className="row between">
              <span>{s.label}</span>
              <span>
                {s.note && <span className="muted">{s.note} · </span>}
                <b>{num.format(s.value)}</b>
              </span>
            </div>
            <div className="funnel-track" aria-hidden>
              <span style={{ width: `${(s.value / visitors) * 100}%` }} />
            </div>
          </li>
        ))}
      </ol>
      <p className="muted funnel-note">
        Нажали на контакт — {num.format(f.contacts)}. Начали заявку — {num.format(f.forms)}, отправили —{" "}
        {num.format(f.requests)}
        {f.forms > 0 && ` (${percent(f.requests, f.forms)} от начавших)`}.
      </p>
    </div>
  );
}

function Tile({ label, value }: { label: string; value: number }) {
  return (
    <div className="card">
      <dt className="muted">{label}</dt>
      <dd>{num.format(value)}</dd>
    </div>
  );
}

function Table({ head, empty, children }: { head: string[]; empty: string; children: ReactNode[] }) {
  if (children.length === 0) return <p className="muted">{empty}</p>;
  return (
    <div className="table-scroll">
      <table>
        <thead>
          <tr>
            {head.map((h) => (
              <th key={h}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}

function Searches({ items, categories, empty }: { items: Search[]; categories?: Category[]; empty: string }) {
  return (
    <Table head={["Запрос", "Фильтры", "Посетители", "Раз", "Последний", "Кто из вошедших"]} empty={empty}>
      {items.map((x) => (
        <tr key={`${x.query}|${x.category}|${x.city}`}>
          <td>{x.query || <span className="muted">только фильтры</span>}</td>
          <td>{[categories?.find((c) => c.slug === x.category)?.name ?? x.category, x.city].filter(Boolean).join(", ")}</td>
          <td>{num.format(x.visitors)}</td>
          <td>{num.format(x.count)}</td>
          <td>{timeAgo(x.lastAt)}</td>
          <td>{x.emails.join(", ")}</td>
        </tr>
      ))}
    </Table>
  );
}

/** One bar per day; hover or focus shows the numbers, the same data is available as a table. */
function DaysChart({ days }: { days: Day[] }) {
  const [active, setActive] = useState<number | null>(null);
  const max = Math.max(...days.map((d) => d.visitors));
  if (max === 0) return <p className="muted">Посещений пока не было.</p>;
  const label = (d: Day) =>
    `${formatDay(d.day)}: ${plural(d.visitors, "посетитель", "посетителя", "посетителей")}, ${plural(d.views, "просмотр", "просмотра", "просмотров")}`;
  const shown = active === null ? undefined : days[active];
  return (
    <div className="card">
      <p className="days-info muted">{shown ? label(shown) : `Максимум за день — ${num.format(max)}`}</p>
      <div className="days" onMouseLeave={() => setActive(null)}>
        {days.map((d, i) => (
          <button
            key={d.day}
            type="button"
            aria-label={label(d)}
            onMouseEnter={() => setActive(i)}
            onFocus={() => setActive(i)}
            onBlur={() => setActive(null)}
            onClick={() => setActive(i)}
          >
            <span style={{ height: `${(d.visitors / max) * 100}%` }} />
          </button>
        ))}
      </div>
      <div className="row between muted days-axis">
        <span>{formatDay(days[0].day)}</span>
        <span>{formatDay(days[days.length - 1].day)}</span>
      </div>
      <details>
        <summary>Таблицей</summary>
        <Table head={["День", "Посетители", "Просмотры"]} empty="">
          {[...days].reverse().map((d) => (
            <tr key={d.day}>
              <td>{formatDay(d.day)}</td>
              <td>{num.format(d.visitors)}</td>
              <td>{num.format(d.views)}</td>
            </tr>
          ))}
        </Table>
      </details>
    </div>
  );
}
