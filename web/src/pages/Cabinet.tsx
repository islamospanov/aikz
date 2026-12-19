import { useQuery } from "@tanstack/react-query";
import { Link, Navigate } from "react-router-dom";
import { api, type Company, type ServiceRequest, useMe } from "../api";
import { formatDate, rich, t } from "../i18n";
import { Failure, Loading, Rating, StatusBadge } from "../ui";
import { loginLink } from "./Auth";

interface CabinetData {
  companies: Company[];
  inbox: ServiceRequest[];
  sent: ServiceRequest[];
}

export function RequestList({ items, incoming }: { items: ServiceRequest[]; incoming: boolean }) {
  return (
    <div className="stack">
      {items.map((r) => (
        <article className="card request" key={r.id}>
          <div className="request-head">
            <Link to={`/companies/${r.companySlug}`}>{r.companyName}</Link>
            <time className="muted">{formatDate(r.createdAt)}</time>
          </div>
          {incoming && (
            <p>
              <b>{r.name}</b> · {r.contact}
            </p>
          )}
          <p className="pre">{r.message}</p>
        </article>
      ))}
    </div>
  );
}

export function Cabinet() {
  const me = useMe();
  const cabinet = useQuery({
    queryKey: ["my"],
    queryFn: () => api<CabinetData>("GET", "/my"),
    enabled: Boolean(me.data),
  });
  if (me.isPending) return <Loading />;
  if (!me.data) return <Navigate to={loginLink("/cabinet")} replace />;
  if (cabinet.isPending) return <Loading />;
  if (cabinet.isError) return <Failure error={cabinet.error} />;
  const { companies, inbox, sent } = cabinet.data;

  return (
    <div className="wrap narrow page">
      <h1>{t("Кабинет")}</h1>
      <p className="lead">{me.data.name} · {me.data.email}</p>

      <h2 className="section-title">{t("Мои компании")}</h2>
      {companies.length === 0 ? (
        <p className="muted">
          {rich(
            "Вы пока не представляете ни одну компанию. <a>Добавьте компанию</a> или найдите свою в каталоге и нажмите «Это ваша компания?».",
            { a: (s) => <Link to="/add">{s}</Link> },
          )}
        </p>
      ) : (
        <div className="stack">
          {companies.map((c) => (
            <div className="card row between" key={c.id}>
              <div>
                <Link to={`/companies/${c.slug}`}>
                  <b>{c.name}</b>
                </Link>{" "}
                <StatusBadge status={c.status} />
                {c.draftStatus === "pending" && <span className="badge badge-pending">{t("Изменения на проверке")}</span>}
                {c.draftStatus === "rejected" && <span className="badge badge-rejected">{t("Изменения отклонены")}</span>}
                <div>
                  <Rating company={c} />
                </div>
                {c.status === "rejected" && c.moderationNote && (
                  <p className="muted">{t("Причина отказа: {note}", { note: c.moderationNote })}</p>
                )}
              </div>
              <Link className="btn btn-ghost btn-small" to={`/companies/${c.slug}/edit`}>
                {t("Редактировать")}
              </Link>
            </div>
          ))}
        </div>
      )}

      {companies.length > 0 && (
        <>
          <h2 className="section-title">
            {t("Заявки клиентов")}<span className="count">{inbox.length}</span>
          </h2>
          {inbox.length === 0 ? <p className="muted">{t("Заявок пока нет.")}</p> : <RequestList items={inbox} incoming />}
        </>
      )}

      <h2 className="section-title">{t("Мои заявки")}</h2>
      {sent.length === 0 ? (
        <p className="muted">
          {rich("Вы ещё не обращались к компаниям. <a>Выбрать в каталоге</a>", { a: (s) => <Link to="/">{s}</Link> })}
        </p>
      ) : (
        <RequestList items={sent} incoming={false} />
      )}
    </div>
  );
}
