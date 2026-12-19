import { useQuery } from "@tanstack/react-query";
import { type FormEvent, useEffect, useState } from "react";
import { Navigate, useNavigate, useParams } from "react-router-dom";
import { api, type Company, type Draft, useAct, useCatalog, useMe } from "../api";
import { Failure, Field, Loading } from "../ui";
import { loginLink } from "./Auth";

const empty = {
  name: "",
  tagline: "",
  description: "",
  city: "",
  website: "",
  email: "",
  phone: "",
  telegram: "",
  instagram: "",
  foundedYear: "",
  categories: [] as string[],
};

/** Новая компания (/add) или правка существующей (/companies/:slug/edit). */
export function CompanyForm() {
  const { slug } = useParams();
  const me = useMe();
  const catalog = useCatalog();
  const navigate = useNavigate();
  const act = useAct();
  const [form, setForm] = useState(empty);
  const existing = useQuery({
    queryKey: ["company", slug],
    queryFn: () => api<{ company: Company; canManage: boolean; draft: Draft | null }>("GET", `/companies/${slug}`),
    enabled: Boolean(slug),
  });
  const company = existing.data?.company;
  const draft = existing.data?.draft;
  useEffect(() => {
    // Если правка уже на проверке или отклонена, продолжаем с неё, а не с версии из каталога.
    const fields = draft?.fields ?? company;
    if (fields) setForm({ ...empty, ...fields, foundedYear: fields.foundedYear?.toString() ?? "" });
  }, [company?.id]);

  if (me.isPending || (slug && existing.isPending)) return <Loading />;
  if (!me.data) return <Navigate to={loginLink(slug ? `/companies/${slug}/edit` : "/add")} replace />;
  if (existing.isError) return <Failure error={existing.error} />;
  if (slug && !existing.data?.canManage) return <Failure error={new Error("Это не ваша компания")} />;

  const bind = (key: Exclude<keyof typeof empty, "categories">) => ({
    value: form[key],
    onChange: (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value }),
  });
  const toggle = (cat: string) =>
    setForm({
      ...form,
      categories: form.categories.includes(cat) ? form.categories.filter((c) => c !== cat) : [...form.categories, cat],
    });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const body = {
      name: form.name,
      tagline: form.tagline,
      description: form.description,
      city: form.city,
      website: form.website,
      email: form.email,
      phone: form.phone,
      telegram: form.telegram,
      instagram: form.instagram,
      foundedYear: form.foundedYear ? Number(form.foundedYear) : null,
      categories: form.categories,
    };
    let saved: Company | undefined;
    const ok = await act.run(async () => {
      saved = await api<Company>(company ? "PUT" : "POST", company ? `/companies/${company.id}` : "/companies", body);
    });
    if (ok && saved) navigate(`/companies/${saved.slug}`);
  };

  const admin = me.data.role === "admin";
  const moderated = company?.status === "published" && !admin;
  if (!company && !me.data.emailVerified && !admin) {
    return (
      <div className="wrap narrow page">
        <h1>Добавить компанию</h1>
        <p className="lead">Подать компанию можно после подтверждения почты: на неё придёт решение модератора.</p>
      </div>
    );
  }
  return (
    <div className="wrap narrow page">
      <h1>{company ? "Редактировать карточку" : "Добавить компанию"}</h1>
      {moderated && (
        <p className="lead">
          Изменения появятся в каталоге после проверки модератором — о решении напишем на почту. До этого в каталоге
          останется текущая версия.
        </p>
      )}
      {moderated && draft?.status === "rejected" && (
        <p className="notice">
          Прошлые изменения не прошли проверку.{draft.note && <> Причина: {draft.note}</>}
        </p>
      )}
      {!company && (
        <p className="lead">
          {admin
            ? "Карточка появится в каталоге сразу, без представителя."
            : "Размещение бесплатное. Модератор проверит карточку и опубликует её — о решении напишем на почту. Заявки клиентов будут приходить вам на почту и в кабинет."}
        </p>
      )}
      <form className="card form" onSubmit={submit}>
        <Field label="Название">
          <input required minLength={2} maxLength={100} {...bind("name")} />
        </Field>
        <Field label="Коротко о компании" hint="Одна фраза для списка: что делаете и для кого. До 160 символов">
          <input required minLength={10} maxLength={160} {...bind("tagline")} />
        </Field>
        <fieldset className="field">
          <legend className="field-label">Услуги</legend>
          <div className="chips">
            {catalog.data?.categories.map((c) => (
              <button
                type="button"
                key={c.slug}
                aria-pressed={form.categories.includes(c.slug)}
                className={form.categories.includes(c.slug) ? "chip is-on" : "chip"}
                onClick={() => toggle(c.slug)}
              >
                {c.name}
              </button>
            ))}
          </div>
        </fieldset>
        <Field label="Описание" hint="Какие задачи решаете, с кем работали, чем отличаетесь">
          <textarea rows={8} required minLength={30} maxLength={5000} {...bind("description")} />
        </Field>
        <div className="cols">
          <Field label="Город">
            <input required minLength={2} maxLength={60} list="cities" {...bind("city")} />
            <datalist id="cities">
              {catalog.data?.cities.map((c) => (
                <option key={c.slug} value={c.name} />
              ))}
            </datalist>
          </Field>
          <Field label="Год основания">
            <input type="number" min={1950} max={new Date().getFullYear()} {...bind("foundedYear")} />
          </Field>
        </div>
        <h3>Контакты</h3>
        <p className="field-hint">Нужен хотя бы один. На почту будут приходить заявки из каталога.</p>
        <div className="cols">
          <Field label="Сайт">
            <input maxLength={200} placeholder="example.kz" {...bind("website")} />
          </Field>
          <Field label="Почта для заявок">
            <input type="email" maxLength={200} {...bind("email")} />
          </Field>
          <Field label="Телефон">
            <input type="tel" maxLength={40} {...bind("phone")} />
          </Field>
          <Field label="Telegram">
            <input maxLength={60} placeholder="@company" {...bind("telegram")} />
          </Field>
          <Field label="Instagram">
            <input maxLength={200} placeholder="@company или ссылка на профиль" {...bind("instagram")} />
          </Field>
        </div>
        {act.error && (
          <p className="error" role="alert">
            {act.error}
          </p>
        )}
        <button className="btn" disabled={act.busy}>
          {company && !moderated ? "Сохранить" : admin ? "Опубликовать" : "Отправить на проверку"}
        </button>
      </form>
    </div>
  );
}
