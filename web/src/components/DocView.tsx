import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { marked } from "marked";
import {
  Archive,
  Check,
  ChevronDown,
  ChevronUp,
  Columns2,
  Copy,
  MoreHorizontal,
  RotateCcw,
  Save,
  ShieldCheck,
  Trash2,
} from "lucide-react";
import { ApiError, apiGet, apiPost } from "../api";
import { normalizeDocDetail, type CommitEntry, type DocDetail, type DocTab, type RawDocDetail, type ToastTone } from "../types";
import { DiffView } from "./DiffView";
import { docHref, isPlainLeftClick, spaClick } from "../nav";
import { useMermaid } from "../mermaid";
import { matchPlugins } from "../plugins/registry";
import type { PluginDocContext, PluginHostActions } from "../plugins/types";

interface DocViewProps {
  path: string;
  tab: DocTab;
  refreshTick: number;
  host: PluginHostActions;
  onSelectTab: (tab: DocTab) => void;
  onSelectDoc: (path: string) => void;
  onRefreshTree: () => void;
  onDeleted: () => void;
  onToast: (msg: string, tone?: ToastTone) => void;
}

function resolveRelativeLink(currentPath: string, href: string): string | null {
  if (!href || href.startsWith("#") || /^[a-z]+:/i.test(href)) return null;
  let clean = href.split("#")[0].split("?")[0];
  if (!clean) return null;
  try {
    clean = decodeURIComponent(clean);
  } catch {}
  if (clean.startsWith("/")) {
    if (clean.startsWith("//")) return null;
    const trimmed = clean.replace(/^\/+/, "");
    if (trimmed.startsWith("knowledge/")) {
      return trimmed;
    }
    return "knowledge/" + trimmed;
  }
  const parts = currentPath.split("/").slice(0, -1);
  for (const seg of clean.split("/")) {
    if (!seg || seg === ".") continue;
    if (seg === "..") parts.pop();
    else parts.push(seg);
  }
  return parts.join("/");
}

