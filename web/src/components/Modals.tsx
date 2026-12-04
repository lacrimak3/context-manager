import React, { useEffect, useMemo, useRef, useState } from "react";
import { FileText, Folder, Search, X } from "lucide-react";
import { apiGet, apiPost } from "../api";
import type { OverviewSpace, SearchHit, SearchResponse, SpecGroup } from "../types";
import { docHref, spaceHref, spaClick } from "../nav";

export const CommandPalette: React.FC<{
  open: boolean;
  activeSpace: string;
  spaces: OverviewSpace[];
  onClose: () => void;
  onSelectDoc: (path: string) => void;
  onSelectSpace: (space: string) => void;
}> = ({ open, activeSpace, spaces, onClose, onSelectDoc, onSelectSpace }) => {
  const [query, setQuery] = useState("");
  const [scopeAll, setScopeAll] = useState(false);
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [loading, setLoading] = useState(false);
  const [cursor, setCursor] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  const matchedSpaces = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return [];
    return spaces.filter((s) => s.id.toLowerCase().includes(q)).slice(0, 5);
  }, [spaces, query]);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setHits([]);
    setCursor(0);
    setTimeout(() => inputRef.current?.focus(), 10);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const q = query.trim();
    if (!q) {
      setHits([]);
      return;
    }
    const timer = setTimeout(async () => {
      setLoading(true);
      try {
        const res = await apiGet<SearchResponse>("search", {
          q,
          scope: scopeAll ? "all" : activeSpace || "all",
          specs: "1",
          tasks: "1",
          limit: "30",
        });
        const list = res.items || res.results || res.hits || [];
        setHits(list);
        setCursor(0);
      } catch {
        setHits([]);
      } finally {
        setLoading(false);
      }
    }, 140);
    return () => clearTimeout(timer);
  }, [open, query, scopeAll, activeSpace]);

  if (!open) return null;

  const totalCount = matchedSpaces.length + hits.length;

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    } else if (e.key === "ArrowDown") {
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
        <div className="flex items-center gap-2.5 px-4 py-3 border-b border-zinc-200 dark:border-zinc-800">
          <Search className="w-4 h-4 text-zinc-400 shrink-0" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="지식, 스펙, 작업 검색..."
            className="flex-1 bg-transparent text-sm focus:outline-none"
          />
          <button
            type="button"
            onClick={() => setScopeAll((v) => !v)}
            className={`text-[11px] px-2 py-0.5 rounded-md border ${
              scopeAll
                ? "bg-indigo-50 border-indigo-200 text-indigo-700 dark:bg-indigo-500/15 dark:border-indigo-500/30 dark:text-indigo-300"
                : "border-zinc-200 dark:border-zinc-700 text-zinc-500"
            }`}
          >
            {scopeAll ? "전체 워크스페이스" : activeSpace || "전체"}
          </button>
          <button type="button" onClick={onClose} className="p-1 text-zinc-400 hover:text-zinc-600">
            <X className="w-4 h-4" />
          </button>
        </div>
        <div className="max-h-96 overflow-y-auto thin-scroll divide-y divide-zinc-100 dark:divide-zinc-800/70">
          {loading ? (
            <div className="p-6 text-center text-xs text-zinc-400">검색 중...</div>
          ) : !query.trim() ? (
            <div className="p-6 text-center text-xs text-zinc-400">검색어를 입력하세요 (↑↓ 이동 · Enter 열기)</div>
          ) : totalCount === 0 ? (
            <div className="p-6 text-center text-xs text-zinc-400">
              결과 없음{" "}
              {!scopeAll && (
                <button type="button" onClick={() => setScopeAll(true)} className="text-indigo-600 hover:underline ml-1">
                  전체에서 검색
                </button>
              )}
            </div>
          ) : (
            <>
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
                        <span className="text-[10.5px] px-1.5 py-0.2 rounded bg-zinc-100 dark:bg-zinc-800 text-zinc-500 shrink-0">
                          {hit.type || hit.layer}
                        </span>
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
  kind: "doc" | "folder" | "spec" | "task";
  defaultFolder?: string;
  defaultSpecId?: string;
  specs: SpecGroup[];
  onClose: () => void;
  onCreated: (path: string, isFolder?: boolean) => void;
}> = ({ open, space, kind, defaultFolder, defaultSpecId, specs, onClose, onCreated }) => {
  const [title, setTitle] = useState("");
  const [relPath, setRelPath] = useState("");
  const [specId, setSpecId] = useState("");
  const [body, setBody] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setTitle("");
    setRelPath(defaultFolder ? defaultFolder.replace(/\/+$/, "") + "/" : "");
    setSpecId(defaultSpecId || (specs[0]?.spec.id ?? ""));
    setBody("");
    setError("");
  }, [open, kind, defaultFolder, defaultSpecId]);

  if (!open) return null;

  const label = kind === "folder" ? "새 폴더" : kind === "spec" ? "새 스펙" : kind === "task" ? "새 작업" : "새 지식 문서";

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError("");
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
      const res = await apiPost<{ path: string }>("doc-create", {
        space,
        kind,
        path: relPath.trim(),
        title: title.trim(),
        spec: kind === "task" ? specId : "",
        body: body.trim(),
        by: "human",
      });
      onCreated(res.path, false);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "생성에 실패했습니다");
    } finally {
      setSubmitting(false);
    }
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

        {error && <div className="p-2.5 rounded-lg bg-red-50 dark:bg-red-950/30 text-xs text-red-600">{error}</div>}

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
            <div>
              <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">제목</label>
              <input
                type="text"
                required
                autoFocus
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder={kind === "spec" ? "스펙 제목" : kind === "task" ? "작업 제목" : "문서 제목"}
                className="w-full px-3 py-2 rounded-lg bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
              />
            </div>
          )}

          {kind === "doc" && (
            <div>
              <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">
                경로 (선택 · 하위 폴더 포함 가능, 예: arch/design.md)
              </label>
              <input
                type="text"
                value={relPath}
                onChange={(e) => setRelPath(e.target.value)}
                placeholder="비워 두면 제목으로 자동 생성"
                className="w-full px-3 py-2 rounded-lg font-mono bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
              />
            </div>
          )}

          {kind === "spec" && (
            <div>
              <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">슬러그 ID (선택)</label>
              <input
                type="text"
                value={relPath}
                onChange={(e) => setRelPath(e.target.value)}
                placeholder="예: web-redesign"
                className="w-full px-3 py-2 rounded-lg font-mono bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
              />
            </div>
          )}

          {kind === "task" && (
            <div>
              <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">소속 스펙</label>
              <select
                value={specId}
                onChange={(e) => setSpecId(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700"
              >
                {specs.map((g) => (
                  <option key={g.spec.id} value={g.spec.id}>
                    {g.spec.title || g.spec.id}
                  </option>
                ))}
              </select>
            </div>
          )}

          {kind !== "folder" && (
            <div>
              <label className="block font-medium text-zinc-600 dark:text-zinc-300 mb-1">
                {kind === "spec" ? "의도 (선택)" : kind === "task" ? "목표 (선택)" : "내용 (선택)"}
              </label>
              <textarea
                rows={3}
                value={body}
                onChange={(e) => setBody(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
              />
            </div>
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
