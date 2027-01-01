import { appPath } from "./base";
import type { ValidationIssue } from "./types";

let activeHost = "";
let defaultHost = "local";

export function getActiveHost(): string {
  return activeHost;
}

export function setActiveHost(host?: string): void {
  activeHost = (host || "").trim();
}

export function getDefaultHost(): string {
  return defaultHost || "local";
}

export function setDefaultHost(host?: string): void {
  const trimmed = (host || "").trim();
  defaultHost = trimmed || "local";
}

export function eventsUrl(host?: string): string {
  const target = (host ?? activeHost).trim();
  const url = new URL(appPath("api/events"), window.location.origin);
  if (target) {
    url.searchParams.set("host", target);
  }
  return url.toString();
}

export class ApiError extends Error {
  status: number;
  code: string;
  conflicts?: string[];
  issues?: ValidationIssue[];

  constructor(status: number, payload: Record<string, unknown>) {
    super(typeof payload.error === "string" ? payload.error : "요청에 실패했습니다");
    this.status = status;
    this.code = typeof payload.code === "string" ? payload.code : "failed";
    if (Array.isArray(payload.conflicts)) {
      this.conflicts = payload.conflicts.map(String);
    }
    if (Array.isArray(payload.issues)) {
      this.issues = payload.issues as ValidationIssue[];
    }
  }
}

export async function apiGet<T>(path: string, params?: Record<string, string | undefined>): Promise<T> {
  const url = new URL(appPath("api/" + path), window.location.origin);
  const targetHost = (params?.host ?? activeHost).trim();
  if (targetHost) {
    url.searchParams.set("host", targetHost);
  }
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      if (k === "host") continue;
      if (v !== undefined && v !== "") {
        url.searchParams.set(k, v);
      }
    }
  }
  const headers: Record<string, string> = { Accept: "application/json" };
  if (targetHost) {
    headers["X-CTM-Host"] = targetHost;
  }
  const res = await fetch(url.toString(), { headers });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(res.status, data);
  }
  return data as T;
}

export async function apiPost<T>(
  path: string,
  body: Record<string, unknown>,
  opts?: { host?: string },
): Promise<T> {
  const url = new URL(appPath("api/" + path), window.location.origin);
  const targetHost = (opts?.host ?? activeHost).trim();
  if (targetHost) {
    url.searchParams.set("host", targetHost);
  }
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    "X-CTM": "1",
    Accept: "application/json",
  };
  if (targetHost) {
    headers["X-CTM-Host"] = targetHost;
  }
  const res = await fetch(url.toString(), {
    method: "POST",
    headers,
    body: JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(res.status, data);
  }
  return data as T;
}
