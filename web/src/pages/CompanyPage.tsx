import { useQuery } from "@tanstack/react-query";
import { type FormEvent, type MouseEvent, useEffect, useState } from "react";
import { Link, useLocation, useParams, useSearchParams } from "react-router-dom";
import { api, type Company, type Draft, formatDate, type Review, useAct, useCatalog, useMe, useTitle, type User } from "../api";
import { Avatar, Failure, Field, Loading, Rating, Stars, StatusBadge, Tags, UnverifiedBadge } from "../ui";
import { type Channel, trackContact, trackForm } from "../track";
import { loginLink } from "./Auth";

interface Detail {
  company: Company;
  reviews: Review[];
  canManage: boolean;
  draft: Draft | null;
}

/**
 * Код приглашения из ссылки, которую администратор отправил компании (?invite=…).
 * Запоминаем его в браузере: человек может уйти регистрироваться и подтверждать почту.
 */
function useInvite(slug: string | undefined) {
  const [params] = useSearchParams();
  const key = `aikz-invite:${slug}`;
  const fromLink = params.get("invite") ?? "";
  useEffect(() => {
    if (!fromLink) return;
    try {
      localStorage.setItem(key, fromLink);
    } catch {
      /* без хранилища код живёт, пока открыта ссылка */
    }
  }, [key, fromLink]);
  if (fromLink) return fromLink;
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
}

function forgetInvite(slug: string) {
  try {
    localStorage.removeItem(`aikz-invite:${slug}`);
  } catch {
    /* нечего забывать */
  }
}

