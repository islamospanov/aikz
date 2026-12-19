import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { lang, t } from "./i18n";

export interface User {
  id: number;
  email: string;
  name: string;
  role: "user" | "admin";
  emailVerified: boolean;
}

export interface Category {
  slug: string;
  name: string;
  intro: string;
}

export interface City {
  slug: string;
  /** Как в карточках (по-русски): по нему фильтруют. */
  name: string;
  /** На языке страницы. */
  label: string;
}

export interface Catalog {
  categories: Category[];
  cities: City[];
  faq: { q: string; a: string }[];
}

export interface Company {
  id: number;
  slug: string;
  name: string;
  tagline: string;
  description: string;
  city: string;
  website: string;
  email: string;
  phone: string;
  telegram: string;
  /** Ник в Instagram без @. */
  instagram: string;
  foundedYear: number | null;
  status: "pending" | "published" | "rejected";
  /** Причина отказа от модератора; видна только представителю и админу. */
  moderationNote: string;
  /** Есть ли правка на проверке; приходит только в кабинете. */
  draftStatus?: Draft["status"];
  claimed: boolean;
  categories: string[];
  rating: number;
  reviews: number;
  updatedAt: string;
}

/** Поля карточки, которые меняет представитель. */
export type CompanyFields = Pick<
  Company,
  | "name"
  | "tagline"
  | "description"
  | "city"
  | "website"
  | "email"
  | "phone"
  | "telegram"
  | "instagram"
  | "foundedYear"
  | "categories"
>;

/** Правка опубликованной карточки: на проверке или отклонена с причиной. */
export interface Draft {
  fields: CompanyFields;
  status: "pending" | "rejected";
  note: string;
  at: string;
}

export interface Review {
  id: number;
  companyName: string;
  companySlug: string;
  author: string;
  rating: number;
  body: string;
  verified: boolean;
  hidden: boolean;
  reply: string;
  createdAt: string;
  mine: boolean;
}

export interface ServiceRequest {
  id: number;
  companyName: string;
  companySlug: string;
  name: string;
  contact: string;
  message: string;
  createdAt: string;
}

/** Компания без почты и представителя, которой оставили заявки: ей пишут вручную. */
export interface Outreach {
  companyId: number;
  companySlug: string;
  companyName: string;
  instagram: string;
  telegram: string;
  phone: string;
  website: string;
  inviteToken: string;
  /** Все заявки компании. */
  total: number;
  /** Заявки, о которых компании ещё не сообщили. */
  fresh: number;
  since: string;
}

export interface Claim {
  id: number;
  companyName: string;
  companySlug: string;
  userName: string;
  userEmail: string;
  comment: string;
}

export interface Source {
  id: number;
  name: string;
  url: string;
  topical: boolean;
}

export interface NewsItem {
  id: number;
  source: string;
  url: string;
  title: string;
  summary: string;
  publishedAt: string;
  hidden: boolean;
}

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch("/api" + path, {
      method,
      credentials: "same-origin",
      // Сервер принимает изменения только как JSON, даже без тела.
      headers: { "X-Lang": lang, ...(method !== "GET" && { "Content-Type": "application/json" }) },
      body: method === "GET" ? undefined : JSON.stringify(body ?? {}),
    });
  } catch {
    throw new Error(t("Нет связи с сервером. Проверьте интернет и попробуйте ещё раз."));
  }
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const text: string = data?.error ?? t("Что-то сломалось, попробуйте позже");
    throw new Error(text.charAt(0).toUpperCase() + text.slice(1));
  }
  return data as T;
}

export const useMe = () => useQuery({ queryKey: ["me"], queryFn: () => api<User | null>("GET", "/me"), staleTime: 60_000 });

export const useCatalog = () =>
  useQuery({
    queryKey: ["catalog"],
    queryFn: () => api<Catalog>("GET", "/catalog"),
    staleTime: 5 * 60_000,
  });

const SITE = t("ИИ-компании Казахстана");

/** Заголовок вкладки. У публичных страниц он должен совпадать с серверным (internal/server/pages.go). */
export function useTitle(title: string | undefined) {
  useEffect(() => {
    if (!title) return;
    document.title = title;
    return () => {
      document.title = SITE;
    };
  }, [title]);
}

/** Действие, меняющее данные: после успеха все загруженные данные обновляются. */
export function useAct() {
  const qc = useQueryClient();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try {
      await fn();
      await qc.invalidateQueries();
      return true;
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      return false;
    } finally {
      setBusy(false);
    }
  };
  return { run, error, busy };
}
