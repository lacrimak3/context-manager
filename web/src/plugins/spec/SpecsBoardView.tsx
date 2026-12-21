import React, { useEffect, useMemo, useState } from "react";
import { ChevronDown, ChevronRight, Plus, Search } from "lucide-react";
import { apiGet } from "../../api";
import { docHref, spaClick } from "../../nav";
import { TaskStatusIcon } from "../task";
import type { PluginViewContext } from "../types";

export interface SpecTaskSummary {
  id: string;
  path: string;
  title: string;
  status: string;
  priority?: string;
  owner?: string;
  spec?: string;
  covers?: string[];
  check_done: number;
  check_total: number;
}

export interface SpecItem {
  id: string;
  kind: string;
  text: string;
  checked?: boolean;
}

export interface SpecInspectData {
  id: string;
  status: string;
  items?: SpecItem[];
  open_questions?: SpecItem[];
  decisions?: SpecItem[];
  tasks_total: number;
  tasks_done: number;
  tasks_open: number;
  tasks?: SpecTaskSummary[];
  coverage?: Record<string, string[]>;
  uncovered?: string[];
}

export interface SpecBoardGroup {
  id: string;
  path: string;
  title: string;
  description?: string;
  status: string;
  trust?: string;
  demoted?: boolean;
  stale?: boolean;
  inspect: SpecInspectData;
  tasks: SpecTaskSummary[];
}

export interface SpecBoardData {
  id: string;
  specs: SpecBoardGroup[];
  orphan_tasks: SpecTaskSummary[];
}

type FilterMode = "open" | "all" | "done" | "deprecated";

