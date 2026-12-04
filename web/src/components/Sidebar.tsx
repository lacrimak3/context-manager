import React, { useEffect, useState } from "react";
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Circle,
  CircleDashed,
  CircleDot,
  FileText,
  Folder,
  FolderOpen,
  Plus,
  XCircle,
} from "lucide-react";
import type { OverviewSpace, SpecGroup, Task, TreeNode, WorkspaceTree } from "../types";

export type NavView = "overview" | "doc" | "specs" | "attention" | "skills" | "help";

interface SidebarProps {
  spaces: OverviewSpace[];
  activeSpace: string;
  tree: WorkspaceTree | null;
  loadingTree: boolean;
  activeView: NavView;
  activeDocPath: string;
  onSelectSpace: (space: string) => void;
  onSelectDoc: (path: string) => void;
  onSelectView: (view: NavView) => void;
  onOpenCreate: (kind: "doc" | "spec" | "task", opts?: { folder?: string; specId?: string }) => void;
  onCloseMobile?: () => void;
}

function statusDotColor(status?: string, demoted?: boolean, trust?: string): string {
  if (demoted) return "bg-amber-500";
  switch (status) {
    case "done":
      return "bg-emerald-500";
    case "doing":
      return "bg-blue-500";
    case "waiting":
      return "bg-amber-500";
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

export function TaskStatusIcon({ status, className = "w-3.5 h-3.5 shrink-0" }: { status: string; className?: string }) {
  switch (status) {
    case "done":
      return <CheckCircle2 className={`${className} text-emerald-500`} />;
    case "doing":
      return <CircleDot className={`${className} text-blue-500`} />;
    case "waiting":
      return <CircleDashed className={`${className} text-amber-500`} />;
    case "deprecated":
      return <XCircle className={`${className} text-zinc-400`} />;
    default:
      return <Circle className={`${className} text-zinc-400`} />;
  }
}

function collectAncestorFolders(nodes: TreeNode[], targetPath: string): string[] {
  for (const node of nodes) {
    if (node.kind === "doc" && node.path === targetPath) {
      return [];
    }
    if (node.kind === "folder" && node.children) {
      if (targetPath.startsWith(node.path + "/")) {
        return [node.path, ...collectAncestorFolders(node.children, targetPath)];
      }
    }
  }
  return [];
}

export const Sidebar: React.FC<SidebarProps> = ({
  spaces,
  activeSpace,
  tree,
  loadingTree,
  activeView,
  activeDocPath,
  onSelectSpace,
  onSelectDoc,
  onSelectView,
  onOpenCreate,
  onCloseMobile,
}) => {
  const [expandedFolders, setExpandedFolders] = useState<Record<string, boolean>>({});
  const [expandedSpecs, setExpandedSpecs] = useState<Record<string, boolean>>({});
  const [showKnowledge, setShowKnowledge] = useState(true);
  const [showSpecs, setShowSpecs] = useState(true);
  const [showClosedSpecs, setShowClosedSpecs] = useState(false);
  const [showOrphans, setShowOrphans] = useState(false);

  useEffect(() => {
    if (!tree || !activeDocPath) return;
    const ancestors = collectAncestorFolders(tree.knowledge, activeDocPath);
    if (ancestors.length > 0) {
      setExpandedFolders((prev) => {
        const next = { ...prev };
        let changed = false;
        for (const p of ancestors) {
          if (!next[p]) {
            next[p] = true;
            changed = true;
          }
        }
        return changed ? next : prev;
      });
    }
    for (const grp of tree.specs) {
      if (grp.tasks.some((t) => t.path === activeDocPath)) {
        setExpandedSpecs((prev) => (prev[grp.spec.id] ? prev : { ...prev, [grp.spec.id]: true }));
        if (grp.spec.status === "done" || grp.spec.status === "deprecated") {
          setShowClosedSpecs(true);
        }
      }
    }
  }, [tree, activeDocPath]);

  const toggleFolder = (path: string) => {
    setExpandedFolders((prev) => ({ ...prev, [path]: !prev[path] }));
  };

  const toggleSpec = (id: string) => {
    setExpandedSpecs((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const handleDocClick = (path: string) => {
    onSelectDoc(path);
    onCloseMobile?.();
  };

  const handleViewClick = (view: NavView) => {
    onSelectView(view);
    onCloseMobile?.();
  };

  const activeSpecs: SpecGroup[] = [];
  const closedSpecs: SpecGroup[] = [];
  if (tree) {
    for (const grp of tree.specs) {
      if (grp.spec.status === "done" || grp.spec.status === "deprecated") {
        closedSpecs.push(grp);
      } else {
        activeSpecs.push(grp);
      }
    }
  }

  const renderKnowledgeNode = (node: TreeNode, depth: number) => {
    const padLeft = 10 + depth * 14;
    if (node.kind === "folder") {
      const open = !!expandedFolders[node.path];
      const relFolder = node.path.replace(/^knowledge\/(shared|workspaces\/[^/]+)\/?/, "");
      return (
        <div key={node.path}>
          <div
            className="group flex items-center gap-1.5 pr-1.5 py-1.5 rounded-lg text-[13px] text-[var(--text)] hover:bg-[var(--hover)] cursor-pointer select-none"
            style={{ paddingLeft: `${padLeft}px` }}
            onClick={() => toggleFolder(node.path)}
          >
            {open ? (
              <ChevronDown className="w-3.5 h-3.5 text-[var(--tertiary)] shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-[var(--tertiary)] shrink-0" />
            )}
            {open ? (
              <FolderOpen className="w-3.5 h-3.5 text-[var(--blue)] shrink-0" />
            ) : (
              <Folder className="w-3.5 h-3.5 text-[var(--tertiary)] shrink-0" />
            )}
            <span className="truncate flex-1 font-medium">{node.name}</span>
            {typeof node.doc_count === "number" && (
              <span className="text-[11px] text-[var(--tertiary)] tabular-nums group-hover:hidden">
                {node.doc_count}
              </span>
            )}
            <button
              type="button"
              title="이 폴더에 문서 추가"
              aria-label="이 폴더에 문서 추가"
              onClick={(e) => {
                e.stopPropagation();
                onOpenCreate("doc", { folder: relFolder });
              }}
              className="hidden group-hover:flex items-center justify-center w-5 h-5 rounded hover:bg-[var(--border)] text-[var(--secondary)]"
            >
              <Plus className="w-3 h-3" />
            </button>
          </div>
          {open && node.children && node.children.length > 0 && (
            <div>{node.children.map((child) => renderKnowledgeNode(child, depth + 1))}</div>
          )}
        </div>
      );
    }

    const isActive = activeView === "doc" && activeDocPath === node.path;
    const isDeprecated = node.status === "deprecated";
    return (
      <button
        key={node.path}
        type="button"
        onClick={() => handleDocClick(node.path)}
        style={{ paddingLeft: `${padLeft + 14}px` }}
        className={`w-full flex items-center gap-1.5 pr-2 py-1.5 rounded-lg text-left text-[13px] transition-colors ${
          isActive
            ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
            : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
        }`}
      >
        <FileText className={`w-3.5 h-3.5 shrink-0 ${isActive ? "text-[var(--blue)]" : "text-[var(--tertiary)]"}`} />
        <span className={`truncate flex-1 ${isDeprecated ? "line-through opacity-60" : ""}`}>
          {node.title || node.name}
        </span>
        {(node.demoted || node.status === "draft") && (
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotColor(node.status, node.demoted, node.trust)}`}
            title={node.demoted ? "재확인 필요" : node.status}
          />
        )}
      </button>
    );
  };

  const renderSpecGroup = (grp: SpecGroup) => {
    const sp = grp.spec;
    const open = !!expandedSpecs[sp.id];
    const isSpecActive = activeView === "doc" && activeDocPath === sp.path;
    const doneTasks = grp.tasks.filter((t) => t.status === "done").length;
    const totalTasks = grp.tasks.length;
    return (
      <div key={sp.id}>
        <div
          className={`group flex items-center gap-1 pl-1.5 pr-1.5 py-1.5 rounded-lg text-[13px] transition-colors ${
            isSpecActive
              ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
              : "text-[var(--text)] hover:bg-[var(--hover)]"
          }`}
        >
          <button
            type="button"
            aria-label={open ? "작업 접기" : "작업 펼치기"}
            onClick={() => toggleSpec(sp.id)}
            className="p-0.5 rounded hover:bg-[var(--border)] text-[var(--tertiary)] shrink-0"
          >
            {open ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
          </button>
          <button
            type="button"
            onClick={() => handleDocClick(sp.path)}
            className="flex items-center gap-1.5 flex-1 min-w-0 text-left"
          >
            <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotColor(sp.status, sp.demoted, sp.trust)}`} />
            <span className={`truncate flex-1 ${sp.status === "deprecated" ? "line-through opacity-60" : ""}`}>
              {sp.title || sp.id}
            </span>
          </button>
          {totalTasks > 0 && (
            <span className="text-[11px] text-[var(--tertiary)] tabular-nums shrink-0 group-hover:hidden">
              {doneTasks}/{totalTasks}
            </span>
          )}
          <button
            type="button"
            title="이 스펙에 작업 추가"
            aria-label="이 스펙에 작업 추가"
            onClick={(e) => {
              e.stopPropagation();
              onOpenCreate("task", { specId: sp.id });
            }}
            className="hidden group-hover:flex items-center justify-center w-5 h-5 rounded hover:bg-[var(--border)] text-[var(--secondary)] shrink-0"
          >
            <Plus className="w-3 h-3" />
          </button>
        </div>
        {open && (
          <div className="ml-4 pl-2 border-l border-[var(--border)] my-0.5 space-y-0.5">
            {grp.tasks.length === 0 ? (
              <div className="px-2 py-1 text-[12px] text-[var(--tertiary)] flex items-center justify-between">
                <span>작업 없음</span>
                <button
                  type="button"
                  onClick={() => onOpenCreate("task", { specId: sp.id })}
                  className="text-[var(--blue)] hover:underline"
                >
                  + 추가
                </button>
              </div>
            ) : (
              grp.tasks.map((task: Task) => {
                const isTaskActive = activeView === "doc" && activeDocPath === task.path;
                return (
                  <button
                    key={task.path}
                    type="button"
                    onClick={() => handleDocClick(task.path)}
                    className={`w-full flex items-center gap-1.5 px-2 py-1.5 rounded-lg text-left text-[12.5px] transition-colors ${
                      isTaskActive
                        ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                        : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
                    }`}
                  >
                    <TaskStatusIcon status={task.status} className="w-3.5 h-3.5 shrink-0" />
                    <span className={`truncate flex-1 ${task.status === "done" || task.status === "deprecated" ? "line-through opacity-60" : ""}`}>
                      {task.title || task.id}
                    </span>
                    {task.check_total > 0 && (
                      <span className="text-[10.5px] text-[var(--tertiary)] tabular-nums shrink-0">
                        {task.check_done}/{task.check_total}
                      </span>
                    )}
                  </button>
                );
              })
            )}
          </div>
        )}
      </div>
    );
  };

  return (
    <aside className="flex flex-col h-full bg-[var(--surface-soft)] border-r border-[var(--border)] select-none">
      <div className="px-2.5 py-2 border-b border-[var(--border)]">
        <select
          aria-label="워크스페이스 선택"
          value={activeSpace}
          onChange={(e) => onSelectSpace(e.target.value)}
          className="w-full text-[13px] font-semibold bg-transparent rounded-lg px-2 py-1.5 text-[var(--text)] hover:bg-[var(--hover)] focus:outline-none"
        >
          {spaces.map((s) => (
            <option key={s.id} value={s.id} className="bg-[var(--surface)] text-[var(--text)]">
              {s.id === "shared" ? "shared (공용)" : s.id}
            </option>
          ))}
        </select>
      </div>

      <div className="flex-1 overflow-y-auto thin-scroll px-2 py-3 space-y-5">
        <div>
          <div className="flex items-center justify-between px-1.5 mb-1">
            <button
              type="button"
              onClick={() => setShowKnowledge((v) => !v)}
              className="flex items-center gap-1 text-[11px] font-semibold text-[var(--tertiary)] hover:text-[var(--text)]"
            >
              {showKnowledge ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
              <span>지식</span>
            </button>
            <button
              type="button"
              title="새 지식 문서"
              aria-label="새 지식 문서"
              onClick={() => onOpenCreate("doc")}
              className="p-1 rounded hover:bg-[var(--hover)] text-[var(--tertiary)] hover:text-[var(--text)]"
            >
              <Plus className="w-3.5 h-3.5" />
            </button>
          </div>
          {showKnowledge && (
            <div className="space-y-0.5">
              {loadingTree && !tree ? (
                <div className="px-3 py-2 text-xs text-[var(--tertiary)]">불러오는 중</div>
              ) : tree && tree.knowledge.length > 0 ? (
                tree.knowledge.map((node) => renderKnowledgeNode(node, 0))
              ) : (
                <div className="px-3 py-1.5 text-xs text-[var(--tertiary)]">문서 없음</div>
              )}
            </div>
          )}
        </div>

        {activeSpace !== "shared" && (
          <div>
            <div className="flex items-center justify-between px-1.5 mb-1">
              <div className="flex items-center gap-1">
                <button
                  type="button"
                  onClick={() => setShowSpecs((v) => !v)}
                  className="text-[var(--tertiary)] hover:text-[var(--text)]"
                  aria-label="스펙 목록 접기/펼치기"
                >
                  {showSpecs ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                </button>
                <button
                  type="button"
                  onClick={() => handleViewClick("specs")}
                  className={`text-[11px] font-semibold transition-colors ${
                    activeView === "specs"
                      ? "text-[var(--blue)]"
                      : "text-[var(--tertiary)] hover:text-[var(--text)]"
                  }`}
                >
                  스펙 · 작업
                </button>
              </div>
              <button
                type="button"
                title="새 스펙"
                aria-label="새 스펙"
                onClick={() => onOpenCreate("spec")}
                className="p-1 rounded hover:bg-[var(--hover)] text-[var(--tertiary)] hover:text-[var(--text)]"
              >
                <Plus className="w-3.5 h-3.5" />
              </button>
            </div>
            {showSpecs && (
              <div className="space-y-0.5">
                {activeSpecs.length === 0 && closedSpecs.length === 0 ? (
                  <div className="px-3 py-1.5 text-xs text-[var(--tertiary)]">스펙 없음</div>
                ) : (
                  <>
                    {activeSpecs.map(renderSpecGroup)}
                    {closedSpecs.length > 0 && (
                      <div className="pt-1">
                        <button
                          type="button"
                          onClick={() => setShowClosedSpecs((v) => !v)}
                          className="w-full flex items-center gap-1.5 px-2 py-1 text-[11.5px] text-[var(--tertiary)] hover:text-[var(--text)]"
                        >
                          {showClosedSpecs ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                          <span>완료 · 폐기 ({closedSpecs.length})</span>
                        </button>
                        {showClosedSpecs && <div className="space-y-0.5 mt-0.5">{closedSpecs.map(renderSpecGroup)}</div>}
                      </div>
                    )}
                  </>
                )}
                {tree && tree.orphan_tasks.length > 0 && (
                  <div className="pt-1">
                    <button
                      type="button"
                      onClick={() => setShowOrphans((v) => !v)}
                      className="w-full flex items-center gap-1.5 px-2 py-1 text-[11.5px] text-[var(--tertiary)] hover:text-[var(--text)]"
                    >
                      {showOrphans ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                      <span>미연결 작업 ({tree.orphan_tasks.length})</span>
                    </button>
                    {showOrphans && (
                      <div className="space-y-0.5 mt-0.5 pl-2">
                        {tree.orphan_tasks.map((task) => {
                          const isTaskActive = activeView === "doc" && activeDocPath === task.path;
                          return (
                            <button
                              key={task.path}
                              type="button"
                              onClick={() => handleDocClick(task.path)}
                              className={`w-full flex items-center gap-1.5 px-2 py-1.5 rounded-lg text-left text-[12.5px] ${
                                isTaskActive
                                  ? "bg-[var(--selected)] text-[var(--blue)] font-medium"
                                  : "text-[var(--secondary)] hover:bg-[var(--hover)]"
                              }`}
                            >
                              <TaskStatusIcon status={task.status} />
                              <span className="truncate flex-1">{task.title || task.id}</span>
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}
          </div>
        )}
      </div>
    </aside>
  );
};