function formatTime(unixSec: number): string {
  const d = new Date(unixSec * 1000);
  return d.toLocaleString("ko-KR", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function formatMetaValue(val: unknown): string {
  if (val === null || val === undefined) return "";
  if (typeof val === "string" || typeof val === "number" || typeof val === "boolean") {
    return String(val);
  }
  if (Array.isArray(val)) {
    return val
      .map((item) => {
        if (typeof item === "string" || typeof item === "number") return String(item);
        if (item && typeof item === "object") {
          const rec = item as Record<string, unknown>;
          if (rec.by && rec.at) return `${rec.by} (${rec.at})`;
          if (rec.resource || rec.title || rec.id) {
            return [rec.title, rec.resource || rec.id].filter(Boolean).join(" — ");
          }
          return JSON.stringify(rec);
        }
        return String(item);
      })
      .join("\n");
  }
  if (typeof val === "object") {
    const rec = val as Record<string, unknown>;
    if (rec.by && rec.at) return `${rec.by} (${rec.at})`;
    return JSON.stringify(rec);
  }
  return String(val);
}

export const DocView: React.FC<DocViewProps> = ({
  path,
  tab,
  refreshTick,
  host,
  onSelectTab,
  onSelectDoc,
  onRefreshTree,
  onDeleted,
  onToast,
}) => {
  const [doc, setDoc] = useState<DocDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [draft, setDraft] = useState("");
  const [verifyOnSave, setVerifyOnSave] = useState(false);
  const [splitPreview, setSplitPreview] = useState(false);
  const [saving, setSaving] = useState(false);
  const [copiedValue, setCopiedValue] = useState("");
  const [menuOpen, setMenuOpen] = useState(false);
  const [historyEntries, setHistoryEntries] = useState<CommitEntry[]>([]);
  const [selectedCommit, setSelectedCommit] = useState<string>("");
  const [compareTarget, setCompareTarget] = useState<string>("__current__");
  const [diffText, setDiffText] = useState("");
  const [loadingHistory, setLoadingHistory] = useState(false);
  const [mobileHistoryOpen, setMobileHistoryOpen] = useState(false);
  const [compareMenuOpen, setCompareMenuOpen] = useState(false);
  const compareMenuRef = useRef<HTMLDivElement>(null);
  const moreMenuRef = useRef<HTMLDivElement>(null);
  const proseRef = useRef<HTMLDivElement>(null);
  const previewRef = useRef<HTMLDivElement>(null);
  const isDirtyRef = useRef(false);
  const loadSeqRef = useRef(0);

  const loadDoc = useCallback(async (silent = false) => {
    const seq = ++loadSeqRef.current;
    if (!silent) {
      setLoading(true);
      setLoadError("");
    }
    try {
      const raw = await apiGet<RawDocDetail>("doc", { path });
      const data = normalizeDocDetail(raw);
      if (seq !== loadSeqRef.current) return;
      setDoc(data);
      if (!silent || !isDirtyRef.current) {
        setDraft(data.source || "");
        setVerifyOnSave(!data.stale && data.trust === "human-reviewed");
      }
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      if (!silent) {
        setLoadError(err instanceof Error ? err.message : "문서를 불러올 수 없습니다");
        setDoc(null);
      }
    } finally {
      if (seq === loadSeqRef.current && !silent) setLoading(false);
    }
  }, [path]);

  useEffect(() => {
    if (!menuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMenuOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [menuOpen]);

  useEffect(() => {
    setMenuOpen(false);
    setHistoryEntries([]);
    setSelectedCommit("");
    setCompareTarget("__current__");
    setDiffText("");
    void loadDoc();
  }, [loadDoc]);

  useEffect(() => {
    if (refreshTick === 0) return;
    if (isDirtyRef.current) return;
    void loadDoc(true);
  }, [refreshTick, loadDoc]);

  useEffect(() => {
    if (tab !== "history" || !doc) return;
    let cancelled = false;
    if (historyEntries.length === 0) setLoadingHistory(true);
    apiGet<{ entries: CommitEntry[] }>("history", { path: doc.path, limit: "50" })
      .then((res) => {
        if (cancelled) return;
        const list = res.entries || [];
        setHistoryEntries(list);
        if (list.length > 0) {
          setSelectedCommit((cur) => (cur && list.some((e) => e.id === cur) ? cur : list[0].id));
        }
      })
      .catch(() => {})
      .finally(() => {
        if (!cancelled) setLoadingHistory(false);
      });
    return () => {
      cancelled = true;
    };
  }, [tab, doc?.path, refreshTick]);

  useEffect(() => {
    if (tab !== "history" || !doc || !selectedCommit) return;
    let cancelled = false;
    setCompareMenuOpen(false);
    const latestId = historyEntries[0]?.id || "";
    const useParent =
      compareTarget === "__parent__" ||
      (compareTarget === "__current__" && (!latestId || selectedCommit === latestId));
    const targetId = compareTarget === "__current__" ? latestId : compareTarget;
    const params: Record<string, string> = useParent
      ? { path: doc.path, id: selectedCommit }
      : { path: doc.path, from: selectedCommit, to: targetId };
    apiGet<{ diff: string }>("diff", params)
      .then((res) => {
        if (!cancelled) setDiffText(res.diff || "");
      })
      .catch(() => {
        if (!cancelled) setDiffText("");
      });
    return () => {
      cancelled = true;
    };
  }, [tab, doc?.path, selectedCommit, compareTarget, historyEntries]);

  useEffect(() => {
    if (!compareMenuOpen) return;
    const onMouseDown = (e: MouseEvent) => {
      if (compareMenuRef.current && !compareMenuRef.current.contains(e.target as Node)) {
        setCompareMenuOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") setCompareMenuOpen(false);
    };
    document.addEventListener("mousedown", onMouseDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onMouseDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [compareMenuOpen]);

  const handleSave = async () => {
    if (!doc || saving) return;
    setSaving(true);
    try {
      const res = await apiPost<{ warnings?: { message: string }[] }>("doc/save", {
        path: doc.path,
        content: draft,
        base: doc.base,
        by: "human",
        verify: verifyOnSave,
      });
      if (res.warnings && res.warnings.length > 0) {
        onToast("저장했습니다 (경고: " + res.warnings.map((w) => w.message).join(", ") + ")");
      } else {
        onToast("저장했습니다");
      }
      await loadDoc();
      onRefreshTree();
      onSelectTab("read");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "저장에 실패했습니다", "error");
    } finally {
      setSaving(false);
    }
  };

  useEffect(() => {
    if (tab !== "edit") return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        void handleSave();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const previewHtml = useMemo(() => {
    if (!splitPreview) return "";
    const stripped = draft.replace(/^---\n[\s\S]*?\n---\n?/, "");
    return marked.parse(stripped, { async: false, breaks: true }) as string;
  }, [draft, splitPreview]);

  const renderedHtml = useMemo(() => {
    if (!doc?.body) return "";
    const parsed = marked.parse(doc.body, { async: false, breaks: true }) as string;
    return parsed.replace(/<a\s+([^>]*?)href="([^"]+)"([^>]*)>/gi, (full, before, href, after) => {
      const resolved = resolveRelativeLink(doc.path, href);
      if (!resolved) return full;
      const url = docHref(resolved).replace(/&/g, "&amp;");
      return `<a ${before}href="${url}" data-ctm-doc="${resolved.replace(/"/g, "&quot;")}"${after}>`;
    });
  }, [doc?.body, doc?.path]);

  useMermaid(proseRef, [renderedHtml, tab]);
  useMermaid(previewRef, [previewHtml, tab, splitPreview]);

  const matchedPlugins = useMemo(() => (doc && !doc.is_index ? matchPlugins(doc) : []), [doc]);

  const docHost: PluginHostActions = useMemo(
    () => ({
      ...host,
      reloadDoc: async () => {
        await loadDoc();
      },
    }),
    [host, loadDoc],
  );

  const pluginContexts = useMemo<PluginDocContext[]>(() => {
    if (!doc) return [];
    return matchedPlugins.map((p) => ({
      doc,
      inspect: doc.inspect?.find((i) => i.plugin === p.name),
      proseRef,
      host: docHost,
    }));
  }, [doc, matchedPlugins, docHost]);

  useEffect(() => {
    const isRead = tab === "read" || (tab === "edit" && !doc?.editable);
    if (!isRead || !proseRef.current || !doc) return;
    for (let i = 0; i < matchedPlugins.length; i++) {
      matchedPlugins[i].docView?.onProseRendered?.(pluginContexts[i]);
    }
  }, [renderedHtml, tab, doc, matchedPlugins, pluginContexts]);

  const frontmatterRows = useMemo(() => {
    if (!doc?.meta) return [];
    const order = ["type", "status", "title", "description", "tags", "sources", "resource", "stale_after", "superseded_by", "generated", "verified"];
    const entries = Object.entries(doc.meta).filter(([, v]) => formatMetaValue(v) !== "");
    entries.sort(([a], [b]) => {
      const ia = order.indexOf(a);
      const ib = order.indexOf(b);
      if (ia !== -1 || ib !== -1) {
        return (ia === -1 ? 999 : ia) - (ib === -1 ? 999 : ib);
      }
      return a.localeCompare(b);
    });
    return entries.map(([k, v]) => ({ key: k, value: formatMetaValue(v) }));
  }, [doc?.meta]);

  const copyValue = (text: string) => {
    if (!text) return;
    void navigator.clipboard?.writeText(text);
    setCopiedValue(text);
    onToast("복사됨");
    setTimeout(() => setCopiedValue((cur) => (cur === text ? "" : cur)), 1500);
  };

  const handleStatusChange = async (nextStatus: string) => {
    if (!doc) return;
    try {
      if (nextStatus === "deprecated") {
        await apiPost("doc/deprecate", { path: doc.path });
      } else if (doc.status === "deprecated" && nextStatus === "active") {
        await apiPost("doc/restore", { path: doc.path });
      } else {
        await apiPost("doc/update", { path: doc.path, status: nextStatus, base: doc.base, by: "human" });
      }
      await loadDoc();
      onRefreshTree();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "상태 변경에 실패했습니다", "error");
    }
  };

  const handleProseClick = async (e: React.MouseEvent<HTMLDivElement>) => {
    for (let i = 0; i < matchedPlugins.length; i++) {
      const hook = matchedPlugins[i].docView?.onProseClick;
      if (hook) {
        const handled = await hook(e, pluginContexts[i]);
        if (handled) return;
      }
    }
    const target = e.target as HTMLElement;
    const anchor = target.closest("a");
    if (anchor && doc) {
      if (!isPlainLeftClick(e)) return;
      const directDoc = anchor.getAttribute("data-ctm-doc");
      if (directDoc) {
        e.preventDefault();
        onSelectDoc(directDoc);
        return;
      }
      const href = anchor.getAttribute("href") || "";
      const resolved = resolveRelativeLink(doc.path, href);
      if (resolved) {
        e.preventDefault();
        onSelectDoc(resolved);
      }
    }
  };

  const handleVerify = async () => {
    if (!doc) return;
    try {
      await apiPost("doc/verify", { path: doc.path, by: "human" });
      onToast("확인 표시했습니다");
      await loadDoc();
      onRefreshTree();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "확인 표시에 실패했습니다", "error");
    }
  };

  const handleDeprecateOrRestore = async () => {
    if (!doc) return;
    setMenuOpen(false);
    try {
      if (doc.status === "deprecated") {
        if (!statusOptions.includes("active")) {
          await apiPost("doc/update", { path: doc.path, status: statusOptions[0], by: "human" });
        } else {
          await apiPost("doc/restore", { path: doc.path });
        }
        onToast("복구했습니다");
      } else {
        await apiPost("doc/deprecate", { path: doc.path });
        onToast("폐기했습니다");
      }
      await loadDoc();
      onRefreshTree();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "처리에 실패했습니다", "error");
    }
  };

  const handleDelete = async () => {
    if (!doc) return;
    setMenuOpen(false);
    if (!window.confirm(`"${doc.title}" 문서를 삭제할까요? (변경 이력에는 남습니다)`)) return;
    try {
      await apiPost("doc/delete", { path: doc.path });
      onToast("문서를 삭제했습니다");
      onRefreshTree();
      onDeleted();
    } catch (err) {
      onToast(err instanceof Error ? err.message : "삭제에 실패했습니다", "error");
    }
  };

  const handleRevert = async (commitId: string) => {
    if (!window.confirm("이 변경을 되돌릴까요?")) return;
    try {
      await apiPost("history/revert", { id: commitId });
      onToast("변경 이력을 되돌렸습니다");
      await loadDoc();
      onRefreshTree();
    } catch (err) {
      if (err instanceof ApiError && err.code === "conflict") {
        if (window.confirm("이 변경 뒤에 같은 문서가 다시 수정되어 충돌했습니다.\n이 커밋 직전 상태로 강제 되돌릴까요?")) {
          try {
            await apiPost("history/revert", { id: commitId, force: true });
            onToast("변경 이력을 강제로 되돌렸습니다");
            await loadDoc();
            onRefreshTree();
          } catch (forceErr) {
            onToast(forceErr instanceof Error ? forceErr.message : "되돌리기에 실패했습니다", "error");
          }
        }
        return;
      }
      onToast(err instanceof Error ? err.message : "되돌리기에 실패했습니다", "error");
    }
  };

  if (loading && !doc) {
    return <div className="p-8 text-sm text-[var(--tertiary)]">불러오는 중</div>;
  }
  if (!doc) {
    return <div className="p-8 max-w-2xl mx-auto text-sm text-[var(--danger)]">{loadError || "문서 없음"}</div>;
  }

  const showVerify = !doc.is_index && matchedPlugins.every((p) => p.docView?.showVerify !== false);
  const canVerify = showVerify && doc.trust !== "human-reviewed";
  const canEdit = doc.editable;
  const activeTab: DocTab = tab === "edit" && !canEdit ? "read" : tab;
  const isDirty = draft !== (doc.source || "");
  isDirtyRef.current = isDirty;

  let docId: string | undefined;
  let statusOptions: string[] = ["draft", "active", "deprecated"];
  let customDocView: React.ReactNode = null;
  for (let i = 0; i < matchedPlugins.length; i++) {
    const dv = matchedPlugins[i].docView;
    if (!dv) continue;
    if (!docId && dv.getId) docId = dv.getId(doc, pluginContexts[i].inspect);
    if (dv.statusOptions) {
      const opts = dv.statusOptions(doc);
      if (opts && opts.length > 0) statusOptions = opts;
    }
    if (!customDocView && dv.renderCustomView) {
      customDocView = dv.renderCustomView(pluginContexts[i]);
    }
  }

  const trustLabel = doc.demoted
    ? "재확인 필요"
    : doc.trust === "human-reviewed"
    ? "human-reviewed"
    : doc.trust === "machine-confirmed"
    ? "machine-confirmed"
    : "unverified";

  const copyChip = (value: string, label: string) => (
    <button
      type="button"
      onClick={() => copyValue(value)}
      title="클릭하여 복사"
      aria-label={`${label} 복사: ${value}`}
      className="inline-flex items-center gap-1.5 px-1.5 py-0.5 rounded bg-zinc-100 hover:bg-zinc-200 dark:bg-zinc-800 dark:hover:bg-zinc-700 font-mono text-[11.5px] text-zinc-700 dark:text-zinc-200 transition-colors min-w-0 max-w-full"
    >
      <span className="truncate">{value}</span>
      {copiedValue === value ? (
        <Check className="w-3 h-3 text-emerald-500 shrink-0" />
      ) : (
        <Copy className="w-3 h-3 text-zinc-400 shrink-0" />
      )}
    </button>
  );

  return (
    <div className="flex flex-col h-full min-w-0">
      <div className="sticky top-0 z-10 bg-white/90 dark:bg-zinc-900/90 backdrop-blur border-b border-zinc-200 dark:border-zinc-800 px-5 py-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 min-w-0">
            <h1 className="text-sm font-semibold text-zinc-900 dark:text-zinc-100 truncate">{doc.title || doc.path}</h1>
          </div>

          <div className="flex items-center gap-1.5">
            <div className="inline-flex items-center p-0.5 rounded-lg bg-zinc-100 dark:bg-zinc-900 mr-1">
              <a
                href={docHref(doc.path, undefined, "read")}
                onClick={spaClick(() => onSelectTab("read"))}
                className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors ${
                  activeTab === "read"
                    ? "bg-white dark:bg-zinc-800 text-zinc-900 dark:text-zinc-100 shadow-2xs"
                    : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
                }`}
              >
                보기
              </a>
              {canEdit && (
                <a
                  href={docHref(doc.path, undefined, "edit")}
                  onClick={spaClick(() => onSelectTab("edit"))}
                  className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors ${
                    activeTab === "edit"
                      ? "bg-white dark:bg-zinc-800 text-zinc-900 dark:text-zinc-100 shadow-2xs"
                      : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
                  }`}
                >
                  편집
                </a>
              )}
              <a
                href={docHref(doc.path, undefined, "history")}
                onClick={spaClick(() => onSelectTab("history"))}
                className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors ${
                  activeTab === "history"
                    ? "bg-white dark:bg-zinc-800 text-zinc-900 dark:text-zinc-100 shadow-2xs"
                    : "text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200"
                }`}
              >
                이력
              </a>
            </div>

            {canVerify && (
              <button
                type="button"
                onClick={handleVerify}
                className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg text-xs font-medium bg-emerald-50 text-emerald-700 hover:bg-emerald-100 dark:bg-emerald-500/15 dark:text-emerald-300"
              >
                <ShieldCheck className="w-3.5 h-3.5" />
                <span>확인 표시</span>
              </button>
            )}

            {matchedPlugins.map((p, idx) =>
              p.docView?.renderHeaderActions ? (
                <React.Fragment key={p.name}>{p.docView.renderHeaderActions(pluginContexts[idx])}</React.Fragment>
              ) : null,
            )}

            {canEdit && (
              <div ref={moreMenuRef} className="relative">
                <button
                  type="button"
                  onClick={() => setMenuOpen((v) => !v)}
                  className="p-1.5 rounded-lg hover:bg-zinc-100 dark:hover:bg-zinc-800 text-zinc-500"
                  aria-label="더보기"
                >
                  <MoreHorizontal className="w-4 h-4" />
                </button>
                {menuOpen && (
                  <div className="absolute right-0 mt-1 w-36 rounded-lg bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-lg py-1 z-20 text-xs">
                    <button
                      type="button"
                      onClick={handleDeprecateOrRestore}
                      className="w-full flex items-center gap-2 px-3 py-1.5 text-left hover:bg-zinc-100 dark:hover:bg-zinc-800"
                    >
                      <Archive className="w-3.5 h-3.5" />
                      <span>{doc.status === "deprecated" ? "복구" : "폐기"}</span>
                    </button>
                    <div className="my-1 border-t border-zinc-100 dark:border-zinc-800" />
                    <button
                      type="button"
                      onClick={handleDelete}
                      className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-950/40"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>문서 삭제</span>
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      </div>

      {activeTab === "read" && (
        customDocView ? (
          <div className="flex-1 overflow-y-auto thin-scroll">{customDocView}</div>
        ) : (
          <div className="flex-1 overflow-y-auto thin-scroll">
            <div className="max-w-3xl mx-auto px-6 py-6">
              <div className="mb-4 pb-3 border-b border-[var(--border)] flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
                {docId && (
                  <div className="inline-flex items-center gap-1.5 min-w-0 max-w-full">
                    <span className="text-[var(--tertiary)] shrink-0">ID</span>
                    {copyChip(docId, "ID")}
                  </div>
                )}
                <div className="inline-flex items-center gap-1.5 min-w-0 max-w-full">
                  <span className="text-[var(--tertiary)] shrink-0">경로</span>
                  {copyChip(doc.path, "경로")}
                </div>
                {showVerify && (
                  <div className="inline-flex items-center gap-1.5">
                    <span className="text-[var(--tertiary)]">신뢰</span>
                    <span
                      className={
                        doc.demoted
                          ? "text-amber-600 dark:text-amber-400 font-medium"
                          : doc.trust === "human-reviewed"
                          ? "text-emerald-600 dark:text-emerald-400 font-medium"
                          : "text-[var(--secondary)]"
                      }
                    >
                      {trustLabel}
                      {doc.stale ? " · stale" : ""}
                    </span>
                  </div>
                )}
                {!doc.is_index && (
                  <div className="inline-flex items-center gap-1.5">
                    <span className="text-[var(--tertiary)]">상태</span>
                    <select
                      aria-label="문서 상태"
                      value={doc.status || statusOptions[0]}
                      onChange={(e) => handleStatusChange(e.target.value)}
                      className="text-xs bg-zinc-100 dark:bg-zinc-800 rounded px-2 py-0.5 text-[var(--text)] focus:outline-none"
                    >
                      {!statusOptions.includes(doc.status) && doc.status && (
                        <option value={doc.status}>{doc.status}</option>
                      )}
                      {statusOptions.map((opt) => (
                        <option key={opt} value={opt}>
                          {opt}
                        </option>
                      ))}
                    </select>
                  </div>
                )}
                {matchedPlugins.map((p, idx) =>
                  p.docView?.renderMetaBadges ? (
                    <React.Fragment key={p.name}>{p.docView.renderMetaBadges(pluginContexts[idx])}</React.Fragment>
                  ) : null,
                )}
              </div>

              {frontmatterRows.length > 0 && (
                <dl className="mb-6 pb-4 border-b border-[var(--border)] grid grid-cols-[110px_1fr] gap-y-1.5 gap-x-3 text-xs">
                  {frontmatterRows.map((row) => {
                    let customVal: React.ReactNode = undefined;
                    for (let i = 0; i < matchedPlugins.length; i++) {
                      const fn = matchedPlugins[i].docView?.renderMetaValue;
                      if (fn) {
                        const res = fn(row.key, row.value, pluginContexts[i]);
                        if (res !== undefined) {
                          customVal = res;
                          break;
                        }
                      }
                    }
                    return (
                      <React.Fragment key={row.key}>
                        <dt className="font-mono text-[var(--tertiary)] truncate">{row.key}</dt>
                        <dd className="text-[var(--secondary)] break-words whitespace-pre-line">
                          {customVal !== undefined ? (
                            customVal
                          ) : row.key === "superseded_by" && doc.superseded_target ? (
                            <a
                              href={docHref(doc.superseded_target)}
                              onClick={spaClick(() => onSelectDoc(doc.superseded_target!))}
                              className="text-[var(--blue)] hover:underline"
                            >
                              {row.value}
                            </a>
                          ) : (
                            row.value
                          )}
                        </dd>
                      </React.Fragment>
                    );
                  })}
                </dl>
              )}

              {matchedPlugins.map((p, idx) =>
                p.docView?.renderBeforeBody ? (
                  <React.Fragment key={p.name}>{p.docView.renderBeforeBody(pluginContexts[idx])}</React.Fragment>
                ) : null,
              )}

              <div
                ref={proseRef}
                onClick={handleProseClick}
                className="ctm-prose"
                dangerouslySetInnerHTML={{ __html: renderedHtml }}
              />

              {matchedPlugins.map((p, idx) =>
                p.docView?.renderAfterBody ? (
                  <React.Fragment key={p.name}>{p.docView.renderAfterBody(pluginContexts[idx])}</React.Fragment>
                ) : null,
              )}

              {((doc.outgoing && doc.outgoing.length > 0) || (doc.backlinks && doc.backlinks.length > 0)) && (
                <div className="mt-8 pt-6 border-t border-[var(--border)] grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
                  {doc.outgoing && doc.outgoing.length > 0 && (
                    <div>
                      <h3 className="font-semibold text-[var(--tertiary)] mb-2">연결된 문서</h3>
                      <div className="space-y-1">
                        {doc.outgoing.map((n) => (
                          <a
                            key={n.path}
                            href={docHref(n.path)}
                            onClick={spaClick(() => onSelectDoc(n.path))}
                            className="block w-full text-left truncate text-[var(--blue)] hover:underline"
                          >
                            {n.title || n.path}
                          </a>
                        ))}
                      </div>
                    </div>
                  )}
                  {doc.backlinks && doc.backlinks.length > 0 && (
                    <div>
                      <h3 className="font-semibold text-[var(--tertiary)] mb-2">참조하는 문서</h3>
                      <div className="space-y-1">
                        {doc.backlinks.map((n) => (
                          <a
                            key={n.path}
                            href={docHref(n.path)}
                            onClick={spaClick(() => onSelectDoc(n.path))}
                            className="block w-full text-left truncate text-[var(--blue)] hover:underline"
                          >
                            {n.title || n.path}
                          </a>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
          </div>
        )
      )}

      {activeTab === "edit" && (
        <div className="flex-1 flex flex-col min-h-0">
          <div className="flex flex-wrap items-center justify-between gap-2 px-6 py-2 border-b border-[var(--border)] bg-[var(--surface-soft)] text-xs">
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={() => setSplitPreview((v) => !v)}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg transition-colors ${
                  splitPreview
                    ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                    : "text-[var(--secondary)] hover:bg-[var(--hover)]"
                }`}
              >
                <Columns2 className="w-3.5 h-3.5" />
                <span>분할 미리보기</span>
              </button>
              {showVerify && (
                <label className="inline-flex items-center gap-1.5 text-[var(--secondary)] cursor-pointer">
                  <input
                    type="checkbox"
                    checked={verifyOnSave}
                    onChange={(e) => setVerifyOnSave(e.target.checked)}
                    className="rounded accent-[var(--blue)]"
                  />
                  <span>저장 후 확인 표시</span>
                </label>
              )}
            </div>
            <div className="flex items-center gap-2">
              <span className="text-[var(--tertiary)] hidden sm:inline">⌘S</span>
              <button
                type="button"
                disabled={saving || !isDirty}
                onClick={handleSave}
                className="inline-flex items-center gap-1.5 px-3 py-1 rounded-lg font-semibold bg-[var(--blue)] hover:opacity-90 disabled:opacity-35 text-white"
              >
                <Save className="w-3.5 h-3.5" />
                <span>{saving ? "저장 중" : "저장"}</span>
              </button>
            </div>
          </div>
          <div className={`flex-1 min-h-0 grid ${splitPreview ? "grid-cols-1 lg:grid-cols-2" : "grid-cols-1"}`}>
            <textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              spellCheck={false}
              className="w-full h-full resize-none p-6 font-mono text-[13px] leading-relaxed bg-[var(--bg)] text-[var(--text)] focus:outline-none border-r border-[var(--border)]"
            />
            {splitPreview && (
              <div className="h-full overflow-y-auto thin-scroll p-6 bg-[var(--surface-soft)]">
                <div ref={previewRef} className="ctm-prose max-w-2xl mx-auto" dangerouslySetInnerHTML={{ __html: previewHtml }} />
              </div>
            )}
          </div>
        </div>
      )}

      {activeTab === "history" && (() => {
        const activeEntry = historyEntries.find((e) => e.id === selectedCommit) ?? historyEntries[0];
        return (
          <div className="flex-1 min-h-0 flex flex-col md:grid md:grid-cols-[240px_1fr]">
            <div className="md:hidden shrink-0 border-b border-[var(--border)] bg-[var(--surface)]">
              <button
                type="button"
                aria-expanded={mobileHistoryOpen}
                onClick={() => setMobileHistoryOpen((v) => !v)}
                className="w-full flex items-center justify-between gap-2 px-3 py-2.5 text-left hover:bg-[var(--hover)] transition-colors"
              >
                <div className="min-w-0 flex-1">
                  {loadingHistory ? (
                    <div className="text-xs text-[var(--tertiary)]">이력 불러오는 중</div>
                  ) : activeEntry ? (
                    <>
                      <div className="text-xs font-medium truncate">{activeEntry.subject}</div>
                      <div className="text-[11px] text-[var(--tertiary)] mt-0.5 flex items-center gap-1.5">
                        <span>{formatTime(activeEntry.at)}</span>
                        <span>·</span>
                        <span className="font-mono">{activeEntry.id.slice(0, 7)}</span>
                        <span>·</span>
                        <span>이력 {historyEntries.length}건</span>
                      </div>
                    </>
                  ) : (
                    <div className="text-xs text-[var(--tertiary)]">이력 없음</div>
                  )}
                </div>
                <span className="shrink-0 inline-flex items-center gap-1 text-[11px] font-medium text-[var(--secondary)]">
                  <span>{mobileHistoryOpen ? "닫기" : "목록"}</span>
                  {mobileHistoryOpen ? (
                    <ChevronUp className="w-3.5 h-3.5" />
                  ) : (
                    <ChevronDown className="w-3.5 h-3.5" />
                  )}
                </span>
              </button>
            </div>
            <div
              className={`${
                mobileHistoryOpen ? "block max-h-[42vh] border-b" : "hidden"
              } md:block md:max-h-none md:border-b-0 md:border-r border-[var(--border)] overflow-y-auto thin-scroll divide-y divide-[var(--border)] shrink-0`}
            >
              {loadingHistory ? (
                <div className="p-4 text-xs text-[var(--tertiary)]">불러오는 중</div>
              ) : historyEntries.length === 0 ? (
                <div className="p-4 text-xs text-[var(--tertiary)]">이력 없음</div>
              ) : (
                historyEntries.map((entry, idx) => {
                  const isLatest = idx === 0;
                  const isCompareTarget = compareTarget === entry.id;
                  return (
                    <button
                      key={entry.id}
                      type="button"
                      onClick={() => {
                        setSelectedCommit(entry.id);
                        setMobileHistoryOpen(false);
                        if (compareTarget === entry.id) {
                          setCompareTarget("__current__");
                        }
                      }}
                      className={`w-full text-left px-4 py-2.5 transition-colors ${
                        selectedCommit === entry.id ? "bg-[var(--selected)]" : "hover:bg-[var(--hover)]"
                      }`}
                    >
                      <div className="flex items-center justify-between gap-1.5">
                        <span className="text-xs font-medium truncate">{entry.subject}</span>
                        {isLatest && (
                          <span className="shrink-0 text-[10px] px-1.5 py-0.5 rounded bg-zinc-200/70 dark:bg-zinc-700/70 text-[var(--secondary)]">
                            현재
                          </span>
                        )}
                        {!isLatest && isCompareTarget && (
                          <span className="shrink-0 text-[10px] px-1.5 py-0.5 rounded bg-indigo-500/15 text-[var(--blue)]">
                            비교
                          </span>
                        )}
                      </div>
                      <div className="text-[11px] text-[var(--tertiary)] mt-0.5 flex items-center justify-between">
                        <span>{formatTime(entry.at)}</span>
                        <span className="font-mono">{entry.id.slice(0, 7)}</span>
                      </div>
                    </button>
                  );
                })
              )}
            </div>
            <div className="flex-1 min-h-0 overflow-y-auto thin-scroll p-3 md:p-5">
              {selectedCommit && (() => {
                const latestEntry = historyEntries[0];
                const effectiveCompare =
                  compareTarget === "__current__" && selectedCommit === (latestEntry?.id || "")
                    ? "__parent__"
                    : compareTarget;
                const otherEntries = historyEntries.filter(
                  (e, idx) => e.id !== selectedCommit && !(idx === 0 && selectedCommit !== e.id),
                );
                const compareLabel =
                  effectiveCompare === "__parent__"
                    ? "직전 대비 (이 커밋)"
                    : effectiveCompare === "__current__" && latestEntry
                      ? `현재 버전 (${latestEntry.id.slice(0, 7)})`
                      : (() => {
                          const target = historyEntries.find((e) => e.id === effectiveCompare);
                          return target ? `${target.subject} (${target.id.slice(0, 7)})` : "비교 대상 선택";
                        })();
                return (
                  <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
                    <div className="flex flex-wrap items-center gap-2 text-xs min-w-0">
                      <span className="font-mono px-1.5 py-0.5 rounded bg-[var(--hover)] text-[var(--secondary)]">
                        {selectedCommit.slice(0, 7)}
                      </span>
                      <span className="text-[var(--tertiary)]">→</span>
                      <div ref={compareMenuRef} className="relative min-w-0">
                        <button
                          type="button"
                          aria-label="비교 대상"
                          aria-haspopup="listbox"
                          aria-expanded={compareMenuOpen}
                          onClick={() => setCompareMenuOpen((v) => !v)}
                          className="inline-flex items-center justify-between gap-2 px-2.5 py-1 rounded-lg border border-[var(--border)] bg-[var(--surface)] hover:bg-[var(--hover)] text-xs font-medium text-[var(--text)] transition-colors max-w-[210px] sm:max-w-[280px]"
                        >
                          <span className="truncate">{compareLabel}</span>
                          <ChevronDown
                            className={`w-3.5 h-3.5 shrink-0 text-[var(--tertiary)] transition-transform ${
                              compareMenuOpen ? "rotate-180" : ""
                            }`}
                          />
                        </button>
                        {compareMenuOpen && (
                          <div
                            role="listbox"
                            aria-label="비교 대상 목록"
                            className="absolute left-0 mt-1.5 w-[280px] sm:w-[320px] max-w-[calc(100vw-2rem)] max-h-72 overflow-y-auto thin-scroll rounded-xl bg-[var(--surface)] border border-[var(--border)] shadow-lg py-1 z-30"
                          >
                            {latestEntry && selectedCommit !== latestEntry.id && (
                              <button
                                type="button"
                                role="option"
                                aria-selected={effectiveCompare === "__current__"}
                                onClick={() => {
                                  setCompareTarget("__current__");
                                  setCompareMenuOpen(false);
                                }}
                                className={`w-full flex items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors ${
                                  effectiveCompare === "__current__"
                                    ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                                    : "text-[var(--text)] hover:bg-[var(--hover)]"
                                }`}
                              >
                                <span className="truncate">현재 버전 ({latestEntry.id.slice(0, 7)})</span>
                                {effectiveCompare === "__current__" && <Check className="w-3.5 h-3.5 shrink-0" />}
                              </button>
                            )}
                            <button
                              type="button"
                              role="option"
                              aria-selected={effectiveCompare === "__parent__"}
                              onClick={() => {
                                setCompareTarget("__parent__");
                                setCompareMenuOpen(false);
                              }}
                              className={`w-full flex items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors ${
                                effectiveCompare === "__parent__"
                                  ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                                  : "text-[var(--text)] hover:bg-[var(--hover)]"
                              }`}
                            >
                              <span className="truncate">직전 대비 (이 커밋)</span>
                              {effectiveCompare === "__parent__" && <Check className="w-3.5 h-3.5 shrink-0" />}
                            </button>
                            {otherEntries.length > 0 && (
                              <div className="my-1 border-t border-[var(--border)]" />
                            )}
                            {otherEntries.map((e) => {
                              const isSelected = effectiveCompare === e.id;
                              return (
                                <button
                                  key={e.id}
                                  type="button"
                                  role="option"
                                  aria-selected={isSelected}
                                  onClick={() => {
                                    setCompareTarget(e.id);
                                    setCompareMenuOpen(false);
                                  }}
                                  className={`w-full flex items-start justify-between gap-2 px-3 py-2 text-left transition-colors ${
                                    isSelected
                                      ? "bg-[var(--selected)] text-[var(--blue)]"
                                      : "text-[var(--text)] hover:bg-[var(--hover)]"
                                  }`}
                                >
                                  <div className="min-w-0 flex-1">
                                    <div className="text-xs font-medium truncate">{e.subject}</div>
                                    <div className="text-[11px] text-[var(--tertiary)] mt-0.5 flex items-center gap-1.5">
                                      <span>{formatTime(e.at)}</span>
                                      <span>·</span>
                                      <span className="font-mono">{e.id.slice(0, 7)}</span>
                                    </div>
                                  </div>
                                  {isSelected && <Check className="w-3.5 h-3.5 shrink-0 mt-0.5" />}
                                </button>
                              );
                            })}
                          </div>
                        )}
                      </div>
                    </div>
                    <button
                      type="button"
                      onClick={() => handleRevert(selectedCommit)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg text-xs font-medium text-[var(--secondary)] hover:bg-[var(--hover)]"
                    >
                      <RotateCcw className="w-3.5 h-3.5" />
                      <span>되돌리기</span>
                    </button>
                  </div>
                );
              })()}
              <DiffView diffText={diffText} showFileHeaders={false} />
            </div>
          </div>
        );
      })()}
    </div>
  );
};