export function CompanyPage() {
  const { slug } = useParams();
  const storedInvite = useInvite(slug);
  // done — карточку только что подтвердили по приглашению; dropped — ссылка не подошла.
  const [invitePhase, setInvitePhase] = useState<"active" | "done" | "dropped">("active");
  const invite = invitePhase === "dropped" ? "" : storedInvite;
  const { data: me } = useMe();
  const catalog = useCatalog();
  const detail = useQuery({ queryKey: ["company", slug], queryFn: () => api<Detail>("GET", `/companies/${slug}`) });

  useTitle(detail.data && `${detail.data.company.name} — услуги ИИ, отзывы и контакты`);

  if (detail.isPending) return <Loading />;
  if (detail.isError) return <Failure error={detail.error} />;
  const { company: c, reviews, canManage, draft } = detail.data;
  const mine = reviews.find((r) => r.mine);
  // Средняя кнопка мыши открывает ссылку в новой вкладке, но приходит как auxclick.
  const track = (channel: Channel) => ({
    onClick: () => trackContact(c.id, channel),
    onAuxClick: (e: MouseEvent) => {
      if (e.button === 1) trackContact(c.id, channel);
    },
  });
  const city = catalog.data?.cities.find((x) => x.name === c.city);
  const site = c.website.replace(/^https?:\/\//, "").replace(/\/$/, "");

  return (
    <div className="wrap page company">
      <div>
        {c.status !== "published" && (
          <p className="notice">
            <StatusBadge status={c.status} />{" "}
            {c.status === "pending"
              ? "Карточку видите только вы. Она появится в каталоге после проверки."
              : "Карточка не прошла проверку. Поправьте её — она вернётся на модерацию."}
            {c.status === "rejected" && c.moderationNote && (
              <>
                <br />
                <b>Причина:</b> {c.moderationNote}
              </>
            )}
          </p>
        )}
        {draft && (
          <p className="notice">
            {draft.status === "pending" ? (
              <>Ваши изменения на проверке у модератора. До решения в каталоге эта версия карточки.</>
            ) : (
              <>
                Изменения не прошли проверку{draft.note && <>: {draft.note}</>}. В каталоге осталась эта версия.{" "}
                <Link to={`/companies/${c.slug}/edit`}>Поправить изменения</Link>
              </>
            )}
          </p>
        )}
        <header className="company-head">
          <Avatar name={c.name} large />
          <div>
            <h1>{c.name}</h1>
            <p className="lead">{c.tagline}</p>
            <p className="company-facts">
              {city ? <Link to={`/cities/${city.slug}`}>{c.city}</Link> : <span>{c.city}</span>}
              {c.foundedYear && <span>Работает с {c.foundedYear} года</span>}
              <Rating company={c} />
              <UnverifiedBadge company={c} />
              <span>Обновлено {formatDate(c.updatedAt)}</span>
            </p>
          </div>
        </header>
        <Tags slugs={c.categories} categories={catalog.data?.categories} links />

        <section className="prose">
          {c.description.split(/\n+/).map((p, i) => (
            <p key={i}>{p}</p>
          ))}
        </section>

        <section className="contacts">
          {c.website && (
            <a href={c.website} target="_blank" rel="noopener noreferrer nofollow" {...track("website")}>
              {site}
            </a>
          )}
          {c.email && (
            <a href={`mailto:${c.email}`} {...track("email")}>
              {c.email}
            </a>
          )}
          {c.phone && (
            <a href={`tel:${c.phone.replace(/[^\d+]/g, "")}`} {...track("phone")}>
              {c.phone}
            </a>
          )}
          {c.telegram && (
            <a href={`https://t.me/${c.telegram}`} target="_blank" rel="noopener noreferrer nofollow" {...track("telegram")}>
              Telegram: @{c.telegram}
            </a>
          )}
          {c.instagram && (
            <a
              href={`https://www.instagram.com/${c.instagram}/`}
              target="_blank"
              rel="noopener noreferrer nofollow"
              {...track("instagram")}
            >
              Instagram: @{c.instagram}
            </a>
          )}
        </section>

        {c.status === "published" && (
          <a className="btn to-request" href="#request">
            Оставить заявку
          </a>
        )}

        {canManage && (
          <p>
            <Link className="btn btn-ghost" to={`/companies/${c.slug}/edit`}>
              Редактировать карточку
            </Link>
          </p>
        )}

        <section>
          <h2 className="section-title">
            Отзывы{reviews.length > 0 && <span className="count">{reviews.length}</span>}
          </h2>
          {reviews.length === 0 && <p className="muted">Отзывов пока нет. Работали с компанией? Расскажите, как всё прошло.</p>}
          <div className="reviews">
            {reviews.map((r) => (
              <ReviewItem key={r.id} review={r} canReply={canManage} />
            ))}
          </div>
          {c.status === "published" &&
            (me ? (
              <ReviewForm company={c} existing={mine} key={mine?.id ?? 0} />
            ) : (
              <p>
                <LoginLink>Войдите</LoginLink>, чтобы оставить отзыв.
              </p>
            ))}
        </section>
      </div>

      <aside className="company-side" id="request">
        {c.status === "published" && invitePhase === "done" && <InviteDone company={c} />}
        {c.status === "published" && !c.claimed && invite && invitePhase === "active" && (
          <InviteBox
            company={c}
            me={me ?? null}
            invite={invite}
            onClaimed={() => setInvitePhase("done")}
            onDrop={() => setInvitePhase("dropped")}
          />
        )}
        {c.status === "published" && <RequestForm company={c} me={me ?? null} />}
        {c.status === "published" && !c.claimed && !invite && <ClaimBox company={c} me={me ?? null} />}
      </aside>
    </div>
  );
}

function LoginLink({ children }: { children: string }) {
  const { pathname, search } = useLocation();
  return <Link to={loginLink(pathname + search)}>{children}</Link>;
}

function InviteDone({ company }: { company: Company }) {
  return (
    <div className="card form invite">
      <h3>Карточка ваша</h3>
      <p>
        Теперь вы представитель «{company.name}». Заявки клиентов — в <Link to="/cabinet">кабинете</Link>. Добавьте почту
        в карточку, чтобы новые заявки приходили и на неё.
      </p>
      <Link className="btn btn-small" to={`/companies/${company.slug}/edit`}>
        Заполнить карточку
      </Link>
    </div>
  );
}

/** Компания пришла по ссылке-приглашению: подтверждает карточку без проверки модератором. */
function InviteBox({
  company,
  me,
  invite,
  onClaimed,
  onDrop,
}: {
  company: Company;
  me: User | null;
  invite: string;
  onClaimed: () => void;
  onDrop: () => void;
}) {
  const act = useAct();
  const [comment, setComment] = useState("");
  return (
    <div className="card form invite">
      <h3>Это ваша компания</h3>
      <p>
        Вы перешли по приглашению. Подтвердите карточку — откроются заявки клиентов, и вы сможете править описание и
        отвечать на отзывы. Это бесплатно.
      </p>
      {!me ? (
        <p>
          <LoginLink>Войдите или зарегистрируйтесь</LoginLink>, затем вернитесь на эту страницу.
        </p>
      ) : !me.emailVerified && me.role !== "admin" ? (
        <p className="muted">Подтвердите почту по ссылке из письма, затем вернитесь на эту страницу.</p>
      ) : (
        <form
          className="form"
          onSubmit={async (e) => {
            e.preventDefault();
            await act.run(async () => {
              await api("POST", `/companies/${company.id}/claim`, { comment, invite });
              // До обновления карточки: с представителем блок приглашения уже не покажется.
              forgetInvite(company.slug);
              onClaimed();
            });
          }}
        >
          <Field label="Кто вы в компании" hint="Необязательно: должность или роль">
            <input maxLength={1000} value={comment} onChange={(e) => setComment(e.target.value)} />
          </Field>
          {act.error && (
            <p className="error" role="alert">
              {act.error}{" "}
              <button
                type="button"
                className="link"
                onClick={() => {
                  forgetInvite(company.slug);
                  onDrop();
                }}
              >
                Запросить доступ без приглашения
              </button>
            </p>
          )}
          <button className="btn" disabled={act.busy}>
            Подтвердить карточку
          </button>
        </form>
      )}
    </div>
  );
}

function ReviewItem({ review: r, canReply }: { review: Review; canReply: boolean }) {
  const act = useAct();
  const [reply, setReply] = useState<string | null>(null);
  return (
    <article className="review">
      <div className="review-head">
        <b>{r.author}</b>
        <Stars value={r.rating} />
        {r.verified && (
          <span className="badge badge-published" title="Автор оставлял этой компании заявку через каталог">
            Обращался через каталог
          </span>
        )}
        <time className="muted">{formatDate(r.createdAt)}</time>
      </div>
      <p>{r.body}</p>
      {r.reply && reply === null && (
        <div className="reply">
          <b>Ответ компании</b>
          <p>{r.reply}</p>
        </div>
      )}
      {canReply &&
        (reply === null ? (
          <button className="link" onClick={() => setReply(r.reply)}>
            {r.reply ? "Изменить ответ" : "Ответить"}
          </button>
        ) : (
          <form
            className="form"
            onSubmit={async (e) => {
              e.preventDefault();
              if (await act.run(() => api("POST", `/reviews/${r.id}/reply`, { reply }))) setReply(null);
            }}
          >
            <textarea
              rows={3}
              maxLength={2000}
              value={reply}
              onChange={(e) => setReply(e.target.value)}
              aria-label="Ответ на отзыв"
              autoFocus
            />
            {act.error && <p className="error">{act.error}</p>}
            <div className="row">
              <button className="btn btn-small" disabled={act.busy}>
                Сохранить ответ
              </button>
              <button type="button" className="link" onClick={() => setReply(null)}>
                Отмена
              </button>
            </div>
          </form>
        ))}
    </article>
  );
}

function ReviewForm({ company, existing }: { company: Company; existing?: Review }) {
  const act = useAct();
  const [rating, setRating] = useState(existing?.rating ?? 0);
  const [body, setBody] = useState(existing?.body ?? "");
  const [saved, setSaved] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaved(await act.run(() => api("POST", `/companies/${company.id}/reviews`, { rating, body })));
  };
  return (
    <form className="card form" onSubmit={submit}>
      <h3>{existing ? "Ваш отзыв" : "Оставить отзыв"}</h3>
      <div className="star-input" role="radiogroup" aria-label="Оценка">
        {[1, 2, 3, 4, 5].map((n) => (
          <button
            type="button"
            key={n}
            role="radio"
            aria-checked={rating === n}
            aria-label={`${n} из 5`}
            className={n <= rating ? "is-on" : ""}
            onClick={() => setRating(n)}
          >
            ★
          </button>
        ))}
      </div>
      <Field label="Что делали и как всё прошло">
        <textarea rows={4} required minLength={20} maxLength={3000} value={body} onChange={(e) => setBody(e.target.value)} />
      </Field>
      {act.error && (
        <p className="error" role="alert">
          {act.error}
        </p>
      )}
      {saved && !act.busy && <p className="success">Отзыв сохранён.</p>}
      <button className="btn" disabled={act.busy || rating === 0}>
        {existing ? "Сохранить изменения" : "Опубликовать отзыв"}
      </button>
    </form>
  );
}

