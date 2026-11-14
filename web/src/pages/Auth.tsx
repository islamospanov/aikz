import { type FormEvent, useState } from "react";
import { Navigate, useNavigate, useSearchParams } from "react-router-dom";
import { api, useAct, useMe } from "../api";
import { Field } from "../ui";

/** Куда вернуть после входа. Только свои адреса: чужой сайт в next не пройдёт. */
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
      <h1>{isNew ? "Регистрация" : "Вход"}</h1>
      <form className="card form" onSubmit={submit}>
        <Field label="Почта">
          <input type="email" autoComplete="email" required {...bind("email")} />
        </Field>
        {isNew && (
          <Field label="Имя" hint="Его увидят рядом с вашими отзывами">
            <input autoComplete="name" required minLength={2} maxLength={60} {...bind("name")} />
          </Field>
        )}
        <Field label="Пароль" hint={isNew ? "Не короче 8 символов" : undefined}>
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
          {isNew ? "Зарегистрироваться" : "Войти"}
        </button>
      </form>
      <p className="center">
        {isNew ? "Уже есть аккаунт?" : "Ещё нет аккаунта?"}{" "}
        <button className="link" onClick={() => setIsNew(!isNew)}>
          {isNew ? "Войти" : "Зарегистрироваться"}
        </button>
      </p>
    </div>
  );
}
