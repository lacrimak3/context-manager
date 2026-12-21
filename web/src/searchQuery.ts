export interface SearchOperatorDef {
  token: string;
  label: string;
  description: string;
}

export const SEARCH_OPERATORS: SearchOperatorDef[] = [
  { token: "type:", label: "type:", description: "문서 종류" },
  { token: "status:", label: "status:", description: "문서 상태" },
  { token: "#", label: "#", description: "태그" },
  { token: "trust:", label: "trust:", description: "신뢰 등급" },
  { token: "[", label: "[key:val]", description: "프론트매터 속성" },
  { token: "include:", label: "include:", description: "done·deprecated 포함" },
];

export const TRUST_VALUES = [
  "human-reviewed",
  "machine-confirmed",
  "verified",
  "unverified",
  "demoted",
  "stale",
];

export const INCLUDE_VALUES = ["done", "deprecated"];

export interface QueryFlags {
  includeDone: boolean;
  includeDeprecated: boolean;
  trust: string;
}

interface QuerySpan {
  raw: string;
  start: number;
  end: number;
  quoted: boolean;
}

function scanSpans(query: string): QuerySpan[] {
  const spans: QuerySpan[] = [];
  let i = 0;
  const n = query.length;
  while (i < n) {
    while (i < n && /\s/.test(query[i])) i++;
    if (i >= n) break;
    const start = i;
    if (query[i] === '"') {
      i++;
      while (i < n) {
        if (query[i] === "\\" && i + 1 < n && query[i + 1] === '"') {
          i += 2;
          continue;
        }
        if (query[i] === '"') {
          i++;
          break;
        }
        i++;
      }
      spans.push({ raw: query.slice(start, i), start, end: i, quoted: true });
      continue;
    }
    if (query[i] === "[") {
      i++;
      let inQuote = false;
      while (i < n) {
        const ch = query[i];
        if (inQuote) {
          if (ch === "\\" && i + 1 < n && query[i + 1] === '"') {
            i += 2;
            continue;
          }
          if (ch === '"') inQuote = false;
          i++;
          continue;
        }
        if (ch === '"') {
          inQuote = true;
          i++;
          continue;
        }
        if (ch === "]") {
          i++;
          break;
        }
        if (/\s/.test(ch)) break;
        i++;
      }
      spans.push({ raw: query.slice(start, i), start, end: i, quoted: false });
      continue;
    }
    while (i < n && !/\s/.test(query[i])) i++;
    spans.push({ raw: query.slice(start, i), start, end: i, quoted: false });
  }
  return spans;
}

function joinTokens(tokens: string[]): string {
  return tokens.filter((t) => t.length > 0).join(" ");
}

export function parseQueryFlags(query: string): QueryFlags {
  let includeDone = false;
  let includeDeprecated = false;
  let trust = "";
  for (const span of scanSpans(query)) {
    if (span.quoted) continue;
    const lower = span.raw.toLowerCase();
    if (lower.startsWith("include:")) {
      const vals = span.raw
        .slice(8)
        .split(",")
        .map((v) => v.trim().toLowerCase())
        .filter(Boolean);
      if (vals.includes("done")) includeDone = true;
      if (vals.includes("deprecated")) includeDeprecated = true;
    } else if (lower.startsWith("trust:")) {
      const val = span.raw.slice(6).trim();
      if (val) trust = val;
    }
  }
  return { includeDone, includeDeprecated, trust };
}

export function toggleIncludeToken(query: string, target: "done" | "deprecated"): string {
  const spans = scanSpans(query);
  const trailingSpace = /\s$/.test(query);
  const next: string[] = [];
  let found = false;

  for (const span of spans) {
    if (!span.quoted && span.raw.toLowerCase().startsWith("include:")) {
      const vals = span.raw
        .slice(8)
        .split(",")
        .map((v) => v.trim())
        .filter(Boolean);
      const hasTarget = vals.some((v) => v.toLowerCase() === target);
      if (hasTarget) {
        found = true;
        const kept = vals.filter((v) => v.toLowerCase() !== target);
        if (kept.length > 0) {
          next.push(`include:${kept.join(",")}`);
        }
        continue;
      }
    }
    next.push(span.raw);
  }

  if (!found) {
    next.push(`include:${target}`);
  }
  const joined = joinTokens(next);
  if (!joined) return "";
  return trailingSpace ? `${joined} ` : joined;
}

export function setTrustToken(query: string, value: string): string {
  const spans = scanSpans(query);
  const trailingSpace = /\s$/.test(query);
  const next: string[] = [];
  for (const span of spans) {
    if (!span.quoted && span.raw.toLowerCase().startsWith("trust:")) {
      continue;
    }
    next.push(span.raw);
  }
  const trimmed = value.trim();
  if (trimmed) {
    next.push(`trust:${trimmed}`);
  }
  const joined = joinTokens(next);
  if (!joined) return "";
  return trailingSpace ? `${joined} ` : joined;
}