function RequestForm({ company, me }: { company: Company; me: User | null }) {
  const act = useAct();
  const [sent, setSent] = useState(false);
  const [form, setForm] = useState({ name: me?.name ?? "", contact: me?.email ?? "", message: "", website: "" });
  const bind = (key: keyof typeof form) => ({
    value: form[key],
    onChange: (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value }),
  });

  if (sent) {
    return (
      <div className="card form">
        <h3>Заявка отправлена</h3>
        <p>Компания «{company.name}» получит её и свяжется с вами по указанному контакту.</p>
        <button
          className="btn btn-ghost"
          onClick={() => {
            setForm({ ...form, message: "" });
            setSent(false);
          }}
        >
          Отправить ещё одну
        </button>
      </div>
    );
  }
  return (
    <form
      className="card form"
      onSubmit={async (e) => {
        e.preventDefault();
        setSent(await act.run(() => api("POST", `/companies/${company.id}/requests`, form)));
      }}
      onFocus={() => trackForm(company.id)}
    >
      <h3>Оставить заявку</h3>
      <Field label="Как к вам обращаться">
        <input required minLength={2} maxLength={80} autoComplete="name" {...bind("name")} />
      </Field>
      <Field label="Телефон или почта">
        <input required minLength={5} maxLength={120} {...bind("contact")} />
      </Field>
      <Field label="Что нужно сделать" hint="Опишите задачу своими словами — пары предложений достаточно">
        <textarea rows={5} required minLength={20} maxLength={3000} {...bind("message")} />
      </Field>
      {/* Ловушка для ботов: людям поле не видно. */}
      <input className="hp" tabIndex={-1} autoComplete="off" aria-hidden {...bind("website")} />
      {act.error && (
        <p className="error" role="alert">
          {act.error}
        </p>
      )}
      <button className="btn" disabled={act.busy}>
        {act.busy ? "Отправляем…" : "Отправить заявку"}
      </button>
    </form>
  );
}

