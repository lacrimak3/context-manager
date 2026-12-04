import React, { useMemo, useState } from "react";
import { ChevronDown, ChevronRight, Plus, Search } from "lucide-react";
import type { SpecGroup, WorkspaceTree } from "../types";
import { TaskStatusIcon } from "./Sidebar";

interface SpecsBoardViewProps {
  tree: WorkspaceTree | null;
  onSelectDoc: (path: string) => void;
  onOpenCreate: (kind: "doc" | "spec" | "task", opts?: { specId?: string }) => void;
}

type FilterMode = "open" | "all" | "done" | "deprecated";

function statusBadge(status: string): string {
  switch (status) {
    case "active":
      return "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300";
    case "draft":
      return "bg-sky-50 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300";
    case "done":
      return "bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300";
    case "deprecated":
      return "bg-zinc-100 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400";
    default:
      return "bg-zinc-100 text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300";
  }
}

export const SpecsBoardView: React.FC<SpecsBoardViewProps> = ({ tree, onSelectDoc, onOpenCreate }) => {
  const [filter, setFilter] = useState<FilterMode>("open");
  const [query, setQuery] = useState("");
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});

  const filtered = useMemo(() => {
    if (!tree) return [];
    const q = query.trim().toLowerCase();
    return tree.specs.filter((grp) => {
      const st = grp.spec.status;
      if (filter === "open" && (st === "done" || st === "deprecated")) return false;
      if (filter === "done" && st !== "done") return false;
      if (filter === "deprecated" && st !== "deprecated") return false;
      if (!q) return true;
      if (grp.spec.title.toLowerCase().includes(q) || grp.spec.id.toLowerCase().includes(q)) return true;
      if (grp.spec.description?.toLowerCase().includes(q)) return true;
      return grp.tasks.some((t) => t.title.toLowerCase().includes(q) || t.id.toLowerCase().includes(q));
    });
  }, [tree, filter, query]);

  const toggle = (id: string) => setExpanded((prev) => ({ ...prev, [id]: !prev[id] }));

  const expandAll = () => {
    const next: Record<string, boolean> = {};
    for (const grp of filtered) next[grp.spec.id] = true;
    setExpanded(next);
  };
  const collapseAll = () => setExpanded({});

  return (
    <div className="max-w-4xl mx-auto px-6 py-8">
      <div className="flex flex-wrap items-center justify-between gap-3 mb-6">
        <div>
          <h1 className="text-xl font-bold tracking-tight">스펙 & 작업</h1>
          <p className="text-xs text-zinc-500 dark:text-zinc-400 mt-0.5">
            {tree?.id} · 스펙별로 접혀 있으며 클릭하면 하위 작업이 펼쳐집니다
          </p>
        </div>
        <button
          type="button"
          onClick={() => onOpenCreate("spec")}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium bg-indigo-600 hover:bg-indigo-700 text-white shadow-xs transition-colors"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>새 스펙</span>
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
        <div className="inline-flex items-center p-0.5 rounded-lg bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800">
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

        <div className="flex items-center gap-2 flex-1 max-w-xs">
          <div className="relative flex-1">
            <Search className="w-3.5 h-3.5 text-zinc-400 absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="스펙·작업 필터..."
              className="w-full pl-8 pr-2.5 py-1.5 text-xs rounded-lg bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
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

      {filtered.length === 0 ? (
        <div className="rounded-xl border border-dashed border-zinc-200 dark:border-zinc-800 py-14 text-center text-sm text-zinc-400">
          표시할 스펙이 없습니다
        </div>
      ) : (
        <div className="border border-zinc-200 dark:border-zinc-800 rounded-xl divide-y divide-zinc-200 dark:divide-zinc-800 bg-white dark:bg-zinc-900/40 overflow-hidden">
          {filtered.map((grp: SpecGroup) => {
            const sp = grp.spec;
            const isOpen = !!expanded[sp.id];
            const doneCount = grp.tasks.filter((t) => t.status === "done").length;
            const totalCount = grp.tasks.length;
            const pct = totalCount > 0 ? Math.round((doneCount / totalCount) * 100) : 0;
            return (
              <div key={sp.id}>
                <div className="flex items-center gap-2.5 px-3.5 py-2.5 hover:bg-zinc-50 dark:hover:bg-zinc-800/40 transition-colors">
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
                      <button
                        type="button"
                        onClick={() => onSelectDoc(sp.path)}
                        className="text-sm font-semibold text-zinc-900 dark:text-zinc-100 hover:text-indigo-600 dark:hover:text-indigo-400 truncate text-left"
                      >
                        {sp.title || sp.id}
                      </button>
                      <span className={`text-[11px] px-1.5 py-0.5 rounded font-medium shrink-0 ${statusBadge(sp.status)}`}>
                        {sp.status}
                      </span>
                      {sp.demoted && (
                        <span className="text-[11px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300 shrink-0">
                          재확인
                        </span>
                      )}
                    </div>
                    {sp.description && (
                      <p className="text-xs text-zinc-500 dark:text-zinc-400 truncate mt-0.5">{sp.description}</p>
                    )}
                  </div>
                  <div className="flex items-center gap-3 shrink-0">
                    {totalCount > 0 ? (
                      <div className="flex items-center gap-2">
                        <div className="w-16 h-1.5 rounded-full bg-zinc-100 dark:bg-zinc-800 overflow-hidden">
                          <div className="h-full bg-emerald-500 rounded-full" style={{ width: `${pct}%` }} />
                        </div>
                        <span className="text-xs text-zinc-500 dark:text-zinc-400 tabular-nums w-9 text-right">
                          {doneCount}/{totalCount}
                        </span>
                      </div>
                    ) : (
                      <span className="text-xs text-zinc-400">작업 없음</span>
                    )}
                    <button
                      type="button"
                      onClick={() => onOpenCreate("task", { specId: sp.id })}
                      className="p-1 rounded-md text-zinc-400 hover:text-indigo-600 hover:bg-indigo-50 dark:hover:bg-indigo-500/15"
                      title="하위 작업 추가"
                    >
                      <Plus className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {isOpen && (
                  <div className="bg-zinc-50/70 dark:bg-zinc-950/40 border-t border-zinc-100 dark:border-zinc-800/80 pl-11 pr-4 py-1.5 divide-y divide-zinc-100 dark:divide-zinc-800/60">
                    {grp.tasks.length === 0 ? (
                      <div className="py-2 text-xs text-zinc-400 flex items-center justify-between">
                        <span>이 스펙에 등록된 작업이 없습니다.</span>
                        <button
                          type="button"
                          onClick={() => onOpenCreate("task", { specId: sp.id })}
                          className="text-indigo-600 dark:text-indigo-400 hover:underline font-medium"
                        >
                          + 첫 작업 추가
                        </button>
                      </div>
                    ) : (
                      grp.tasks.map((task) => (
                        <button
                          key={task.path}
                          type="button"
                          onClick={() => onSelectDoc(task.path)}
                          className="w-full flex items-center gap-2.5 py-2 text-left hover:text-indigo-600 dark:hover:text-indigo-400 transition-colors"
                        >
                          <TaskStatusIcon status={task.status} className="w-4 h-4 shrink-0" />
                          <span className={`text-[13px] flex-1 truncate ${task.status === "done" || task.status === "deprecated" ? "line-through text-zinc-400" : ""}`}>
                            {task.title || task.id}
                          </span>
                          {task.blocked && (
                            <span className="text-[10.5px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
                              대기 중
                            </span>
                          )}
                          {task.check_total > 0 && (
                            <span className="text-xs text-zinc-400 tabular-nums">
                              {task.check_done}/{task.check_total}
                            </span>
                          )}
                        </button>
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