export const SpecsBoardView: React.FC<{ ctx: PluginViewContext }> = ({ ctx }) => {
  const { activeSpace, refreshTick, host } = ctx;
  const [board, setBoard] = useState<SpecBoardData | null>(null);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState<FilterMode>("open");
  const [query, setQuery] = useState("");
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});

  useEffect(() => {
    if (!activeSpace || activeSpace === "shared") {
      setBoard(null);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    apiGet<SpecBoardData>("plugins/spec/board", { space: activeSpace })
      .then((res) => {
        if (!cancelled) setBoard(res);
      })
      .catch(() => {
        if (!cancelled) setBoard(null);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [activeSpace, refreshTick]);

  const filtered = useMemo(() => {
    if (!board) return [];
    const q = query.trim().toLowerCase();
    return (board.specs || []).filter((sp) => {
      if (filter === "open" && (sp.status === "done" || sp.status === "deprecated")) return false;
      if (filter === "done" && sp.status !== "done") return false;
      if (filter === "deprecated" && sp.status !== "deprecated") return false;
      if (!q) return true;
      if (sp.title.toLowerCase().includes(q) || sp.id.toLowerCase().includes(q)) return true;
      if (sp.description?.toLowerCase().includes(q)) return true;
      return (sp.tasks || []).some((t) => t.title.toLowerCase().includes(q) || t.id.toLowerCase().includes(q));
    });
  }, [board, filter, query]);

  const toggle = (id: string) => setExpanded((prev) => ({ ...prev, [id]: !prev[id] }));

  const expandAll = () => {
    const next: Record<string, boolean> = {};
    for (const sp of filtered) next[sp.id] = true;
    setExpanded(next);
  };
  const collapseAll = () => setExpanded({});

  return (
    <div className="max-w-4xl mx-auto px-6 py-7">
      <div className="flex items-center justify-between gap-3 mb-5">
        <h1 className="text-xl font-bold tracking-tight">스펙 & 작업</h1>
        <button
          type="button"
          onClick={() => host.openCreate("spec")}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-indigo-600 hover:bg-indigo-700 text-white transition-colors"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>새 스펙</span>
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
        <div className="inline-flex items-center p-0.5 rounded-lg bg-zinc-100 dark:bg-zinc-900">
          {(
            [
              ["open", "진행 중"],
              ["all", "전체"],
              ["done", "완료"],
              ["deprecated", "폐기"],
            ] as [FilterMode, string][]
          ).map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setFilter(key)}
              className={`px-2.5 py-1 rounded-md text-xs font-medium transition-colors ${
                filter === key
                  ? "bg-white dark:bg-zinc-800 text-zinc-900 dark:text-zinc-100 shadow-2xs"
                  : "text-zinc-500 dark:text-zinc-400 hover:text-zinc-800 dark:hover:text-zinc-200"
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2">
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-zinc-400 absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="필터"
              className="w-40 pl-8 pr-2.5 py-1.5 text-xs rounded-lg bg-zinc-100/80 dark:bg-zinc-900 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
            />
          </div>
          <button
            type="button"
            onClick={Object.values(expanded).some(Boolean) ? collapseAll : expandAll}
            className="text-xs text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200 whitespace-nowrap px-2 py-1"
          >
            {Object.values(expanded).some(Boolean) ? "모두 접기" : "모두 펼치기"}
          </button>
        </div>
      </div>

      {loading && !board ? (
        <div className="py-14 text-center text-sm text-zinc-400">불러오는 중</div>
      ) : filtered.length === 0 ? (
        <div className="py-14 text-center text-sm text-zinc-400">스펙 없음</div>
      ) : (
        <div className="border-t border-zinc-200 dark:border-zinc-800 divide-y divide-zinc-200 dark:divide-zinc-800">
          {filtered.map((sp) => {
            const isOpen = !!expanded[sp.id];
            const tasks = sp.tasks || [];
            const doneCount = tasks.filter((t) => t.status === "done").length;
            const totalCount = tasks.length;
            return (
              <div key={sp.id}>
                <div className="flex items-center gap-2 py-2.5 px-1 hover:bg-zinc-50 dark:hover:bg-zinc-800/40 rounded-lg transition-colors">
                  <button
                    type="button"
                    onClick={() => toggle(sp.id)}
                    className="p-1 rounded hover:bg-zinc-200/70 dark:hover:bg-zinc-700/70 text-zinc-400"
                    aria-label={isOpen ? "접기" : "펼치기"}
                  >
                    {isOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
                  </button>
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2">
                      <a
                        href={docHref(sp.path)}
                        onClick={spaClick(() => host.selectDoc(sp.path))}
                        className="text-sm font-semibold text-zinc-900 dark:text-zinc-100 hover:text-indigo-600 dark:hover:text-indigo-400 truncate text-left"
                      >
                        {sp.title || sp.id}
                      </a>
                      <span className="text-xs text-zinc-400 shrink-0">{sp.status}</span>
                      {sp.demoted && <span className="text-xs text-amber-600 dark:text-amber-400 shrink-0">재확인</span>}
                    </div>
                    {sp.description && (
                      <p className="text-xs text-zinc-500 dark:text-zinc-400 truncate mt-0.5">{sp.description}</p>
                    )}
                  </div>
                  <div className="flex items-center gap-2.5 shrink-0">
                    {totalCount > 0 && (
                      <span className="text-xs text-zinc-400 tabular-nums">
                        {doneCount}/{totalCount}
                      </span>
                    )}
                    <button
                      type="button"
                      onClick={() => host.openCreate("task", { meta: { spec: sp.id } })}
                      className="p-1 rounded-md text-zinc-400 hover:text-indigo-600 hover:bg-indigo-50 dark:hover:bg-indigo-500/15"
                      title="하위 작업 추가"
                    >
                      <Plus className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {isOpen && (
                  <div className="pl-9 pr-2 pb-2 space-y-0.5">
                    {tasks.length === 0 ? (
                      <div className="py-1.5 text-xs text-zinc-400 flex items-center justify-between">
                        <span>작업 없음</span>
                        <button
                          type="button"
                          onClick={() => host.openCreate("task", { meta: { spec: sp.id } })}
                          className="text-indigo-600 dark:text-indigo-400 hover:underline font-medium"
                        >
                          + 추가
                        </button>
                      </div>
                    ) : (
                      tasks.map((task) => (
                        <a
                          key={task.path}
                          href={docHref(task.path)}
                          onClick={spaClick(() => host.selectDoc(task.path))}
                          className="w-full flex items-center gap-2.5 py-1.5 px-2 rounded-md text-left hover:bg-zinc-100 dark:hover:bg-zinc-800/60 transition-colors"
                        >
                          <TaskStatusIcon status={task.status} className="w-4 h-4 shrink-0" />
                          <span className={`text-[13px] flex-1 truncate ${task.status === "done" || task.status === "deprecated" ? "line-through text-zinc-400" : ""}`}>
                            {task.title || task.id}
                          </span>
                          {task.check_total > 0 && (
                            <span className="text-xs text-zinc-400 tabular-nums">
                              {task.check_done}/{task.check_total}
                            </span>
                          )}
                        </a>
                      ))
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
