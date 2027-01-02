import { appPath } from "./base";
import type { ValidationIssue } from "./types";

let unauthorizedHandler: (() => void) | null = null;

export function setUnauthorizedHandler(fn: (() => void) | null): void {
  unauthorizedHandler = fn;
}

export function eventsUrl(): string {
  return new URL(appPath("api/events"), window.location.origin).toString();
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

function handleUnauthorized(path: string, status: number): void {
  if (status === 401 && path !== "auth/login" && path !== "auth/session") {
    unauthorizedHandler?.();
  }
}

export async function apiGet<T>(path: string, params?: Record<string, string | undefined>): Promise<T> {
  const url = new URL(appPath("api/" + path), window.location.origin);
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      if (v !== undefined && v !== "") {
        url.searchParams.set(k, v);
      }
    }
  }
  const res = await fetch(url.toString(), {
    headers: { Accept: "application/json" },
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    handleUnauthorized(path, res.status);
    throw new ApiError(res.status, data);
  }
  return data as T;
}

export async function apiPost<T>(path: string, body: Record<string, unknown> = {}): Promise<T> {
  const url = new URL(appPath("api/" + path), window.location.origin);
  const res = await fetch(url.toString(), {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-CTM": "1",
      Accept: "application/json",
    },
    body: JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    handleUnauthorized(path, res.status);
    throw new ApiError(res.status, data);
  }
  return data as T;
}
