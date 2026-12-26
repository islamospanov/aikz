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
  /** As in profiles (in Russian): used for filtering. */
  name: string;
  /** In the page language. */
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
  /** Language of tagline and description, if already detected. */
  textLang?: string;
  /** Machine translation into the page language. The original is in the fields themselves: the form edits them. */
  translation?: { tagline: string; description: string };
  city: string;
  website: string;
  email: string;
  phone: string;
  telegram: string;
  /** Instagram handle without @. */
  instagram: string;
  status: "pending" | "published" | "rejected";
  /** The moderator's rejection reason; only the representative and administrators see it. */
  moderationNote: string;
  /** Whether an edit is under review; sent only in the dashboard. */
  draftStatus?: Draft["status"];
  claimed: boolean;
  categories: string[];
  rating: number;
  reviews: number;
  updatedAt: string;
}

/** Profile fields a representative can change. */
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
  | "categories"
>;

/** An edit of a published profile: under review or rejected with a reason. */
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

/** A company without an email and a representative that has received requests: it is messaged by hand. */
export interface Outreach {
  companyId: number;
  companySlug: string;
  companyName: string;
  instagram: string;
  telegram: string;
  phone: string;
  website: string;
  inviteToken: string;
  /** All requests to the company. */
  total: number;
  /** Requests the company hasn't been told about yet. */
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

export async function api<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch("/api" + path, {
      method,
      credentials: "same-origin",
      // The server accepts changes only as JSON, even without a body.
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

/** Tab title. On public pages it must match the server's (internal/server/pages.go). */
export function useTitle(title: string | undefined) {
  useEffect(() => {
    if (!title) return;
    document.title = title;
    return () => {
      document.title = SITE;
    };
  }, [title]);
}

/** An action that changes data: all loaded data is refreshed on success. */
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
