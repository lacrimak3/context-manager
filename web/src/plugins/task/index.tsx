import React from "react";
import { CheckCircle2, Circle, CircleDashed, CircleDot, XCircle } from "lucide-react";
import { apiPost } from "../../api";
import { docHref, spaClick } from "../../nav";
import type { PluginDocContext, WebPlugin } from "../types";
import { SpecCreateExtra } from "./SpecCreateExtra";

export interface TaskInspectData {
  id: string;
  path: string;
  title: string;
  status: string;
  priority: string;
  owner?: string;
  spec?: string;
  spec_path?: string;
  covers?: string[];
  depends_on?: string[];
  open_deps?: string[];
  dep_tasks?: { id: string; title: string; status: string; path?: string }[];
  blocked?: boolean;
  frontier?: boolean;
  check_done: number;
  check_total: number;
  checks?: { index: number; checked: boolean; text: string }[];
}

export function TaskStatusIcon({ status, className = "w-3.5 h-3.5 shrink-0" }: { status: string; className?: string }) {
  switch (status) {
    case "done":
      return <CheckCircle2 className={`${className} text-emerald-500`} />;
    case "doing":
      return <CircleDot className={`${className} text-indigo-500`} />;
    case "waiting":
      return <CircleDashed className={`${className} text-amber-500`} />;
    case "deprecated":
      return <XCircle className={`${className} text-zinc-400`} />;
    default:
      return <Circle className={`${className} text-zinc-400`} />;
  }
}

function taskData(ctx: PluginDocContext): TaskInspectData | undefined {
  return ctx.inspect?.data as TaskInspectData | undefined;
}

function slugifyId(title: string): string {
  return title
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9가-힣_-]+/g, "-")
    .replace(/^-+|-+$/g, "") || "task";
}

function findDoneListItems(root: HTMLElement): { li: Element; box: HTMLInputElement | null }[] {
  const headings = Array.from(root.querySelectorAll("h1, h2"));
  const doneHeading = headings.find((h) => h.tagName === "H2" && h.textContent?.trim() === "완료 조건");
  if (!doneHeading) return [];
  const items: { li: Element; box: HTMLInputElement | null }[] = [];
  for (let el = doneHeading.nextElementSibling; el && el.tagName !== "H1" && el.tagName !== "H2"; el = el.nextElementSibling) {
    if (el.tagName === "UL" || el.tagName === "OL") {
      for (const child of Array.from(el.children)) {
        if (child.tagName === "LI") {
          const box =
            child.querySelector<HTMLInputElement>(':scope > input[type="checkbox"]') ||
            child.querySelector<HTMLInputElement>(':scope > p > input[type="checkbox"]');
          items.push({ li: child, box });
        }
      }
    }
  }
  return items;
}

