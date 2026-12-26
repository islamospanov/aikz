import { type FormEvent, useEffect, useRef, useState } from "react";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router-dom";
import { api, type User, useAct, useMe } from "../api";
import { rich, t } from "../i18n";
import { Field } from "../ui";

/** Where to return after sign-in. Own paths only: another site in next is not accepted. */
function useNext() {
  const next = useSearchParams()[0].get("next") ?? "/";
  return next.startsWith("/") && !next.startsWith("//") ? next : "/";
}

export const loginLink = (path: string) => "/login?next=" + encodeURIComponent(path);

export function Auth() {
  const { data: me } = useMe();
  const next = useNext();
  const navigate = useNavigate();
  const act = useAct();
  const [isNew, setIsNew] = useState(false);
  const [form, setForm] = useState({ email: "", name: "", password: "" });
  const bind = (key: keyof typeof form) => ({
    value: form[key],
    onChange: (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value }),
  });

  if (me) return <Navigate to={next} replace />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const ok = await act.run(() =>
      isNew
        ? api("POST", "/auth/register", form)
        : api("POST", "/auth/login", { email: form.email, password: form.password }),
    );
    if (ok) navigate(next, { replace: true });
  };

  return (
    <div className="wrap tiny page">
      <h1>{isNew ? t("Регистрация") : t("Вход")}</h1>
      <form className="card form" onSubmit={submit}>
        <Field label={t("Почта")}>
          <input type="email" autoComplete="email" required {...bind("email")} />
        </Field>
        {isNew && (
          <Field label={t("Имя")} hint={t("Его увидят рядом с вашими отзывами")}>
            <input autoComplete="name" required minLength={2} maxLength={60} {...bind("name")} />
          </Field>
        )}
        <Field label={t("Пароль")} hint={isNew ? t("Не короче 8 символов") : undefined}>
          <input
            type="password"
            autoComplete={isNew ? "new-password" : "current-password"}
            required
            minLength={isNew ? 8 : 1}
            {...bind("password")}
          />
        </Field>
        {act.error && (
          <p className="error" role="alert">
            {act.error}
          </p>
        )}
        <button className="btn" disabled={act.busy}>
          {isNew ? t("Зарегистрироваться") : t("Войти")}
        </button>
        {!isNew && (
          <p className="center">
            <Link to="/forgot">{t("Забыли пароль?")}</Link>
          </p>
        )}
      </form>
      <p className="center">
        {isNew ? t("Уже есть аккаунт?") : t("Ещё нет аккаунта?")}{" "}
        <button className="link" onClick={() => setIsNew(!isNew)}>
          {isNew ? t("Войти") : t("Зарегистрироваться")}
        </button>
      </p>
    </div>
  );
}

/** Request an email with a password reset link. */
export function Forgot() {
  const act = useAct();
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (await act.run(() => api("POST", "/auth/forgot", { email }))) setSent(true);
  };

  return (
    <div className="wrap tiny page">
      <h1>{t("Сброс пароля")}</h1>
      {sent ? (
        <div className="card form">
          <p className="success" role="status">
            {t("Если аккаунт с почтой {email} есть, мы отправили на неё ссылку для сброса пароля. Ссылка действует час.", { email })}
          </p>
          <p className="muted">{t("Письма нет несколько минут — проверьте папку «Спам».")}</p>
        </div>
      ) : (
        <form className="card form" onSubmit={submit}>
          <Field label={t("Почта")} hint={t("Пришлём ссылку, по которой можно задать новый пароль")}>
            <input type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
          </Field>
          {act.error && (
            <p className="error" role="alert">
              {act.error}
            </p>
          )}
          <button className="btn" disabled={act.busy}>
            {t("Отправить ссылку")}
          </button>
        </form>
      )}
      <p className="center">
        <Link to="/login">{t("Вернуться ко входу")}</Link>
      </p>
    </div>
  );
}

/** Token from a URL like /path#token: read once and removed so it doesn't stay in the history. */
function useHashToken() {
  const [token] = useState(() => window.location.hash.slice(1));
  useEffect(() => {
    if (window.location.hash) window.history.replaceState(null, "", window.location.pathname);
  }, []);
  return token;
}

/** A reminder to verify the email, with a resend button. */
export function VerifyNotice({ me }: { me: User }) {
  const act = useAct();
  const [sent, setSent] = useState(false);
  return (
    <p className="notice" role="status">
      {t(
        "Подтвердите почту {email}: мы отправили ссылку в письме. Без этого нельзя добавить компанию, получить доступ к карточке и оставить отзыв.",
        { email: me.email },
      )}{" "}
      {sent ? (
        <span className="success">{t("Письмо отправлено. Не пришло — проверьте папку «Спам».")}</span>
      ) : (
        <button
          className="link"
          disabled={act.busy}
          onClick={async () => setSent(await act.run(() => api("POST", "/auth/verify/resend")))}
        >
          {t("Отправить письмо ещё раз")}
        </button>
      )}
      {act.error && <span className="error"> {act.error}</span>}
    </p>
  );
}

/** Email verification by the link from the message: /verify#token. */
export function Verify() {
  const { data: me } = useMe();
  const act = useAct();
  const token = useHashToken();
  const [done, setDone] = useState(false);
  // The link is single-use: a second request (StrictMode runs effects twice) would return an error.
  const sent = useRef(false);
  useEffect(() => {
    if (!token || sent.current) return;
    sent.current = true;
    act.run(() => api("POST", "/auth/verify", { token })).then(setDone);
  }, [token]);

  return (
    <div className="wrap tiny page">
      <h1>{t("Подтверждение почты")}</h1>
      {!token ? (
        <p>{t("Откройте ссылку из письма целиком.")}</p>
      ) : done ? (
        <p className="success" role="status">
          {rich("Почта подтверждена. <a>Перейти в каталог</a> или <b>добавить компанию</b>.", {
            a: (s) => <Link to="/">{s}</Link>,
            b: (s) => <Link to="/add">{s}</Link>,
          })}
        </p>
      ) : act.error ? (
        <>
          <p className="error" role="alert">
            {act.error}
          </p>
          {me && !me.emailVerified && <VerifyNotice me={me} />}
        </>
      ) : (
        <p className="muted">{t("Проверяем ссылку…")}</p>
      )}
    </div>
  );
}

/** New password by the link from the email: /reset#token. */
export function Reset() {
  const navigate = useNavigate();
  const act = useAct();
  const token = useHashToken();
  const [password, setPassword] = useState("");

  if (!token) {
    return (
      <div className="wrap tiny page">
        <h1>{t("Ссылка неполная")}</h1>
        <p>
          {rich("Откройте ссылку из письма целиком или <a>запросите новую</a>.", {
            a: (s) => <Link to="/forgot">{s}</Link>,
          })}
        </p>
      </div>
    );
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (await act.run(() => api("POST", "/auth/reset", { token, password }))) navigate("/", { replace: true });
  };

  return (
    <div className="wrap tiny page">
      <h1>{t("Новый пароль")}</h1>
      <form className="card form" onSubmit={submit}>
        <Field label={t("Новый пароль")} hint={t("Не короче 8 символов. После смены все другие входы в аккаунт завершатся")}>
          <input
            type="password"
            autoComplete="new-password"
            required
            minLength={8}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        {act.error && (
          <p className="error" role="alert">
            {act.error} <Link to="/forgot">{t("Запросить новую ссылку")}</Link>
          </p>
        )}
        <button className="btn" disabled={act.busy}>
          {t("Сохранить и войти")}
        </button>
      </form>
    </div>
  );
}
