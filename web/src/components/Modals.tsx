import React, { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, Check, FileText, Folder, Search, SlidersHorizontal, X } from "lucide-react";
import { ApiError, apiGet, apiPost } from "../api";
import type { EpistemicAlert, OverviewSpace, SearchHit, SearchResponse, ToastTone, ValidationIssue } from "../types";
import { docHref, spaceHref, spaClick } from "../nav";
import { findCreateTemplate } from "../plugins/registry";
import {
  INCLUDE_VALUES,
  SEARCH_OPERATORS,
  TRUST_VALUES,
  applyCompletion,
  clearOptionTokens,
  detectActiveFilter,
  formatCompletionPreview,
  parseQueryFlags,
  setTrustToken,
  toggleIncludeToken,
} from "../searchQuery";

interface SuggestItem {
  value: string;
  count: number;
}

export const CommandPalette: React.FC<{
  open: boolean;
  activeSpace: string;
  spaces: OverviewSpace[];
  onClose: () => void;
  onSelectDoc: (path: string) => void;
  onSelectSpace: (space: string) => void;
}> = ({ open, activeSpace, spaces, onClose, onSelectDoc, onSelectSpace }) => {
  const [query, setQuery] = useState("");
  const [caret, setCaret] = useState(0);
  const [scopeAll, setScopeAll] = useState(false);
  const [expandHops, setExpandHops] = useState(false);
  const [optionsOpen, setOptionsOpen] = useState(false);
  const [suggestions, setSuggestions] = useState<SuggestItem[]>([]);
  const [suggestLoading, setSuggestLoading] = useState(false);
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [alerts, setAlerts] = useState<EpistemicAlert[]>([]);
  const [loading, setLoading] = useState(false);
  const [cursor, setCursor] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const suggestScopeRef = useRef("");

  const flags = useMemo(() => parseQueryFlags(query), [query]);
  const activeOptionCount =
    (flags.includeDone ? 1 : 0) +
    (flags.includeDeprecated ? 1 : 0) +
    (flags.trust ? 1 : 0) +
    (expandHops ? 1 : 0);

  const activeFilter = useMemo(() => detectActiveFilter(query, caret), [query, caret]);

  const matchedSpaces = useMemo(() => {
    if (activeSpace && !scopeAll) return [];
    const q = query.trim().toLowerCase();
    if (!q || activeFilter) return [];
    return spaces.filter((s) => s.id.toLowerCase().includes(q)).slice(0, 5);
  }, [spaces, query, activeFilter, activeSpace, scopeAll]);

  const focusInputAt = (nextCaret: number) => {
    setCaret(nextCaret);
    setTimeout(() => {
      const el = inputRef.current;
      if (!el) return;
      el.focus();
      el.setSelectionRange(nextCaret, nextCaret);
    }, 0);
  };

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setCaret(0);
    setScopeAll(false);
    setExpandHops(false);
    setOptionsOpen(false);
    setSuggestions([]);
    setSuggestLoading(false);
    suggestScopeRef.current = "";
    setHits([]);
    setAlerts([]);
    setCursor(0);
    setTimeout(() => inputRef.current?.focus(), 10);
  }, [open]);

  useEffect(() => {
    if (!open || !activeFilter) {
      setSuggestions([]);
      setSuggestLoading(false);
      suggestScopeRef.current = "";
      return;
    }
    if (activeFilter.kind === "trust") {
      const prefix = activeFilter.prefix.trim().toLowerCase();
      const items = TRUST_VALUES.filter((v) => !prefix || v.toLowerCase().includes(prefix)).map((value) => ({ value, count: 0 }));
      setSuggestions(items);
      setSuggestLoading(false);
      setCursor(0);
      return;
    }
    if (activeFilter.kind === "include") {
      const existing = new Set((activeFilter.existingValues || []).map((v) => v.toLowerCase()));
      const prefix = activeFilter.prefix.trim().toLowerCase();
      const items = INCLUDE_VALUES.filter((v) => !existing.has(v) && (!prefix || v.includes(prefix))).map((value) => ({ value, count: 0 }));
      setSuggestions(items);
      setSuggestLoading(false);
      setCursor(0);
      return;
    }
    const scopeKey = `${activeFilter.kind}:${activeFilter.key || ""}`;
    if (suggestScopeRef.current !== scopeKey) {
      suggestScopeRef.current = scopeKey;
      setSuggestions([]);
    }
    setSuggestLoading(true);
    let cancelled = false;
    const timer = setTimeout(async () => {
      try {
        const res = await apiGet<{ items: SuggestItem[] }>("search-suggest", {
          scope: scopeAll ? "all" : activeSpace || "all",
          field: activeFilter.kind,
          key: activeFilter.key || "",
          prefix: activeFilter.prefix,
          limit: "10",
        });
        if (!cancelled) {
          const existing =
            activeFilter.kind === "meta-val"
              ? new Set((activeFilter.existingValues || []).map((v) => v.toLowerCase()))
              : null;
          const items = (res.items || []).filter((item) => !existing || !existing.has(item.value.toLowerCase()));
          setSuggestions(items);
          setCursor(0);
        }
      } catch {
        if (!cancelled) setSuggestions([]);
      } finally {
        if (!cancelled) setSuggestLoading(false);
      }
    }, 70);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [
    open,
    scopeAll,
    activeSpace,
    activeFilter?.kind,
    activeFilter?.key,
    activeFilter?.prefix,
    activeFilter?.existingValues?.join(","),
  ]);

  useEffect(() => {
    if (!open) return;
    const q = query.trim();
    if (!q || (activeFilter && (activeFilter.prefix === "" || activeFilter.unclosed))) {
      setHits([]);
      setAlerts([]);
      setLoading(false);
      return;
    }
    let cancelled = false;
    const timer = setTimeout(async () => {
      setLoading(true);
      try {
        const res = await apiGet<SearchResponse>("search", {
          q,
          scope: scopeAll ? "all" : activeSpace || "all",
          limit: "30",
          expand_hops: expandHops ? "1" : undefined,
        });
        if (!cancelled) {
          setHits(res.items || []);
          setAlerts(res.epistemic_alerts || []);
          setCursor(0);
        }
      } catch {
        if (!cancelled) {
          setHits([]);
          setAlerts([]);
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    }, 140);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [open, query, scopeAll, expandHops, activeSpace, activeFilter?.kind, activeFilter?.prefix, activeFilter?.unclosed]);

  if (!open) return null;

  const showOperators = !query.trim();
  const showSuggestions = Boolean(activeFilter && suggestions.length > 0);
  const totalCount = matchedSpaces.length + hits.length;

  const applyOperator = (token: string) => {
    setQuery(token);
    setCursor(0);
    focusInputAt(token.length);
  };

  const acceptSuggestion = (value: string) => {
    if (!activeFilter) return;
    const { nextQuery, nextCaret } = applyCompletion(query, activeFilter, value);
    setQuery(nextQuery);
    setCursor(0);
    focusInputAt(nextCaret);
  };

  const syncCaret = (el: HTMLInputElement) => {
    setCaret(el.selectionStart ?? el.value.length);
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
      return;
    }
    if (showOperators) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setCursor((c) => Math.min(c + 1, SEARCH_OPERATORS.length - 1));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setCursor((c) => Math.max(c - 1, 0));
      } else if ((e.key === "Enter" || e.key === "Tab") && SEARCH_OPERATORS[cursor]) {
        e.preventDefault();
        applyOperator(SEARCH_OPERATORS[cursor].token);
      }
      return;
    }
    if (showSuggestions) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setCursor((c) => Math.min(c + 1, suggestions.length - 1));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setCursor((c) => Math.max(c - 1, 0));
      } else if ((e.key === "Tab" || e.key === "Enter") && suggestions[cursor]) {
        e.preventDefault();
        acceptSuggestion(suggestions[cursor].value);
      }
      return;
    }
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setCursor((c) => Math.min(c + 1, Math.max(0, totalCount - 1)));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setCursor((c) => Math.max(c - 1, 0));
    } else if (e.key === "Enter" && totalCount > 0) {
      e.preventDefault();
      if (cursor < matchedSpaces.length) {
        onSelectSpace(matchedSpaces[cursor].id);
        onClose();
      } else {
        const hit = hits[cursor - matchedSpaces.length];
        if (hit) {
          onSelectDoc(hit.path);
          onClose();
        }
      }
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center pt-[12vh] px-4" onKeyDown={onKeyDown}>
      <div className="fixed inset-0 bg-black/40 backdrop-blur-[1px]" onClick={onClose} />
      <div className="relative w-full max-w-xl rounded-2xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl overflow-hidden">
        <div className="flex items-center gap-1.5 sm:gap-2 px-3 sm:px-4 py-3 border-b border-zinc-200 dark:border-zinc-800">
          <Search className="w-4 h-4 text-zinc-400 shrink-0" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              syncCaret(e.target);
            }}
            onClick={(e) => syncCaret(e.currentTarget)}
            onKeyUp={(e) => syncCaret(e.currentTarget)}
            onSelect={(e) => syncCaret(e.currentTarget)}
            placeholder="문서 검색 (type:, status:, #tag, [key:val])..."
            className="flex-1 min-w-0 bg-transparent text-sm focus:outline-none"
          />
          {activeSpace && (
            <button
              type="button"
              aria-label="검색 범위 전환"
              title={scopeAll ? "전체 워크스페이스에서 검색" : `${activeSpace}에서 검색`}
              onClick={() => setScopeAll((v) => !v)}
              className={`shrink-0 whitespace-nowrap max-w-[5.5rem] sm:max-w-[10rem] truncate text-[11px] px-2 py-1 rounded-md border ${
                scopeAll
                  ? "bg-indigo-50 border-indigo-200 text-indigo-700 dark:bg-indigo-500/15 dark:border-indigo-500/30 dark:text-indigo-300"
                  : "border-zinc-200 dark:border-zinc-700 text-zinc-500"
              }`}
            >
              {scopeAll ? "전체" : activeSpace}
            </button>
          )}
          <button
            type="button"
            aria-label="검색 옵션"
            aria-expanded={optionsOpen}
            title="검색 옵션"
            onClick={() => setOptionsOpen((v) => !v)}
            className={`relative shrink-0 p-1 rounded-md transition-colors ${
              optionsOpen || activeOptionCount > 0
                ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                : "text-zinc-400 hover:text-zinc-600 dark:hover:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800"
            }`}
          >
            <SlidersHorizontal className="w-4 h-4" />
            {activeOptionCount > 0 && (
              <span className="absolute top-0.5 right-0.5 w-1.5 h-1.5 rounded-full bg-indigo-500" />
            )}
          </button>
          <button
            type="button"
            aria-label="검색 닫기"
            onClick={onClose}
            className="shrink-0 p-1 text-zinc-400 hover:text-zinc-600"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        {optionsOpen && (
          <div
            role="region"
            aria-label="검색 옵션"
            className="px-3 sm:px-4 py-2 border-b border-zinc-200 dark:border-zinc-800 bg-zinc-50/70 dark:bg-zinc-900/60 flex flex-wrap items-center gap-1.5 text-[11px]"
          >
            {[
              { label: "done 포함", active: flags.includeDone, target: "done" as const },
              { label: "deprecated 포함", active: flags.includeDeprecated, target: "deprecated" as const },
            ].map((opt) => (
              <button
                key={opt.label}
                type="button"
                aria-pressed={opt.active}
                onClick={() => {
                  const next = toggleIncludeToken(query, opt.target);
                  setQuery(next);
                  focusInputAt(next.length);
                }}
                className={`inline-flex items-center gap-1 px-2 py-1 rounded-md border transition-colors ${
                  opt.active
                    ? "bg-indigo-50 border-indigo-200 text-indigo-700 dark:bg-indigo-500/15 dark:border-indigo-500/30 dark:text-indigo-300 font-medium"
                    : "border-zinc-200 dark:border-zinc-700 text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
                }`}
              >
                {opt.active && <Check className="w-3 h-3 shrink-0" />}
                <span>{opt.label}</span>
              </button>
            ))}
            <button
              type="button"
              aria-pressed={expandHops}
              onClick={() => setExpandHops((v) => !v)}
              className={`inline-flex items-center gap-1 px-2 py-1 rounded-md border transition-colors ${
                expandHops
                  ? "bg-indigo-50 border-indigo-200 text-indigo-700 dark:bg-indigo-500/15 dark:border-indigo-500/30 dark:text-indigo-300 font-medium"
                  : "border-zinc-200 dark:border-zinc-700 text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              }`}
            >
              {expandHops && <Check className="w-3 h-3 shrink-0" />}
              <span>1-hop 확장</span>
            </button>
            <select
              aria-label="신뢰"
              value={flags.trust}
              onChange={(e) => {
                const next = setTrustToken(query, e.target.value);
                setQuery(next);
                focusInputAt(next.length);
              }}
              className="px-2 py-1 rounded-md border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-900 text-zinc-700 dark:text-zinc-200 focus:outline-none"
            >
              <option value="">신뢰: 전체</option>
              {TRUST_VALUES.map((v) => (
                <option key={v} value={v}>
                  {v}
                </option>
              ))}
            </select>
            {activeOptionCount > 0 && (
              <button
                type="button"
                onClick={() => {
                  const next = clearOptionTokens(query);
                  setQuery(next);
                  setExpandHops(false);
                  focusInputAt(next.length);
                }}
                className="px-2 py-1 rounded-md text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200 hover:bg-zinc-200/60 dark:hover:bg-zinc-800"
              >
                초기화
              </button>
            )}
          </div>
        )}
        <div className="max-h-96 overflow-y-auto thin-scroll divide-y divide-zinc-100 dark:divide-zinc-800/70">
          {showOperators ? (
            <div className="py-1.5" role="listbox" aria-label="검색 필터">
              <div className="px-4 py-1 text-[10.5px] font-semibold text-zinc-400">검색 필터</div>
              {SEARCH_OPERATORS.map((op, idx) => (
                <button
                  key={op.token}
                  type="button"
                  role="option"
                  aria-selected={idx === cursor}
                  onMouseEnter={() => setCursor(idx)}
                  onClick={() => applyOperator(op.token)}
                  className={`w-full text-left px-4 py-2 flex items-center justify-between gap-2 text-xs transition-colors ${
                    idx === cursor ? "bg-indigo-50/80 dark:bg-indigo-500/15" : "hover:bg-zinc-50 dark:hover:bg-zinc-800/50"
                  }`}
                >
                  <span className="font-mono font-medium text-zinc-800 dark:text-zinc-100">{op.label}</span>
                  <span className="text-zinc-400">{op.description}</span>
                </button>
              ))}
            </div>
          ) : showSuggestions && activeFilter ? (
            <div className="py-1.5" role="listbox" aria-label="자동 완성">
              <div className="px-4 py-1 text-[10.5px] font-semibold text-zinc-400">자동 완성</div>
              {suggestions.map((item, idx) => (
                <button
                  key={item.value}
                  type="button"
                  role="option"
                  aria-selected={idx === cursor}
                  onMouseEnter={() => setCursor(idx)}
                  onClick={() => acceptSuggestion(item.value)}
                  className={`w-full text-left px-4 py-2 flex items-center justify-between gap-2 text-xs transition-colors ${
                    idx === cursor ? "bg-indigo-50/80 dark:bg-indigo-500/15" : "hover:bg-zinc-50 dark:hover:bg-zinc-800/50"
                  }`}
                >
                  <span className="font-mono text-zinc-800 dark:text-zinc-100 truncate">
                    {formatCompletionPreview(activeFilter, item.value)}
                  </span>
                  {item.count > 0 && (
                    <span className="text-[11px] text-zinc-400 tabular-nums shrink-0">{item.count}</span>
                  )}
                </button>
              ))}
            </div>
          ) : activeFilter?.unclosed ? (
            <div className="p-6 text-center text-xs text-zinc-400">
              {suggestLoading
                ? "불러오는 중"
                : activeFilter.kind === "meta-key"
                  ? "일치하는 속성 없음 · ]로 닫아 검색"
                  : "일치하는 값 없음 · ]로 닫아 검색"}
            </div>
          ) : loading ? (
            <div className="p-6 text-center text-xs text-zinc-400">검색 중</div>
          ) : totalCount === 0 ? (
            <div className="p-6 text-center text-xs text-zinc-400 flex flex-wrap items-center justify-center gap-2">
              <span>결과 없음</span>
              {!scopeAll && activeSpace && (
                <button type="button" onClick={() => setScopeAll(true)} className="text-indigo-600 dark:text-indigo-400 hover:underline">
                  전체에서 검색
                </button>
              )}
              {(!flags.includeDone || !flags.includeDeprecated) && (
                <button
                  type="button"
                  onClick={() => {
                    let next = query;
                    if (!parseQueryFlags(next).includeDone) next = toggleIncludeToken(next, "done");
                    if (!parseQueryFlags(next).includeDeprecated) next = toggleIncludeToken(next, "deprecated");
                    setQuery(next);
                    focusInputAt(next.length);
                    setOptionsOpen(true);
                  }}
                  className="text-indigo-600 dark:text-indigo-400 hover:underline"
                >
                  done·deprecated 포함
                </button>
              )}
            </div>
          ) : (
            <>
              {alerts.length > 0 && (
                <div className="px-4 py-2 bg-amber-50/90 dark:bg-amber-500/10 text-amber-800 dark:text-amber-200 text-xs space-y-1">
                  <div className="flex items-center gap-1.5 font-semibold">
                    <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                    <span>관계 경고 ({alerts.length})</span>
                  </div>
                  {alerts.slice(0, 3).map((a, idx) => (
                    <div key={`${a.path}-${a.target}-${idx}`} className="text-[11px] truncate">
                      [{a.type}] {a.path} → {a.target_title || a.target}
                    </div>
                  ))}
                </div>
              )}
              {matchedSpaces.map((sp, idx) => (
                <a
                  key={"ws:" + sp.id}
                  href={spaceHref(sp.id)}
                  onClick={spaClick(() => {
                    onSelectSpace(sp.id);
                    onClose();
                  })}
                  onMouseEnter={() => setCursor(idx)}
                  className={`w-full text-left px-4 py-2.5 flex items-center gap-2.5 transition-colors ${
                    idx === cursor ? "bg-indigo-50/80 dark:bg-indigo-500/15" : ""
                  }`}
                >
                  <Folder className="w-4 h-4 text-indigo-500 shrink-0" />
                  <span className="text-sm font-medium truncate flex-1">{sp.id}</span>
                  <span className="text-[10.5px] px-1.5 py-0.2 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-500 shrink-0">
                    워크스페이스
                  </span>
                </a>
              ))}
              {hits.map((hit, i) => {
                const idx = matchedSpaces.length + i;
                return (
                  <a
                    key={hit.path}
                    href={docHref(hit.path)}
                    onClick={spaClick(() => {
                      onSelectDoc(hit.path);
                      onClose();
                    })}
                    onMouseEnter={() => setCursor(idx)}
                    className={`w-full text-left px-4 py-2.5 flex items-start gap-2.5 transition-colors ${
                      idx === cursor ? "bg-indigo-50/80 dark:bg-indigo-500/15" : ""
                    }`}
                  >
                    <FileText className="w-4 h-4 text-zinc-400 shrink-0 mt-0.5" />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-medium truncate">{hit.title}</span>
                        {hit.type && (
                          <span className="text-[10.5px] px-1.5 py-0.2 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-500 shrink-0">
                            {hit.type}
                          </span>
                        )}
                        {hit.graph_expanded && (
                          <span className="text-[10px] px-1.5 py-0.2 rounded bg-indigo-50 dark:bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 shrink-0">
                            1-hop
                          </span>
                        )}
                      </div>
                      <div className="text-[11px] font-mono text-zinc-400 truncate">{hit.path}</div>
                      {hit.snippet && <div className="text-xs text-zinc-500 dark:text-zinc-400 line-clamp-1 mt-0.5">{hit.snippet}</div>}
                    </div>
                  </a>
                );
              })}
            </>
          )}
        </div>
      </div>
    </div>
  );
};