export function clearOptionTokens(query: string): string {
  const spans = scanSpans(query);
  const next: string[] = [];
  for (const span of spans) {
    const lower = span.raw.toLowerCase();
    if (!span.quoted && (lower.startsWith("include:") || lower.startsWith("trust:"))) {
      continue;
    }
    next.push(span.raw);
  }
  return joinTokens(next);
}

export interface ActiveFilter {
  kind: "type" | "status" | "tag" | "trust" | "include" | "meta-key" | "meta-val";
  key?: string;
  prefix: string;
  hash?: boolean;
  existingValues?: string[];
  unclosed?: boolean;
  tokenStart: number;
  tokenEnd: number;
}

export function detectActiveFilter(query: string, caret: number): ActiveFilter | null {
  const pos = Math.max(0, Math.min(caret, query.length));
  const span = scanSpans(query).find((s) => !s.quoted && s.start <= pos && pos <= s.end);
  if (!span) return null;
  const raw = span.raw;
  const lower = raw.toLowerCase();
  if (raw.startsWith("#")) {
    return { kind: "tag", prefix: raw.slice(1), hash: true, tokenStart: span.start, tokenEnd: span.end };
  }
  if (lower.startsWith("type:")) {
    return { kind: "type", prefix: raw.slice(5), tokenStart: span.start, tokenEnd: span.end };
  }
  if (lower.startsWith("status:")) {
    return { kind: "status", prefix: raw.slice(7), tokenStart: span.start, tokenEnd: span.end };
  }
  if (lower.startsWith("tag:")) {
    return { kind: "tag", prefix: raw.slice(4), hash: false, tokenStart: span.start, tokenEnd: span.end };
  }
  if (lower.startsWith("trust:")) {
    return { kind: "trust", prefix: raw.slice(6), tokenStart: span.start, tokenEnd: span.end };
  }
  if (lower.startsWith("include:")) {
    const parts = raw.slice(8).split(",");
    const prefix = parts[parts.length - 1] ?? "";
    const existingValues = parts
      .slice(0, -1)
      .map((p) => p.trim())
      .filter(Boolean);
    return { kind: "include", prefix, existingValues, tokenStart: span.start, tokenEnd: span.end };
  }
  if (raw.startsWith("[")) {
    const closed = raw.length >= 2 && raw.endsWith("]");
    if (closed && pos === span.end) return null;
    const inner = closed ? raw.slice(1, -1) : raw.slice(1);
    const colonIdx = inner.indexOf(":");
    if (colonIdx >= 0) {
      const key = inner.slice(0, colonIdx).trim();
      if (!key) return null;
      const parts = inner.slice(colonIdx + 1).split(",");
      const prefix = parts[parts.length - 1] ?? "";
      const existingValues = parts
        .slice(0, -1)
        .map((p) => p.trim())
        .filter(Boolean);
      return {
        kind: "meta-val",
        key,
        prefix,
        existingValues,
        unclosed: !closed,
        tokenStart: span.start,
        tokenEnd: span.end,
      };
    }
    return { kind: "meta-key", prefix: inner, unclosed: !closed, tokenStart: span.start, tokenEnd: span.end };
  }
  return null;
}

export function formatCompletionPreview(filter: ActiveFilter, value: string): string {
  switch (filter.kind) {
    case "type":
      return `type:${value}`;
    case "status":
      return `status:${value}`;
    case "tag":
      return `${filter.hash ? "#" : "tag:"}${value}`;
    case "trust":
      return `trust:${value}`;
    case "include":
      return `include:${[...(filter.existingValues || []), value].join(",")}`;
    case "meta-key":
      return `[${value}:`;
    case "meta-val": {
      const formatted = /\s/.test(value) ? `"${value.replace(/"/g, '\\"')}"` : value;
      return `[${filter.key}:${[...(filter.existingValues || []), formatted].join(",")}]`;
    }
  }
}

export function applyCompletion(
  query: string,
  filter: ActiveFilter,
  value: string,
): { nextQuery: string; nextCaret: number } {
  const preview = formatCompletionPreview(filter, value);
  const replacement = filter.kind === "meta-key" ? preview : `${preview} `;
  const before = query.slice(0, filter.tokenStart);
  const after = query.slice(filter.tokenEnd).replace(/^\s*/, "");
  const sep = after && !replacement.endsWith(" ") ? " " : "";
  const nextQuery = before + replacement + sep + after;
  return { nextQuery, nextCaret: filter.tokenStart + replacement.length };
}
