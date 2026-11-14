import { useQuery } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { Link, Navigate } from "react-router-dom";
import {
  api,
  type Category,
  type Claim,
  type Company,
  type CompanyFields,
  type Draft,
  formatDate,
  type Review,
  type ServiceRequest,
  type Source,
  useAct,
  useCatalog,
  useMe,
} from "../api";
import { Failure, Field, Loading, Stars, StatusBadge } from "../ui";
import { loginLink } from "./Auth";
import { RequestList } from "./Cabinet";

interface Overview {
  companies: Company[];
  drafts: { company: Company; draft: Draft }[];
  claims: Claim[];
  requests: ServiceRequest[];
  reviews: Review[];
  sources: Source[];
}

export function Admin() {
  const me = useMe();
  const categories = useCatalog().data?.categories;
  const admin = me.data?.role === "admin";
  const overview = useQuery({ queryKey: ["admin"], queryFn: () => api<Overview>("GET", "/admin/overview"), enabled: admin });
  const act = useAct();
  const [note, setNote] = useState("");

  if (me.isPending) return <Loading />;
  if (!me.data) return <Navigate to={loginLink("/admin")} replace />;
  if (!admin) return <Failure error={new Error("Раздел только для администратора")} />;
  if (overview.isPending) return <Loading />;
  if (overview.isError) return <Failure error={overview.error} />;
  const { companies, drafts, claims, requests, reviews, sources } = overview.data;
  const pending = companies.filter((c) => c.status === "pending");
  const setStatus = (c: Company, status: Company["status"], note = "") =>
    act.run(() => api("POST", `/admin/companies/${c.id}/status`, { status, note }));

  return (
    <div className="wrap page admin">
      <h1>Модерация</h1>
      {act.error && (
        <p className="error" role="alert">
          {act.error}
        </p>
      )}

      <h2 className="section-title">
        Новые компании<span className="count">{pending.length}</span>
      </h2>
      {pending.length === 0 && <p className="muted">Очередь пуста.</p>}
      <div className="stack">
        {pending.map((c) => (
          <div className="card" key={c.id}>
            <div className="row between">
              <Link to={`/companies/${c.slug}`}>
                <b>{c.name}</b>
              </Link>
              <span className="muted">{c.city}</span>
            </div>
            <p>{c.tagline}</p>
            <p className="muted">{[c.website, c.email, c.phone, c.telegram && "@" + c.telegram].filter(Boolean).join(" · ")}</p>
            {c.moderationNote && <p className="muted">Повторная подача. Прошлая причина отказа: {c.moderationNote}</p>}
            <Decision busy={act.busy} onDecide={(status, note) => setStatus(c, status, note)} />
          </div>
        ))}
      </div>

      <h2 className="section-title">
        Изменения в карточках<span className="count">{drafts.length}</span>
      </h2>
      {drafts.length === 0 && <p className="muted">Правок на проверке нет.</p>}
      <div className="stack">
        {drafts.map(({ company: c, draft: d }) => (
          <div className="card" key={c.id}>
            <div className="row between">
              <Link to={`/companies/${c.slug}`}>
                <b>{c.name}</b>
              </Link>
              <span className="muted">{formatDate(d.at)}</span>
            </div>
            {d.note && <p className="muted">Повторная подача. Прошлая причина отказа: {d.note}</p>}
            <DraftDiff before={c} after={d.fields} categories={categories} />
            <Decision
              busy={act.busy}
              onDecide={(status, note) =>
                act.run(() => api("POST", `/admin/companies/${c.id}/draft`, { approve: status === "published", at: d.at, note }))
              }
            />
          </div>
        ))}
      </div>

      <h2 className="section-title">
        Заявки на карточки<span className="count">{claims.length}</span>
      </h2>
      {claims.length === 0 && <p className="muted">Никто не просит доступ.</p>}
      <div className="stack">
        {claims.map((k) => (
          <div className="card" key={k.id}>
            <p>
              <b>{k.userName}</b> ({k.userEmail}) просит доступ к{" "}
              <Link to={`/companies/${k.companySlug}`}>{k.companyName}</Link>
            </p>
            <p className="pre">{k.comment}</p>
            <div className="row">
              <button
                className="btn btn-small"
                disabled={act.busy}
                onClick={() => act.run(() => api("POST", `/admin/claims/${k.id}`, { approve: true }))}
              >
                Дать доступ
              </button>
              <button
                className="btn btn-ghost btn-small"
                disabled={act.busy}
                onClick={() => act.run(() => api("POST", `/admin/claims/${k.id}`, { approve: false }))}
              >
                Отказать
              </button>
            </div>
          </div>
        ))}
      </div>

      <h2 className="section-title">
        Все компании<span className="count">{companies.length}</span>
      </h2>
      <p>
        <Link className="btn btn-small" to="/add">
          Добавить компанию
        </Link>
      </p>
      <div className="table-scroll">
        <table>
          <thead>
            <tr>
              <th>Компания</th>
              <th>Статус</th>
              <th>Представитель</th>
              <th>Отзывы</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {companies.map((c) => (
              <tr key={c.id}>
                <td>
                  <Link to={`/companies/${c.slug}`}>{c.name}</Link>
                </td>
                <td>
                  <StatusBadge status={c.status} />
                </td>
                <td>{c.claimed ? "есть" : "—"}</td>
                <td>{c.reviews}</td>
                <td className="actions">
                  <Link to={`/companies/${c.slug}/edit`}>Править</Link>
                  {c.status === "published" ? (
                    <button className="link" disabled={act.busy} onClick={() => setStatus(c, "rejected")}>
                      Снять
                    </button>
                  ) : (
                    <button className="link" disabled={act.busy} onClick={() => setStatus(c, "published")}>
                      Опубликовать
                    </button>
                  )}
                  <DeleteButton company={c} busy={act.busy} onDelete={() => act.run(() => api("DELETE", `/admin/companies/${c.id}`))} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <h2 className="section-title">
        Отзывы<span className="count">{reviews.length}</span>
      </h2>
      {reviews.length === 0 && <p className="muted">Отзывов пока нет.</p>}
      <div className="stack">
        {reviews.map((r) => (
          <div className={r.hidden ? "card is-hidden" : "card"} key={r.id}>
            <div className="row between">
              <span>
                <b>{r.author}</b> о <Link to={`/companies/${r.companySlug}`}>{r.companyName}</Link> <Stars value={r.rating} />
              </span>
              <button
                className="link"
                disabled={act.busy}
                onClick={() => act.run(() => api("POST", `/admin/reviews/${r.id}/hidden`, { hidden: !r.hidden }))}
              >
                {r.hidden ? "Вернуть" : "Скрыть"}
              </button>
            </div>
            <p className="pre">{r.body}</p>
          </div>
        ))}
      </div>

      <h2 className="section-title">
        Заявки клиентов<span className="count">{requests.length}</span>
      </h2>
      <p className="muted">
        Все заявки каталога. Компаниям без представителя и без почты заявку нужно передать вручную.
      </p>
      {requests.length > 0 && <RequestList items={requests} incoming />}

      <h2 className="section-title">Источники новостей</h2>
      <div className="stack">
        {sources.map((s) => (
          <div className="row between" key={s.id}>
            <span>
              <b>{s.name}</b> <span className="muted">{s.url}</span>{" "}
              {s.topical && <span className="badge badge-published">только про ИИ</span>}
            </span>
            <button className="link" disabled={act.busy} onClick={() => act.run(() => api("DELETE", `/admin/sources/${s.id}`))}>
              Удалить
            </button>
          </div>
        ))}
      </div>
      <SourceForm />
      <p className="row">
        <button
          className="btn btn-ghost btn-small"
          disabled={act.busy}
          onClick={async () => {
            setNote("");
            let added = 0;
            const ok = await act.run(async () => {
              added = (await api<{ added: number }>("POST", "/admin/news/refresh")).added;
            });
            if (ok) setNote(`Добавлено новостей: ${added}`);
          }}
        >
          {act.busy ? "Работаем…" : "Обновить ленту сейчас"}
        </button>
        {note && <span className="success">{note}</span>}
      </p>
    </div>
  );
}

const fieldLabels: [keyof CompanyFields, string][] = [
  ["name", "Название"],
  ["tagline", "Коротко о компании"],
  ["categories", "Услуги"],
  ["description", "Описание"],
  ["city", "Город"],
  ["foundedYear", "Год основания"],
  ["website", "Сайт"],
  ["email", "Почта для заявок"],
  ["phone", "Телефон"],
  ["telegram", "Telegram"],
];

/** Только изменённые поля: было → стало. */
function DraftDiff({ before, after, categories }: { before: CompanyFields; after: CompanyFields; categories?: Category[] }) {
  const show = (key: keyof CompanyFields, f: CompanyFields) => {
    if (key === "categories") {
      return [...f.categories]
        .sort()
        .map((s) => categories?.find((c) => c.slug === s)?.name ?? s)
        .join(", ");
    }
    return String(f[key] ?? "");
  };
  const changed = fieldLabels.filter(([key]) => show(key, before) !== show(key, after));
  if (changed.length === 0) return <p className="muted">Поля совпадают с текущей версией.</p>;
  return (
    <dl className="diff">
      {changed.map(([key, label]) => (
        <div key={key}>
          <dt>{label}</dt>
          <dd>
            <del className="pre">{show(key, before) || "—"}</del>
            <ins className="pre">{show(key, after) || "—"}</ins>
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Решение по карточке в очереди: публикация сразу, отказ — с причиной для представителя. */
function Decision({ busy, onDecide }: { busy: boolean; onDecide: (status: Company["status"], note?: string) => void }) {
  const [rejecting, setRejecting] = useState(false);
  const [note, setNote] = useState("");
  if (rejecting) {
    return (
      <form
        className="form"
        onSubmit={(e) => {
          e.preventDefault();
          onDecide("rejected", note);
        }}
      >
        <Field label="Причина отказа" hint="Придёт представителю на почту и будет видна на карточке">
          <textarea rows={2} maxLength={1000} value={note} onChange={(e) => setNote(e.target.value)} autoFocus />
        </Field>
        <div className="row">
          <button className="btn btn-small" disabled={busy}>
            Отклонить
          </button>
          <button type="button" className="link" onClick={() => setRejecting(false)}>
            Отмена
          </button>
        </div>
      </form>
    );
  }
  return (
    <div className="row">
      <button className="btn btn-small" disabled={busy} onClick={() => onDecide("published")}>
        Опубликовать
      </button>
      <button className="btn btn-ghost btn-small" disabled={busy} onClick={() => setRejecting(true)}>
        Отклонить…
      </button>
    </div>
  );
}

/** Удаление в два нажатия вместо диалога подтверждения. */
function DeleteButton({ company, busy, onDelete }: { company: Company; busy: boolean; onDelete: () => void }) {
  const [armed, setArmed] = useState(false);
  return armed ? (
    <button className="link danger" disabled={busy} onClick={onDelete} onBlur={() => setArmed(false)}>
      Точно удалить «{company.name}» с отзывами и заявками?
    </button>
  ) : (
    <button className="link danger" onClick={() => setArmed(true)}>
      Удалить
    </button>
  );
}

function SourceForm() {
  const act = useAct();
  const [form, setForm] = useState({ name: "", url: "", topical: false });
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (await act.run(() => api("POST", "/admin/sources", form))) setForm({ name: "", url: "", topical: false });
  };
  return (
    <form className="card form" onSubmit={submit}>
      <h3>Добавить источник</h3>
      <div className="cols">
        <Field label="Название">
          <input required minLength={2} maxLength={60} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        </Field>
        <Field label="Адрес RSS-ленты">
          <input type="url" required value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} />
        </Field>
      </div>
      <label className="check">
        <input type="checkbox" checked={form.topical} onChange={(e) => setForm({ ...form, topical: e.target.checked })} />
        Лента целиком про ИИ — брать все статьи без отбора
      </label>
      {act.error && <p className="error">{act.error}</p>}
      <button className="btn btn-small" disabled={act.busy}>
        Добавить
      </button>
    </form>
  );
}