function ClaimBox({ company, me }: { company: Company; me: User | null }) {
  const act = useAct();
  const [open, setOpen] = useState(false);
  const [sent, setSent] = useState(false);
  const [comment, setComment] = useState("");
  if (sent) return <p className="claim success">Заявка принята. Мы проверим её и откроем вам доступ к карточке.</p>;
  if (!open) {
    return (
      <p className="claim muted">
        Это ваша компания?{" "}
        {me ? (
          <button className="link" onClick={() => setOpen(true)}>
            Получить доступ к карточке
          </button>
        ) : (
          <LoginLink>Войдите, чтобы управлять карточкой</LoginLink>
        )}
      </p>
    );
  }
  return (
    <form
      className="card form"
      onSubmit={async (e) => {
        e.preventDefault();
        setSent(await act.run(() => api("POST", `/companies/${company.id}/claim`, { comment })));
      }}
    >
      <Field label="Кто вы в компании" hint="Должность и как мы можем это проверить: рабочая почта, телефон с сайта">
        <textarea rows={3} required minLength={10} maxLength={1000} value={comment} onChange={(e) => setComment(e.target.value)} />
      </Field>
      {act.error && <p className="error">{act.error}</p>}
      <button className="btn btn-small" disabled={act.busy}>
        Отправить на проверку
      </button>
    </form>
  );
}
