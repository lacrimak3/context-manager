import React, { useEffect, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronRight, Plus } from "lucide-react";
import { apiGet, apiPost } from "../../api";
import { docHref, spaClick } from "../../nav";
import { TaskStatusIcon } from "../task";
import type { PluginDocContext, PluginSidebarContext, WebPlugin } from "../types";
import { SpecsBoardView, type SpecBoardData, type SpecBoardGroup, type SpecInspectData } from "./SpecsBoardView";

function statusDotColor(status?: string, demoted?: boolean, trust?: string): string {
  if (demoted) return "bg-amber-500";
  switch (status) {
    case "done":
      return "bg-emerald-500";
    case "deprecated":
      return "bg-zinc-400";
    case "draft":
      return "bg-sky-400";
    case "active":
      return trust === "human-reviewed" ? "bg-emerald-500" : "bg-zinc-400";
    default:
      return "bg-zinc-400";
  }
}

function slugifyId(title: string): string {
  return title
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9가-힣_-]+/g, "-")
    .replace(/^-+|-+$/g, "") || "spec";
}

const SpecSidebarSectionBody: React.FC<{ ctx: PluginSidebarContext }> = ({ ctx }) => {
  const { activeSpace, activeView, activeDocPath, refreshTick, host, closeMobile } = ctx;
  const [board, setBoard] = useState<SpecBoardData | null>(null);
  const [expandedSpecs, setExpandedSpecs] = useState<Record<string, boolean>>({});
  const [showClosed, setShowClosed] = useState(false);
  const [showOrphans, setShowOrphans] = useState(false);

  useEffect(() => {
    if (!activeSpace || activeSpace === "shared") {
      setBoard(null);
      return;
    }
    setBoard((prev) => (prev && prev.id === activeSpace ? prev : null));
    let cancelled = false;
    apiGet<SpecBoardData>("plugins/spec/board", { space: activeSpace })
      .then((res) => {
        if (!cancelled) setBoard(res);
      })
      .catch(() => {
        if (!cancelled) setBoard(null);
      });
    return () => {
      cancelled = true;
    };
  }, [activeSpace, refreshTick]);

  useEffect(() => {
    if (!board || !activeDocPath) return;
    for (const sp of board.specs || []) {
      if ((sp.tasks || []).some((t) => t.path === activeDocPath)) {
        setExpandedSpecs((prev) => (prev[sp.id] ? prev : { ...prev, [sp.id]: true }));
        if (sp.status === "done" || sp.status === "deprecated") {
          setShowClosed(true);
        }
      }
    }
  }, [board, activeDocPath]);

  const activeSpecs: SpecBoardGroup[] = [];
  const closedSpecs: SpecBoardGroup[] = [];
  for (const sp of board?.specs || []) {
    if (sp.status === "done" || sp.status === "deprecated") closedSpecs.push(sp);
    else activeSpecs.push(sp);
  }

  const handleDoc = (path: string) => {
    host.selectDoc(path);
    closeMobile?.();
  };

  const renderGroup = (sp: SpecBoardGroup) => {
    const open = !!expandedSpecs[sp.id];
    const isSpecActive = activeView === "doc" && activeDocPath === sp.path;
    const tasks = sp.tasks || [];
    const doneTasks = tasks.filter((t) => t.status === "done").length;
    return (
      <div key={sp.id}>
        <div
          className={`flex items-center gap-1 pl-2 pr-1 py-1 rounded-md text-[13px] transition-colors ${
            isSpecActive
              ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
              : "text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800/70"
          }`}
        >
          <button
            type="button"
            aria-label={open ? "작업 접기" : "작업 펼치기"}
            onClick={() => setExpandedSpecs((prev) => ({ ...prev, [sp.id]: !prev[sp.id] }))}
            className="p-0.5 rounded hover:bg-zinc-200/80 dark:hover:bg-zinc-700/80 text-zinc-400 shrink-0"
          >
            {open ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
          </button>
          <a
            href={docHref(sp.path, activeSpace)}
            onClick={spaClick(() => handleDoc(sp.path))}
            className="flex items-center gap-1.5 flex-1 min-w-0 text-left"
          >
            <span className={`w-2 h-2 rounded-full shrink-0 ${statusDotColor(sp.status, sp.demoted, sp.trust)}`} />
            <span className={`truncate flex-1 ${sp.status === "deprecated" ? "line-through opacity-60" : ""}`}>
              {sp.title || sp.id}
            </span>
          </a>
          {tasks.length > 0 && (
            <span className="text-[11px] px-1.5 py-0.2 rounded-full bg-zinc-100 dark:bg-zinc-800 text-zinc-500 dark:text-zinc-400 tabular-nums shrink-0">
              {doneTasks}/{tasks.length}
            </span>
          )}
          <button
            type="button"
            aria-label="이 스펙에 작업 추가"
            onClick={(e) => {
              e.stopPropagation();
              host.openCreate("task", { meta: { spec: sp.id } });
            }}
            className="flex items-center justify-center w-5 h-5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-700 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200 shrink-0"
          >
            <Plus className="w-3 h-3" />
          </button>
        </div>
        {open && (
          <div className="ml-4 pl-2 border-l border-zinc-200 dark:border-zinc-800 my-0.5 space-y-0.5">
            {tasks.length === 0 ? (
              <div className="px-2 py-1 text-[12px] text-zinc-400 dark:text-zinc-500 flex items-center justify-between">
                <span>작업 없음</span>
                <button
                  type="button"
                  onClick={() => host.openCreate("task", { meta: { spec: sp.id } })}
                  className="text-indigo-600 dark:text-indigo-400 hover:underline"
                >
                  + 추가
                </button>
              </div>
            ) : (
              tasks.map((task) => {
                const isTaskActive = activeView === "doc" && activeDocPath === task.path;
                return (
                  <a
                    key={task.path}
                    href={docHref(task.path, activeSpace)}
                    onClick={spaClick(() => handleDoc(task.path))}
                    className={`w-full flex items-center gap-1.5 px-2 py-1 rounded-md text-left text-[12.5px] transition-colors ${
                      isTaskActive
                        ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
                        : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800/70"
                    }`}
                  >
                    <TaskStatusIcon status={task.status} className="w-3.5 h-3.5 shrink-0" />
                    <span className={`truncate flex-1 ${task.status === "done" || task.status === "deprecated" ? "line-through opacity-60" : ""}`}>
                      {task.title || task.id}
                    </span>
                    {task.check_total > 0 && (
                      <span className="text-[10.5px] text-zinc-400 tabular-nums shrink-0">
                        {task.check_done}/{task.check_total}
                      </span>
                    )}
                  </a>
                );
              })
            )}
          </div>
        )}
      </div>
    );
  };

  return (
    <div className="space-y-0.5">
      {activeSpecs.length === 0 && closedSpecs.length === 0 ? (
        <div className="px-3 py-1.5 text-xs text-zinc-400">스펙 없음</div>
      ) : (
        <>
          {activeSpecs.map(renderGroup)}
          {closedSpecs.length > 0 && (
            <div className="pt-1">
              <button
                type="button"
                onClick={() => setShowClosed((v) => !v)}
                className="w-full flex items-center gap-1.5 px-2 py-1 text-[11.5px] text-zinc-400 dark:text-zinc-500 hover:text-zinc-600 dark:hover:text-zinc-300"
              >
                {showClosed ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                <span>완료 · 폐기 ({closedSpecs.length})</span>
              </button>
              {showClosed && <div className="space-y-0.5 mt-0.5">{closedSpecs.map(renderGroup)}</div>}
            </div>
          )}
        </>
      )}
      {board && (board.orphan_tasks || []).length > 0 && (
        <div className="pt-1">
          <button
            type="button"
            onClick={() => setShowOrphans((v) => !v)}
            className="w-full flex items-center gap-1.5 px-2 py-1 text-[11.5px] text-zinc-400 dark:text-zinc-500 hover:text-zinc-600 dark:hover:text-zinc-300"
          >
            {showOrphans ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
            <span>미연결 작업 ({board.orphan_tasks.length})</span>
          </button>
          {showOrphans && (
            <div className="space-y-0.5 mt-0.5 pl-2">
              {board.orphan_tasks.map((task) => {
                const isTaskActive = activeView === "doc" && activeDocPath === task.path;
                return (
                  <a
                    key={task.path}
                    href={docHref(task.path, activeSpace)}
                    onClick={spaClick(() => handleDoc(task.path))}
                    className={`w-full flex items-center gap-1.5 px-2 py-1 rounded-md text-left text-[12.5px] ${
                      isTaskActive
                        ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
                        : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800/70"
                    }`}
                  >
                    <TaskStatusIcon status={task.status} />
                    <span className="truncate flex-1">{task.title || task.id}</span>
                  </a>
                );
              })}
            </div>
          )}
        </div>
      )}
    </div>
  );
};

const SpecHeaderActions: React.FC<{ ctx: PluginDocContext }> = ({ ctx }) => {
  const { doc, host } = ctx;
  const toggleDone = async () => {
    try {
      if (doc.status === "done") {
        await apiPost("doc-update", { path: doc.path, status: "active", base: doc.base, by: "human" });
        host.toast("스펙을 다시 열었습니다");
      } else {
        await apiPost("doc-update", { path: doc.path, status: "done", base: doc.base, by: "human" });
        host.toast("스펙을 완료했습니다");
      }
      await host.reloadDoc();
      host.refreshTree();
    } catch (err) {
      host.toast(err instanceof Error ? err.message : "상태 변경에 실패했습니다", "error");
    }
  };
  return (
    <button
      type="button"
      onClick={toggleDone}
      className={`inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg text-xs font-medium transition-colors ${
        doc.status === "done"
          ? "bg-zinc-100 text-zinc-700 hover:bg-zinc-200 dark:bg-zinc-800 dark:text-zinc-200"
          : "bg-indigo-600 text-white hover:bg-indigo-700"
      }`}
    >
      <CheckCircle2 className="w-3.5 h-3.5" />
      <span>{doc.status === "done" ? "재오픈" : "완료"}</span>
    </button>
  );
};

const SpecAfterBody: React.FC<{ ctx: PluginDocContext }> = ({ ctx }) => {
  const data = ctx.inspect?.data as SpecInspectData | undefined;
  const [answers, setAnswers] = useState<Record<string, string>>({});
  useEffect(() => {
    setAnswers({});
  }, [ctx.doc.path]);
  if (!data) return null;
  const tasks = data.tasks || [];
  const openQ = data.open_questions || [];
  const reqs = (data.items || []).filter((i) => i.kind === "R" || i.kind === "US");

  const resolveQ = async (qid: string) => {
    try {
      await apiPost("plugins/spec/resolve", {
        path: ctx.doc.path,
        base: ctx.doc.base,
        qid,
        answer: answers[qid] || "",
        by: "human",
      });
      setAnswers((prev) => ({ ...prev, [qid]: "" }));
      ctx.host.toast(`${qid} 해소`);
      await ctx.host.reloadDoc();
      ctx.host.refreshTree();
    } catch (err) {
      ctx.host.toast(err instanceof Error ? err.message : "해소에 실패했습니다", "error");
    }
  };

  return (
    <div className="mt-8 pt-6 border-t border-[var(--border)] space-y-6">
      {openQ.length > 0 && (
        <div>
          <h2 className="text-sm font-semibold mb-2">미정 사항 ({openQ.length})</h2>
          <div className="space-y-2">
            {openQ.map((q) => (
              <div key={q.id} className="flex flex-wrap items-center gap-2 text-xs py-1.5 border-b border-[var(--border)]">
                <span className="font-mono font-semibold text-amber-600 dark:text-amber-400 shrink-0">{q.id}</span>
                <span className="flex-1 min-w-[160px] text-[var(--secondary)]">{q.text}</span>
                <input
                  type="text"
                  value={answers[q.id] || ""}
                  onChange={(e) => setAnswers((prev) => ({ ...prev, [q.id]: e.target.value }))}
                  placeholder="결정 내용"
                  className="w-40 px-2 py-1 rounded bg-zinc-100 dark:bg-zinc-800 focus:outline-none"
                />
                <button
                  type="button"
                  onClick={() => resolveQ(q.id)}
                  className="px-2.5 py-1 rounded bg-indigo-600 hover:bg-indigo-700 text-white font-medium"
                >
                  해소
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {reqs.length > 0 && (
        <div>
          <h2 className="text-sm font-semibold mb-2">요구사항 커버리지</h2>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 text-xs">
            {reqs.map((r) => {
              const cov = data.coverage?.[r.id] || [];
              return (
                <div key={r.id} className="flex items-center gap-2 px-2 py-1 rounded bg-zinc-50 dark:bg-zinc-800/50">
                  <span className="font-mono font-semibold shrink-0">{r.id}</span>
                  <span className={`truncate ${cov.length === 0 ? "text-amber-600 dark:text-amber-400" : "text-[var(--secondary)]"}`}>
                    {cov.length === 0 ? "미배정" : cov.join(", ")}
                  </span>
                </div>
              );
            })}
          </div>
        </div>
      )}

      <div>
        <div className="flex items-center justify-between mb-2">
          <h2 className="text-sm font-semibold">
            하위 작업 ({data.tasks_done}/{data.tasks_total})
          </h2>
          <button
            type="button"
            onClick={() => ctx.host.openCreate("task", { meta: { spec: data.id } })}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg text-xs font-semibold text-[var(--blue)] hover:bg-[var(--selected)]"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>작업 추가</span>
          </button>
        </div>
        {tasks.length > 0 ? (
          <div className="divide-y divide-[var(--border)]">
            {tasks.map((t) => (
              <a
                key={t.path}
                href={docHref(t.path)}
                onClick={spaClick(() => ctx.host.selectDoc(t.path))}
                className="w-full flex items-center gap-2.5 py-2.5 px-1 text-left text-[13px] hover:bg-[var(--hover)] rounded-lg"
              >
                <TaskStatusIcon status={t.status} />
                <span className={`flex-1 truncate ${t.status === "done" ? "line-through text-[var(--tertiary)]" : ""}`}>
                  {t.title || t.id}
                </span>
                {t.check_total > 0 && (
                  <span className="text-xs text-[var(--tertiary)] tabular-nums">
                    {t.check_done}/{t.check_total}
                  </span>
                )}
              </a>
            ))}
          </div>
        ) : (
          <p className="text-xs text-[var(--tertiary)] py-2">작업 없음</p>
        )}
      </div>
    </div>
  );
};

export const specPlugin: WebPlugin = {
  name: "spec",
  match: (doc) => doc.type.toLowerCase() === "spec",
  views: [
    {
      id: "specs",
      title: "스펙 & 작업",
      render: (ctx) => <SpecsBoardView ctx={ctx} />,
    },
  ],
  sidebarSections: [
    {
      id: "specs",
      title: "스펙 & 작업",
      viewId: "specs",
      createKind: "spec",
      shouldShow: (space) => space !== "" && space !== "shared",
      render: (ctx) => <SpecSidebarSectionBody ctx={ctx} />,
    },
  ],
  docView: {
    showVerify: true,
    getId: (_doc, inspect) => (inspect?.data as SpecInspectData | undefined)?.id,
    statusOptions: () => ["draft", "active", "deprecated"],
    renderHeaderActions: (ctx) => <SpecHeaderActions ctx={ctx} />,
    renderMetaBadges: (ctx) => {
      const data = ctx.inspect?.data as SpecInspectData | undefined;
      if (!data || !data.tasks_total) return null;
      return (
        <div className="inline-flex items-center gap-1.5 text-[var(--secondary)] tabular-nums">
          <span className="text-[var(--tertiary)]">작업</span>
          <span>
            {data.tasks_done}/{data.tasks_total}
          </span>
        </div>
      );
    },
    renderAfterBody: (ctx) => <SpecAfterBody ctx={ctx} />,
  },
  createTemplates: [
    {
      kind: "spec",
      label: "새 스펙",
      titlePlaceholder: "스펙 제목",
      pathLabel: "슬러그 ID (선택)",
      pathPlaceholder: "예: web-redesign",
      bodyLabel: "의도 (선택)",
      buildRequest: ({ space, title, relPath, body }) => {
        const slug = relPath.trim() ? relPath.trim().replace(/^specs\//, "").replace(/\/spec\.md$/i, "").replace(/\.md$/i, "") : slugifyId(title);
        const docPath = `specs/${slug}/spec.md`;
        const lines = [`# ${title}`];
        lines.push("", "## 의도", body.trim() || "");
        lines.push("", "## 요구사항", "");
        lines.push("", "## 설계 결정", "");
        lines.push("", "## 미정 사항", "(없음)");
        lines.push("", "## 검증 기준", "");
        return {
          space,
          path: docPath,
          type: "spec",
          title,
          status: "draft",
          body: lines.join("\n"),
          meta: { "x-id": slug },
          by: "human",
        };
      },
    },
  ],
};
