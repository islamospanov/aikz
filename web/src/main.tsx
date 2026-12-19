import "@fontsource-variable/onest";
import "./styles.css";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode, useEffect } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Link, NavLink, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { api, useAct, useMe } from "./api";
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
            ИИ-компании <span className="logo-kz">Казахстана</span>
          </span>
        </Link>
        <nav className="nav">
          <NavLink to="/" end>
            Компании
          </NavLink>
          <NavLink to="/news">Новости</NavLink>
          {me ? (
            <>
              <NavLink to="/cabinet">Кабинет</NavLink>
              {me.role === "admin" && <NavLink to="/admin">Модерация</NavLink>}
              <button
                className="link"
                onClick={() => act.run(() => api("POST", "/auth/logout")).then((ok) => ok && navigate("/"))}
              >
                Выйти
              </button>
            </>
          ) : (
            <NavLink to="/login">Войти</NavLink>
          )}
          <Link to="/add" className="btn btn-small">
            Добавить компанию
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
      <BrowserRouter>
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
            Каталог компаний, которые внедряют искусственный интеллект в Казахстане. Новости собираются автоматически,
            резюме пишет ИИ — подробности по ссылке на источник.
          </div>
        </footer>
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
);
