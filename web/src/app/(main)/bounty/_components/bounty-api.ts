import { apiFetch, errorMessage } from "@/lib/api-fetch";

export async function bountyApi<T = unknown>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {};
  if (init?.body) headers["Content-Type"] = "application/json";
  const res = await apiFetch(path, {
    ...init,
    headers: { ...headers, ...((init?.headers as Record<string, string> | undefined) ?? {}) },
  });
  if (!res.ok) throw new Error(await errorMessage(res, `HTTP ${res.status}`));
  const text = await res.text();
  return (text ? JSON.parse(text) : {}) as T;
}

export function bountyErr(e: unknown): string {
  return (e as Error)?.message ?? String(e);
}

export function fmtBountyTime(v?: string | null): string {
  if (!v) return "never";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return String(v);
  return d.toLocaleString();
}

export function fmtUSD(v?: number | null): string {
  return `$${(v ?? 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}