const TaskHeaderActions: React.FC<{ ctx: PluginDocContext }> = ({ ctx }) => {
  const { doc, host } = ctx;
  const toggleDone = async () => {
    try {
      if (doc.status === "done") {
        await apiPost("doc-update", { path: doc.path, status: "todo", base: doc.base, by: "human" });
        host.toast("작업을 다시 열었습니다");
      } else {
        await apiPost("doc-update", { path: doc.path, status: "done", base: doc.base, by: "human" });
        host.toast("작업을 완료했습니다");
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

export const taskPlugin: WebPlugin = {
  name: "task",
  match: (doc) => doc.type.toLowerCase() === "task",
  decorateNode: (node) => {
    if (node.kind !== "doc" || node.type?.toLowerCase() !== "task") return null;
    return {
      icon: <TaskStatusIcon status={node.status || "todo"} />,
      strikethrough: node.status === "done" || node.status === "deprecated",
    };
  },
  docView: {
    showVerify: false,
    getId: (_doc, inspect) => (inspect?.data as TaskInspectData | undefined)?.id,
    statusOptions: () => ["todo", "doing", "waiting", "review", "deprecated"],
    renderHeaderActions: (ctx) => <TaskHeaderActions ctx={ctx} />,
    renderMetaBadges: (ctx) => {
      const data = taskData(ctx);
      if (!data) return null;
      return (
        <>
          {data.blocked && data.status !== "done" && data.status !== "deprecated" && (
            <span className="text-[11px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-700 dark:text-amber-300">
              blocked
            </span>
          )}
          {data.frontier && (
            <span className="text-[11px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300">
              frontier
            </span>
          )}
          {data.check_total > 0 && (
            <div className="inline-flex items-center gap-1.5 text-[var(--secondary)] tabular-nums">
              <span className="text-[var(--tertiary)]">완료 조건</span>
              <span>
                {data.check_done}/{data.check_total}
              </span>
            </div>
          )}
          {data.dep_tasks && data.dep_tasks.length > 0 && (
            <div className="inline-flex items-center gap-1.5 flex-wrap">
              <span className="text-[var(--tertiary)]">선행</span>
              {data.dep_tasks.map((dep) =>
                dep.path ? (
                  <a
                    key={dep.id}
                    href={docHref(dep.path)}
                    onClick={spaClick(() => ctx.host.selectDoc(dep.path!))}
                    className="text-[var(--blue)] hover:underline"
                  >
                    {dep.id} ({dep.status})
                  </a>
                ) : (
                  <span key={dep.id} className="text-[var(--secondary)]">
                    {dep.id} ({dep.status})
                  </span>
                ),
              )}
            </div>
          )}
        </>
      );
    },
    renderMetaValue: (key, value, ctx) => {
      const data = taskData(ctx);
      if ((key === "x-spec" || key === "spec") && data?.spec_path) {
        return (
          <a
            href={docHref(data.spec_path)}
            onClick={spaClick(() => ctx.host.selectDoc(data.spec_path!))}
            className="text-[var(--blue)] hover:underline"
          >
            {value}
          </a>
        );
      }
      return undefined;
    },
    onProseRendered: (ctx) => {
      const root = ctx.proseRef.current;
      if (!root) return;
      const done = ctx.doc.status === "done";
      for (const item of findDoneListItems(root)) {
        if (!item.box) continue;
        item.box.disabled = done;
        item.box.style.cursor = done ? "" : "pointer";
      }
    },
    onProseClick: async (e, ctx) => {
      const target = e.target as HTMLElement;
      if (target.tagName !== "INPUT" || (target as HTMLInputElement).type !== "checkbox") {
        return false;
      }
      const box = target as HTMLInputElement;
      if (ctx.doc.status === "done") {
        box.checked = !box.checked;
        return true;
      }
      const root = ctx.proseRef.current;
      if (!root) return false;
      const idx = findDoneListItems(root).findIndex((item) => item.box === box);
      if (idx < 0) return false;
      const itemData = taskData(ctx)?.checks?.[idx];
      try {
        await apiPost("plugins/task/check", {
          path: ctx.doc.path,
          base: ctx.doc.base,
          items: [{ index: idx + 1, text: itemData?.text || "" }],
          checked: box.checked,
          by: "human",
        });
        await ctx.host.reloadDoc();
        ctx.host.refreshTree();
      } catch (err) {
        box.checked = !box.checked;
        ctx.host.toast(err instanceof Error ? err.message : "체크 변경에 실패했습니다", "error");
      }
      return true;
    },
  },
  createTemplates: [
    {
      kind: "task",
      label: "새 작업",
      titlePlaceholder: "작업 제목",
      pathLabel: "작업 ID / 경로 (선택)",
      pathPlaceholder: "예: webhook-signature",
      bodyLabel: "목표 (선택)",
      renderExtraFields: (props) => <SpecCreateExtra {...props} />,
      buildRequest: ({ space, title, relPath, body, extra }) => {
        const cleaned = relPath.trim().replace(/^tasks\//, "").replace(/\.md$/i, "");
        const slug = cleaned ? cleaned.split("/").pop() || slugifyId(title) : slugifyId(title);
        const docPath = relPath.trim() && relPath.includes("/") ? relPath.trim() : `tasks/${slug}.md`;
        const meta: Record<string, unknown> = { "x-id": slug };
        if (extra.spec) meta["x-spec"] = extra.spec;
        const lines = [`# ${title}`];
        lines.push("", "## 목표", body.trim() || "");
        lines.push("", "## 완료 조건", "- [ ] ");
        lines.push("", "## 현재 상황", "");
        lines.push("", "## 다음 행동", "");
        return {
          space,
          path: docPath,
          type: "task",
          title,
          status: "todo",
          body: lines.join("\n"),
          meta,
          by: "human",
        };
      },
    },
  ],
};
