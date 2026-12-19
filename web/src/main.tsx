import "@fontsource-variable/noto-sans-thai";
import "@fontsource-variable/onest";
import "./styles.css";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode, useEffect } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Link, NavLink, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { api, useAct, useMe } from "./api";
import { LANGS, lang, langPath, prefix, rich, t } from "./i18n";
import { Admin } from "./pages/Admin";
import { Auth, Forgot, Reset, Verify, VerifyNotice } from "./pages/Auth";
import { Cabinet } from "./pages/Cabinet";
import { CompanyForm } from "./pages/CompanyForm";
import { CompanyPage } from "./pages/CompanyPage";
import { Home } from "./pages/Home";
import { News } from "./pages/News";
import { Stats } from "./pages/Stats";
import { TrackViews } from "./track";
import { NotFound } from "./ui";

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } } });

// Сервер вкладывает в публичные страницы данные первых запросов (internal/server/pages.go):
// каталог рисуется сразу, без «Загружаем…».
for (const { key, data } of JSON.parse(document.getElementById("boot")?.textContent || "[]") as {
  key: unknown[];
  data: unknown;
}[]) {
  queryClient.setQueryDefaults(key, { staleTime: 30_000 });
  queryClient.setQueryData(key, data);
}

function Header() {
  const { data: me } = useMe();
  const act = useAct();
  const navigate = useNavigate();
  return (
    <header className="header">
      <div className="wrap header-row">
        <Link to="/" className="logo">
          <span className="logo-mark">AI</span>
          <span>
            {rich("ИИ-компании <kz>Казахстана</kz>", { kz: (s) => <span className="logo-kz">{s}</span> })}
          </span>
        </Link>
        <nav className="nav">
          <NavLink to="/" end>
            {t("Компании")}
          </NavLink>
          <NavLink to="/news">{t("Новости")}</NavLink>
          {me ? (
            <>
              <NavLink to="/cabinet">{t("Кабинет")}</NavLink>
              {me.role === "admin" && <NavLink to="/admin">{t("Модерация")}</NavLink>}
              <button
                className="link"
                onClick={() => act.run(() => api("POST", "/auth/logout")).then((ok) => ok && navigate("/"))}
              >
                {t("Выйти")}
              </button>
            </>
          ) : (
            <NavLink to="/login">{t("Войти")}</NavLink>
          )}
          <Languages />
          <Link to="/add" className="btn btn-small">
            {t("Добавить компанию")}
          </Link>
        </nav>
      </div>
      {me && !me.emailVerified && (
        <div className="wrap">
          <VerifyNotice me={me} />
        </div>
      )}
    </header>
  );
}

/** Обычные ссылки, а не Link: язык меняется вместе с адресом и перезагрузкой страницы. */
function Languages() {
  const { pathname, search } = useLocation();
  return (
    <span className="langs" role="group" aria-label={t("Язык")}>
      {LANGS.map((l) => (
        <a
          key={l.code}
          href={langPath(l.code, pathname) + search}
          hrefLang={l.code}
          lang={l.code}
          title={l.name}
          className={l.code === lang ? "active" : undefined}
          aria-current={l.code === lang ? "true" : undefined}
        >
          {l.label}
        </a>
      ))}
    </span>
  );
}

function ScrollTop() {
  const { pathname } = useLocation();
  // В фигурных скобках: scrollTo в новых браузерах возвращает Promise, а эффект не должен его возвращать.
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [pathname]);
  return null;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter basename={prefix(lang) || "/"}>
        <ScrollTop />
        <TrackViews />
        <Header />
        <main>
          <Routes>
            <Route path="/" element={<Home />} />
            <Route path="/services/:service" element={<Home />} />
            <Route path="/cities/:citySlug" element={<Home />} />
            <Route path="/news" element={<News />} />
            <Route path="/companies/:slug" element={<CompanyPage />} />
            <Route path="/companies/:slug/edit" element={<CompanyForm />} />
            <Route path="/add" element={<CompanyForm />} />
            <Route path="/login" element={<Auth />} />
            <Route path="/forgot" element={<Forgot />} />
            <Route path="/reset" element={<Reset />} />
            <Route path="/verify" element={<Verify />} />
            <Route path="/cabinet" element={<Cabinet />} />
            <Route path="/admin" element={<Admin />} />
            <Route path="/admin/stats" element={<Stats />} />
            <Route path="*" element={<NotFound />} />
          </Routes>
        </main>
        <footer className="footer">
          <div className="wrap">
            {t(
              "Каталог компаний, которые внедряют искусственный интеллект в Казахстане. Новости собираются автоматически, резюме пишет ИИ — подробности по ссылке на источник.",
            )}
          </div>
        </footer>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
);
