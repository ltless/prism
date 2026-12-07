import { cookies } from "next/headers";
import type { z } from "zod";
import { validateApiResponse } from "./apiSchemas";

/** Base URL of the Go backend. Single source — every caller imports it from here. */
export const GO_API_URL = process.env.GO_API_URL || "http://localhost:8080";

const VAULT_TOKEN_COOKIE = "vault_token";
const VAULT_TOKEN_HEADER = "X-Vault-Token";
const VAULT_TOKEN_TTL_SECONDS = 15 * 60;

interface GoFetchOptions extends Omit<RequestInit, "body"> {
  body?: unknown;
}

/** The short-lived vault-unlock token from Next's cookie store, if present. */
async function vaultTokenHeader(): Promise<Record<string, string>> {
  const ck = (await cookies()).get(VAULT_TOKEN_COOKIE)?.value;
  return ck ? { [VAULT_TOKEN_HEADER]: ck } : {};
}

/**
 * Replay Go's Set-Cookie for the vault_token into Next's response. Go mints
 * the token on PIN verify and expires it on lock / PIN disable; the browser
 * only ever sees it after this replays it from a server-action response.
 */
export async function mirrorVaultCookie(setCookie: string | null): Promise<void> {
  if (!setCookie) return;
  const first = setCookie.split(";")[0];
  const eq = first.indexOf("=");
  if (eq === -1) return;
  if (first.slice(0, eq).trim() !== VAULT_TOKEN_COOKIE) return;

  const value = first.slice(eq + 1);
  const cookieStore = await cookies();
  if (value === "") {
    cookieStore.delete(VAULT_TOKEN_COOKIE);
    return;
  }
  cookieStore.set(VAULT_TOKEN_COOKIE, value, {
    httpOnly: true,
    secure: process.env.NODE_ENV === "production",
    sameSite: "lax",
    path: "/",
    maxAge: VAULT_TOKEN_TTL_SECONDS,
  });
}

/** Auth header from Next's cookie store, plus the vault token when present. */
async function bridgeHeaders(): Promise<Record<string, string>> {
  const cookieStore = await cookies();
  const token = cookieStore.get("auth_token")?.value;
  return {
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
    ...(await vaultTokenHeader()),
  };
}

/** Unwrap a non-2xx Go response into an Error carrying Go's message. */
async function raiseGoError(res: Response): Promise<never> {
  const err = await res.json().catch(() => ({ error: res.statusText }));
  const { error, message } = err as { error?: string; message?: string };
  throw new Error(error || message || `API error: ${res.status}`);
}

/**
 * Fetch JSON from the Go API. Pass `schema` to validate the response body at
 * the boundary (F10); without it, the old `as Promise<T>` cast behavior
 * applies — see apiSchemas.ts for the incremental coverage plan.
 */
export async function goFetch<T = unknown>(
  path: string,
  options: GoFetchOptions = {},
  schema?: z.ZodType<T>,
): Promise<T> {
  return (await goFetchWithSetCookie(path, options, schema)).data;
}

/**
 * like goFetch, but also returns Go's Set-Cookie header so server actions can
 * replay HttpOnly cookies (the vault unlock token) into Next's response.
 */
export async function goFetchWithSetCookie<T = unknown>(
  path: string,
  options: GoFetchOptions = {},
  schema?: z.ZodType<T>,
): Promise<{ data: T; setCookie: string | null }> {
  // new URL(), not string concat: the Vercel service binding injects a base
  // URL that may carry a trailing slash.
  const res = await fetch(new URL(path, GO_API_URL), {
    ...options,
    headers: {
      "Content-Type": "application/json",
      ...(await bridgeHeaders()),
      ...(options.headers as Record<string, string>),
    },
    body: options.body ? JSON.stringify(options.body) : undefined,
    cache: "no-store",
  });

  if (!res.ok) await raiseGoError(res);

  const data: unknown = await res.json();
  return {
    data: schema ? validateApiResponse(path, schema, data) : (data as T),
    setCookie: res.headers.get("set-cookie"),
  };
}

/** goFetch for multipart/form-data uploads — body is a FormData, never JSON. */
export async function goFetchUpload<T = unknown>(
  path: string,
  body: FormData,
  schema?: z.ZodType<T>,
): Promise<T> {
  const res = await fetch(new URL(path, GO_API_URL), {
    method: "POST",
    // No Content-Type: the runtime sets the multipart boundary.
    headers: await bridgeHeaders(),
    body,
    cache: "no-store",
  });

  if (!res.ok) await raiseGoError(res);

  const data: unknown = await res.json();
  return schema ? validateApiResponse(path, schema, data) : (data as T);
}
