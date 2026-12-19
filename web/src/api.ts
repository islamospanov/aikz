import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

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
  name: string;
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
      headers: method === "GET" ? undefined : { "Content-Type": "application/json" },
      body: method === "GET" ? undefined : JSON.stringify(body ?? {}),
    });
  } catch {
    throw new Error("Нет связи с сервером. Проверьте интернет и попробуйте ещё раз.");
  }
  const data = await res.json().catch(() => null);
  if (!res.ok) {
    const text: string = data?.error ?? "Что-то сломалось, попробуйте позже";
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

const SITE = "ИИ-компании Казахстана";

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

const dateFmt = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long", year: "numeric" });
export const formatDate = (iso: string) => dateFmt.format(new Date(iso));

const rel = new Intl.RelativeTimeFormat("ru-RU", { numeric: "auto" });
export function timeAgo(iso: string) {
  const min = Math.round((Date.now() - new Date(iso).getTime()) / 60_000);
  if (min < 60) return rel.format(-Math.max(min, 1), "minute");
  if (min < 24 * 60) return rel.format(-Math.round(min / 60), "hour");
  if (min < 7 * 24 * 60) return rel.format(-Math.round(min / 1440), "day");
  return formatDate(iso);
}

export function plural(n: number, one: string, few: string, many: string) {
  const d = n % 10;
  const h = n % 100;
  if (d === 1 && h !== 11) return `${n} ${one}`;
  if (d >= 2 && d <= 4 && (h < 12 || h > 14)) return `${n} ${few}`;
  return `${n} ${many}`;
}
