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
    <div className="max-w-3xl mx-auto px-6 py-7">
      <div className="flex items-center justify-between gap-3 mb-5">
        <h1 className="text-2xl font-bold tracking-tight">스펙 · 작업</h1>
        <button
          type="button"
          onClick={() => onOpenCreate("spec")}
          className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-[13px] font-semibold bg-[var(--blue)] text-white hover:opacity-90 transition-opacity"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>새 스펙</span>
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border)] mb-1">
        <div className="flex items-center gap-5">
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
              className={`pb-2.5 text-[13px] font-semibold border-b-2 transition-colors ${
                filter === key
                  ? "border-[var(--blue)] text-[var(--blue)]"
                  : "border-transparent text-[var(--secondary)] hover:text-[var(--text)]"
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2 pb-2">
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-[var(--tertiary)] absolute left-2 top-1/2 -translate-y-1/2" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="필터"
              className="w-36 pl-7 pr-2 py-1 text-xs rounded-lg bg-[var(--surface-soft)] focus:outline-none"
            />
          </div>
          <button
            type="button"
            onClick={Object.values(expanded).some(Boolean) ? collapseAll : expandAll}
            className="text-xs text-[var(--secondary)] hover:text-[var(--text)] whitespace-nowrap px-2 py-1 rounded-lg hover:bg-[var(--hover)]"
          >
            {Object.values(expanded).some(Boolean) ? "모두 접기" : "모두 펼치기"}
          </button>
        </div>
      </div>

      {filtered.length === 0 ? (
        <div className="py-14 text-center text-sm text-[var(--secondary)]">스펙 없음</div>
      ) : (
        <div className="divide-y divide-[var(--border)]">
          {filtered.map((grp: SpecGroup) => {
            const sp = grp.spec;
            const isOpen = !!expanded[sp.id];
            const doneCount = grp.tasks.filter((t) => t.status === "done").length;
            const totalCount = grp.tasks.length;
            return (
              <div key={sp.id}>
                <div className="flex items-center gap-2 py-3 px-1 hover:bg-[var(--hover)] rounded-lg transition-colors">
                  <button
                    type="button"
                    onClick={() => toggle(sp.id)}
                    className="p-1 rounded hover:bg-[var(--border)] text-[var(--tertiary)]"
                    aria-label={isOpen ? "접기" : "펼치기"}
                  >
                    {isOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
                  </button>
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => onSelectDoc(sp.path)}
                        className="text-[14px] font-semibold text-[var(--text)] hover:text-[var(--blue)] truncate text-left"
                      >
                        {sp.title || sp.id}
                      </button>
                      <span className="text-xs text-[var(--tertiary)] shrink-0">{sp.status}</span>
                      {sp.demoted && <span className="text-xs text-amber-600 dark:text-amber-400 shrink-0">재확인</span>}
                    </div>
                    {sp.description && (
                      <p className="text-xs text-[var(--secondary)] truncate mt-0.5">{sp.description}</p>
                    )}
                  </div>
                  <div className="flex items-center gap-2.5 shrink-0">
                    {totalCount > 0 && (
                      <span className="text-xs text-[var(--tertiary)] tabular-nums">
                        {doneCount}/{totalCount}
                      </span>
                    )}
                    <button
                      type="button"
                      onClick={() => onOpenCreate("task", { specId: sp.id })}
                      className="p-1 rounded-md text-[var(--tertiary)] hover:text-[var(--blue)] hover:bg-[var(--selected)]"
                      title="하위 작업 추가"
                    >
                      <Plus className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {isOpen && (
                  <div className="pl-9 pr-2 pb-2 space-y-0.5">
                    {grp.tasks.length === 0 ? (
                      <div className="py-1.5 text-xs text-[var(--tertiary)] flex items-center justify-between">
                        <span>작업 없음</span>
                        <button
                          type="button"
                          onClick={() => onOpenCreate("task", { specId: sp.id })}
                          className="text-[var(--blue)] hover:underline font-medium"
                        >
                          + 추가
                        </button>
                      </div>
                    ) : (
                      grp.tasks.map((task) => (
                        <button
                          key={task.path}
                          type="button"
                          onClick={() => onSelectDoc(task.path)}
                          className="w-full flex items-center gap-2.5 py-1.5 px-2 rounded-lg text-left hover:bg-[var(--hover)] transition-colors"
                        >
                          <TaskStatusIcon status={task.status} className="w-4 h-4 shrink-0" />
                          <span className={`text-[13px] flex-1 truncate ${task.status === "done" || task.status === "deprecated" ? "line-through text-[var(--tertiary)]" : ""}`}>
                            {task.title || task.id}
                          </span>
                          {task.check_total > 0 && (
                            <span className="text-xs text-[var(--tertiary)] tabular-nums">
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
