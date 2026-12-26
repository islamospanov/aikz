import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { type Category, type Company, useCatalog } from "./api";
import { count, rich, t } from "./i18n";

export function Stars({ value }: { value: number }) {
  const full = Math.round(value);
  return (
    <span className="stars" role="img" aria-label={t("Оценка {n} из 5", { n: value.toFixed(1) })}>
      {"★".repeat(full)}
      <span className="stars-off">{"★".repeat(5 - full)}</span>
    </span>
  );
}

export function Rating({ company }: { company: Company }) {
  if (company.reviews === 0) return <span className="muted">{t("Отзывов пока нет")}</span>;
  return (
    <span className="rating">
      <Stars value={company.rating} /> <b>{company.rating.toFixed(1)}</b>
      <span className="muted"> · {count(company.reviews, "reviews")}</span>
    </span>
  );
}

/** A square with the first letter of the name; the color depends on the name and never changes. */
export function Avatar({ name, large }: { name: string; large?: boolean }) {
  const clean = name.replace(/^Демо:\s*/, "");
  let hue = 0;
  for (const ch of clean) hue = (hue * 31 + ch.codePointAt(0)!) % 360;
  return (
    <span className={large ? "avatar avatar-lg" : "avatar"} style={{ background: `oklch(0.55 0.11 ${hue})` }} aria-hidden>
      {clean.trim().charAt(0).toUpperCase()}
    </span>
  );
}

/** links: tags lead to service pages; not possible inside a card that is itself a link. */
export function Tags({ slugs, categories, links }: { slugs: string[]; categories?: Category[]; links?: boolean }) {
  const name = (s: string) => categories?.find((c) => c.slug === s)?.name ?? s;
  return (
    <span className="tags">
      {slugs.map((s) =>
        links ? (
          <Link className="tag" key={s} to={`/services/${s}`}>
            {name(s)}
          </Link>
        ) : (
          <span className="tag" key={s}>
            {name(s)}
          </span>
        ),
      )}
    </span>
  );
}

/** The profile was created by an administrator from public sources and has no representative yet. */
export function UnverifiedBadge({ company }: { company: Company }) {
  if (company.claimed) return null;
  return (
    <span className="badge badge-unverified" title={t("Карточку составила редакция каталога по открытым источникам. Компания её пока не подтвердила.")}>
      {t("Не подтверждена компанией")}
    </span>
  );
}

export function CompanyCard({ company, categories }: { company: Company; categories?: Category[] }) {
  const cities = useCatalog().data?.cities;
  return (
    <Link className="card company-card" to={`/companies/${company.slug}`}>
      <div className="company-card-head">
        <Avatar name={company.name} />
        <div>
          <h3>{company.name}</h3>
          {company.city && (
            <span className="muted">{cities?.find((c) => c.name === company.city)?.label ?? company.city}</span>
          )}
        </div>
      </div>
      <p>{(company.translation ?? company).tagline}</p>
      <Tags slugs={company.categories} categories={categories} />
      <Rating company={company} />
      <UnverifiedBadge company={company} />
    </Link>
  );
}

export const StatusBadge = ({ status }: { status: Company["status"] }) => (
  <span className={`badge badge-${status}`}>
    {{ pending: t("На модерации"), published: t("Опубликована"), rejected: t("Отклонена") }[status]}
  </span>
);

export function NotFound() {
  return (
    <div className="wrap narrow pad">
      <h1>{t("Такой страницы нет")}</h1>
      <p>
        {rich("Возможно, ссылка устарела. <a>Перейти в каталог</a>", { a: (s) => <Link to="/">{s}</Link> })}
      </p>
    </div>
  );
}

export const Loading = () => <p className="muted pad">{t("Загружаем…")}</p>;

export const Failure = ({ error }: { error: unknown }) => (
  <p className="error pad" role="alert">
    {error instanceof Error ? error.message : t("Не удалось загрузить")}
  </p>
);

export function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  );
}