export const CreateModal: React.FC<{
  open: boolean;
  space: string;
  kind: string;
  defaultFolder?: string;
  defaultMeta?: Record<string, string>;
  onClose: () => void;
  onToast: (msg: string, tone?: ToastTone) => void;
  onCreated: (path: string, isFolder?: boolean) => void;
}> = ({ open, space, kind, defaultFolder, defaultMeta, onClose, onToast, onCreated }) => {
  const [title, setTitle] = useState("");
  const [relPath, setRelPath] = useState("");
  const [body, setBody] = useState("");
  const [extra, setExtra] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const [duplicateIssues, setDuplicateIssues] = useState<ValidationIssue[]>([]);

  const template = kind !== "doc" && kind !== "folder" ? findCreateTemplate(kind) : undefined;

  useEffect(() => {
    if (!open) return;
    setTitle("");
    setRelPath(defaultFolder ? defaultFolder.replace(/\/+$/, "") + "/" : "");
    setBody("");
    setExtra(defaultMeta ? { ...defaultMeta } : {});
    setDuplicateIssues([]);
  }, [open, kind, defaultFolder, defaultMeta]);

  if (!open) return null;

  const label = kind === "folder" ? "새 폴더" : template ? template.label : "새 문서";

  const submitCreate = async (force: boolean) => {
    setSubmitting(true);
    try {
      if (kind === "folder") {
        const res = await apiPost<{ path: string }>("folder-create", {
          space,
          path: relPath.trim(),
        });
        onCreated(res.path, true);
        onClose();
        return;
      }
      const payload = template
        ? template.buildRequest({ space, title: title.trim(), relPath: relPath.trim(), body, extra })
        : {
            space,
            path: relPath.trim(),
            type: "concept",
            title: title.trim(),
            body: body.trim(),
            by: "human",
          };
      const reqBody: Record<string, unknown> = { ...(payload as Record<string, unknown>) };
      if (force) {
        reqBody.force = true;
      }
      const res = await apiPost<{ path: string; warnings?: { message: string }[] }>("doc-create", reqBody);
      onCreated(res.path, false);
      if (res.warnings && res.warnings.length > 0) {
        onToast("생성했습니다 (경고: " + res.warnings.map((w) => w.message).join(", ") + ")");
      }
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.code === "write_blocked" && err.issues?.some((i) => i.code === "duplicate_doc")) {
        setDuplicateIssues(err.issues);
        return;
      }
      onToast(err instanceof Error ? err.message : "생성에 실패했습니다", "error");
    } finally {
      setSubmitting(false);
    }
  };

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    await submitCreate(false);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center px-4">
      <div className="fixed inset-0 bg-black/40 backdrop-blur-[1px]" onClick={onClose} />
      <form
        onSubmit={submit}
        className="relative w-full max-w-md rounded-2xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-4"
      >
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold">{label}</h2>
          <button type="button" onClick={onClose} className="p-1 text-zinc-400 hover:text-zinc-600">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="space-y-3 text-xs">
          {kind === "folder" ? (
            <div>
              <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">
                폴더 경로 (예: arch 또는 arch/backend)
              </label>
              <input
                type="text"
                required
                autoFocus
                value={relPath}
                onChange={(e) => setRelPath(e.target.value)}
                placeholder="새 폴더 이름"
                className="w-full px-3 py-2 rounded-lg font-mono bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
              />
            </div>
          ) : (
            <>
              <div>
                <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">제목</label>
                <input
                  type="text"
                  required
                  autoFocus
                  value={title}
                  onChange={(e) => {
                    setTitle(e.target.value);
                    if (duplicateIssues.length > 0) setDuplicateIssues([]);
                  }}
                  placeholder={template?.titlePlaceholder || "문서 제목"}
                  className="w-full px-3 py-2 rounded-lg bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
                />
              </div>
              <div>
                <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">
                  {template?.pathLabel || "경로 (선택 · 하위 폴더 포함 가능, 예: arch/design.md)"}
                </label>
                <input
                  type="text"
                  value={relPath}
                  onChange={(e) => setRelPath(e.target.value)}
                  placeholder={template?.pathPlaceholder || "비워 두면 제목으로 자동 생성"}
                  className="w-full px-3 py-2 rounded-lg font-mono bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
                />
              </div>
              {template?.renderExtraFields && template.renderExtraFields({ space, extra, setExtra })}
              <div>
                <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">
                  {template?.bodyLabel || "내용 (선택)"}
                </label>
                <textarea
                  rows={3}
                  value={body}
                  onChange={(e) => {
                    setBody(e.target.value);
                    if (duplicateIssues.length > 0) setDuplicateIssues([]);
                  }}
                  className="w-full px-3 py-2 rounded-lg bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
                />
              </div>
              {duplicateIssues.length > 0 && (
                <div className="rounded-lg border border-amber-300 dark:border-amber-500/40 bg-amber-50/90 dark:bg-amber-500/10 p-3 space-y-1.5 text-amber-900 dark:text-amber-200">
                  <div className="flex items-center gap-1.5 font-semibold">
                    <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                    <span>유사한 기존 문서가 있어 생성이 차단되었습니다</span>
                  </div>
                  <ul className="list-disc pl-4 space-y-0.5 text-[11px]">
                    {duplicateIssues.map((iss, idx) => (
                      <li key={`${iss.code}-${idx}`}>{iss.message}</li>
                    ))}
                  </ul>
                </div>
              )}
            </>
          )}
        </div>

        <div className="flex justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={onClose}
            className="px-3 py-1.5 rounded-lg text-xs font-medium border border-zinc-200 dark:border-zinc-700 hover:bg-zinc-100 dark:hover:bg-zinc-800"
          >
            취소
          </button>
          {duplicateIssues.length > 0 && (
            <button
              type="button"
              disabled={submitting}
              onClick={() => void submitCreate(true)}
              className="px-3.5 py-1.5 rounded-lg text-xs font-medium bg-amber-600 hover:bg-amber-700 disabled:opacity-50 text-white"
            >
              {submitting ? "생성 중..." : "그래도 생성"}
            </button>
          )}
          <button
            type="submit"
            disabled={submitting}
            className="px-3.5 py-1.5 rounded-lg text-xs font-medium bg-indigo-600 hover:bg-indigo-700 disabled:opacity-50 text-white"
          >
            {submitting ? "생성 중..." : "만들기"}
          </button>
        </div>
      </form>
    </div>
  );
};
