import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  BookOpen,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ChevronsUpDown,
  Circle,
  CircleDashed,
  CircleDot,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  HelpCircle,
  Inbox,
  Layers,
  LayoutGrid,
  Monitor,
  Moon,
  MoreHorizontal,
  PanelLeftClose,
  Plus,
  Search,
  Star,
  Sun,
  Trash2,
  XCircle,
} from "lucide-react";
import type { OverviewSpace, SpecGroup, Task, ThemeChoice, TreeNode, WorkspaceTree } from "../types";
import { docHref, spaceHref, spaClick, viewHref } from "../nav";

export type NavView = "overview" | "doc" | "specs" | "attention" | "skills" | "help";

interface SidebarProps {
  spaces: OverviewSpace[];
  activeSpace: string;
  tree: WorkspaceTree | null;
  loadingTree: boolean;
  activeView: NavView;
  activeDocPath: string;
  attentionCount: number;
  theme: ThemeChoice;
  onSelectSpace: (space: string) => void;
  onSelectDoc: (path: string) => void;
  onSelectView: (view: NavView) => void;
  onOpenSearch: () => void;
  onOpenCreate: (kind: "doc" | "folder" | "spec" | "task", opts?: { folder?: string; specId?: string }) => void;
  onDeleteDoc: (path: string, label: string) => void;
  onDeleteFolder: (path: string, name: string, docCount?: number) => void;
  onCycleTheme: () => void;
  onCollapseDesktop?: () => void;
  onCloseMobile?: () => void;
}

function statusDotColor(status?: string, demoted?: boolean, trust?: string): string {
  if (demoted) return "bg-amber-500";
  switch (status) {
    case "done":
      return "bg-emerald-500";
    case "doing":
      return "bg-indigo-500";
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
      return <CircleDot className={`${className} text-indigo-500`} />;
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
  attentionCount,
  theme,
  onSelectSpace,
  onSelectDoc,
  onSelectView,
  onOpenSearch,
  onOpenCreate,
  onDeleteDoc,
  onDeleteFolder,
  onCycleTheme,
  onCollapseDesktop,
  onCloseMobile,
}) => {
  const [expandedFolders, setExpandedFolders] = useState<Record<string, boolean>>({});
  const [expandedSpecs, setExpandedSpecs] = useState<Record<string, boolean>>({});
  const [showKnowledge, setShowKnowledge] = useState(true);
  const [showSpecs, setShowSpecs] = useState(true);
  const [showClosedSpecs, setShowClosedSpecs] = useState(false);
  const [contextMenu, setContextMenu] = useState<{
    kind: "folder" | "doc";
    path: string;
    name: string;
    relFolder?: string;
    docCount?: number;
    x: number;
    y: number;
  } | null>(null);
  const contextMenuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!contextMenu) return;
    const onDown = (e: MouseEvent) => {
      if (contextMenuRef.current && !contextMenuRef.current.contains(e.target as Node)) {
        setContextMenu(null);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setContextMenu(null);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [contextMenu]);

  const openMenuAt = (
    item: { kind: "folder" | "doc"; path: string; name: string; relFolder?: string; docCount?: number },
    x: number,
    y: number
  ) => {
    const clampedX = Math.max(8, Math.min(x, window.innerWidth - 176));
    const clampedY = Math.max(8, Math.min(y, window.innerHeight - 168));
    setContextMenu({ ...item, x: clampedX, y: clampedY });
  };
  const [showOrphans, setShowOrphans] = useState(false);
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const [spaceFilter, setSpaceFilter] = useState("");
  const [pinnedSpaces, setPinnedSpaces] = useState<string[]>(() => {
    try {
      const raw = localStorage.getItem("ctm-pinned-spaces");
      return raw ? (JSON.parse(raw) as string[]) : [];
    } catch {
      return [];
    }
  });
  const [recentSpaces, setRecentSpaces] = useState<string[]>(() => {
    try {
      const raw = localStorage.getItem("ctm-recent-spaces");
      return raw ? (JSON.parse(raw) as string[]) : [];
    } catch {
      return [];
    }
  });
  const switcherRef = useRef<HTMLDivElement>(null);
  const filterInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!activeSpace) return;
    setRecentSpaces((prev) => {
      const next = [activeSpace, ...prev.filter((id) => id !== activeSpace)].slice(0, 5);
      try {
        localStorage.setItem("ctm-recent-spaces", JSON.stringify(next));
      } catch {}
      return next;
    });
  }, [activeSpace]);

  useEffect(() => {
    if (!switcherOpen) return;
    setSpaceFilter("");
    setTimeout(() => filterInputRef.current?.focus(), 10);
    const onDocClick = (e: MouseEvent) => {
      if (switcherRef.current && !switcherRef.current.contains(e.target as Node)) {
        setSwitcherOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setSwitcherOpen(false);
    };
    document.addEventListener("mousedown", onDocClick);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDocClick);
      document.removeEventListener("keydown", onKey);
    };
  }, [switcherOpen]);

  const togglePin = (id: string) => {
    setPinnedSpaces((prev) => {
      const next = prev.includes(id) ? prev.filter((x) => x !== id) : [id, ...prev];
      try {
        localStorage.setItem("ctm-pinned-spaces", JSON.stringify(next));
      } catch {}
      return next;
    });
  };

  const spaceMap = useMemo(() => {
    const map = new Map<string, OverviewSpace>();
    for (const s of spaces) map.set(s.id, s);
    return map;
  }, [spaces]);

  const filteredSpaces = useMemo(() => {
    const q = spaceFilter.trim().toLowerCase();
    if (!q) return spaces;
    return spaces.filter((s) => s.id.toLowerCase().includes(q));
  }, [spaces, spaceFilter]);

  const pinnedList = useMemo(
    () => pinnedSpaces.map((id) => spaceMap.get(id)).filter((s): s is OverviewSpace => Boolean(s)),
    [pinnedSpaces, spaceMap],
  );

  const recentList = useMemo(
    () =>
      recentSpaces
        .filter((id) => !pinnedSpaces.includes(id))
        .map((id) => spaceMap.get(id))
        .filter((s): s is OverviewSpace => Boolean(s)),
    [recentSpaces, pinnedSpaces, spaceMap],
  );

  const renderSpaceRow = (s: OverviewSpace) => {
    const isPinned = pinnedSpaces.includes(s.id);
    const isCurrent = activeSpace === s.id;
    return (
      <div
        key={s.id}
        className={`flex items-center gap-1 rounded-md px-1.5 py-1 text-xs transition-colors ${
          isCurrent
            ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
            : "text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
        }`}
      >
        <a
          href={spaceHref(s.id)}
          onClick={spaClick(() => {
            setSwitcherOpen(false);
            onSelectSpace(s.id);
            onCloseMobile?.();
          })}
          className="flex items-center gap-1.5 flex-1 min-w-0 py-0.5"
        >
          <Folder className="w-3.5 h-3.5 text-zinc-400 shrink-0" />
          <span className="truncate flex-1">{s.id === "shared" ? "shared (공용)" : s.id}</span>
          {s.attention > 0 && (
            <span className="text-[10px] px-1.5 py-0.2 rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300 tabular-nums shrink-0">
              {s.attention}
            </span>
          )}
        </a>
        <button
          type="button"
          aria-label={isPinned ? `${s.id} 고정 해제` : `${s.id} 고정`}
          onClick={(e) => {
            e.stopPropagation();
            togglePin(s.id);
          }}
          className={`p-1 rounded hover:bg-zinc-200 dark:hover:bg-zinc-700 shrink-0 ${
            isPinned ? "text-amber-500" : "text-zinc-300 dark:text-zinc-600"
          }`}
        >
          <Star className="w-3 h-3" fill={isPinned ? "currentColor" : "none"} />
        </button>
      </div>
    );
  };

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
      const folderItem = {
        kind: "folder" as const,
        path: node.path,
        name: node.name,
        relFolder,
        docCount: node.doc_count,
      };
      return (
        <div key={node.path}>
          <div
            className="group flex items-center gap-1 pr-1 py-1 rounded-md text-[13px] text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800/70 cursor-pointer select-none"
            style={{ paddingLeft: `${padLeft}px` }}
            onClick={() => toggleFolder(node.path)}
            onContextMenu={(e) => {
              e.preventDefault();
              openMenuAt(folderItem, e.clientX, e.clientY);
            }}
          >
            {open ? (
              <ChevronDown className="w-3.5 h-3.5 text-zinc-400 shrink-0" />
            ) : (
              <ChevronRight className="w-3.5 h-3.5 text-zinc-400 shrink-0" />
            )}
            {open ? (
              <FolderOpen className="w-3.5 h-3.5 text-indigo-500/80 dark:text-indigo-400/80 shrink-0" />
            ) : (
              <Folder className="w-3.5 h-3.5 text-zinc-400 dark:text-zinc-500 shrink-0" />
            )}
            <span className="truncate flex-1 font-medium">{node.name}</span>
            {typeof node.doc_count === "number" && (
              <span className="text-[11px] text-zinc-400 dark:text-zinc-500 tabular-nums shrink-0">
                {node.doc_count}
              </span>
            )}
            <button
              type="button"
              aria-label={`${node.name} 폴더 메뉴`}
              onClick={(e) => {
                e.stopPropagation();
                const rect = e.currentTarget.getBoundingClientRect();
                openMenuAt(folderItem, rect.left, rect.bottom + 4);
              }}
              className="flex items-center justify-center w-5 h-5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-700 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200 shrink-0 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100 transition-opacity"
            >
              <MoreHorizontal className="w-3.5 h-3.5" />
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
    const bareName = node.name.replace(/\.(md|markdown)$/i, "");
    const showTitle = Boolean(node.title && node.title !== node.name && node.title !== bareName);
    const docItem = {
      kind: "doc" as const,
      path: node.path,
      name: node.title || node.name,
    };
    return (
      <div
        key={node.path}
        onContextMenu={(e) => {
          e.preventDefault();
          openMenuAt(docItem, e.clientX, e.clientY);
        }}
        className={`group flex items-center gap-0.5 pr-1 rounded-md transition-colors ${
          isActive
            ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
            : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800/70 hover:text-zinc-900 dark:hover:text-zinc-100"
        }`}
      >
        <a
          href={docHref(node.path, activeSpace)}
          onClick={spaClick(() => handleDocClick(node.path))}
          style={{ paddingLeft: `${padLeft + 14}px` }}
          className="flex items-center gap-1.5 flex-1 min-w-0 py-1 text-left text-[13px]"
        >
          <FileText className={`w-3.5 h-3.5 shrink-0 ${isActive ? "text-indigo-500" : "text-zinc-400 dark:text-zinc-500"}`} />
          <span className={`truncate shrink-0 max-w-[65%] ${isDeprecated ? "line-through opacity-60" : ""}`}>
            {node.name}
          </span>
          {showTitle && (
            <span className="truncate flex-1 min-w-0 text-[11px] text-zinc-400 dark:text-zinc-500 text-right">
              {node.title}
            </span>
          )}
          {(node.demoted || node.status === "draft") && (
            <span
              className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotColor(node.status, node.demoted, node.trust)}`}
            />
          )}
        </a>
        <button
          type="button"
          aria-label={`${node.name} 문서 메뉴`}
          onClick={(e) => {
            e.stopPropagation();
            const rect = e.currentTarget.getBoundingClientRect();
            openMenuAt(docItem, rect.left, rect.bottom + 4);
          }}
          className="flex items-center justify-center w-5 h-5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-700 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200 shrink-0 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100 transition-opacity"
        >
          <MoreHorizontal className="w-3.5 h-3.5" />
        </button>
      </div>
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
          className={`flex items-center gap-1 pl-2 pr-1 py-1 rounded-md text-[13px] transition-colors ${
            isSpecActive
              ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
              : "text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800/70"
          }`}
        >
          <button
            type="button"
            aria-label={open ? "작업 접기" : "작업 펼치기"}
            onClick={() => toggleSpec(sp.id)}
            className="p-0.5 rounded hover:bg-zinc-200/80 dark:hover:bg-zinc-700/80 text-zinc-400 shrink-0"
          >
            {open ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
          </button>
          <a
            href={docHref(sp.path, activeSpace)}
            onClick={spaClick(() => handleDocClick(sp.path))}
            className="flex items-center gap-1.5 flex-1 min-w-0 text-left"
          >
            <span className={`w-2 h-2 rounded-full shrink-0 ${statusDotColor(sp.status, sp.demoted, sp.trust)}`} />
            <span className={`truncate flex-1 ${sp.status === "deprecated" ? "line-through opacity-60" : ""}`}>
              {sp.title || sp.id}
            </span>
          </a>
          {totalTasks > 0 && (
            <span className="text-[11px] px-1.5 py-0.2 rounded-full bg-zinc-100 dark:bg-zinc-800 text-zinc-500 dark:text-zinc-400 tabular-nums shrink-0">
              {doneTasks}/{totalTasks}
            </span>
          )}
          <button
            type="button"
            aria-label="이 스펙에 작업 추가"
            onClick={(e) => {
              e.stopPropagation();
              onOpenCreate("task", { specId: sp.id });
            }}
            className="flex items-center justify-center w-5 h-5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-700 text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200 shrink-0"
          >
            <Plus className="w-3 h-3" />
          </button>
        </div>
        {open && (
          <div className="ml-4 pl-2 border-l border-zinc-200 dark:border-zinc-800 my-0.5 space-y-0.5">
            {grp.tasks.length === 0 ? (
              <div className="px-2 py-1 text-[12px] text-zinc-400 dark:text-zinc-500 flex items-center justify-between">
                <span>작업 없음</span>
                <button
                  type="button"
                  onClick={() => onOpenCreate("task", { specId: sp.id })}
                  className="text-indigo-600 dark:text-indigo-400 hover:underline"
                >
                  + 추가
                </button>
              </div>
            ) : (
              grp.tasks.map((task: Task) => {
                const isTaskActive = activeView === "doc" && activeDocPath === task.path;
                return (
                  <a
                    key={task.path}
                    href={docHref(task.path, activeSpace)}
                    onClick={spaClick(() => handleDocClick(task.path))}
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

  const ThemeIcon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;

  return (
    <aside className="flex flex-col h-full bg-zinc-50 dark:bg-zinc-900 border-r border-zinc-200 dark:border-zinc-800 select-none">
      <div className="p-2.5 border-b border-zinc-200/80 dark:border-zinc-800 space-y-2">
        <div className="flex items-center gap-1.5" ref={switcherRef}>
          <a
            href={viewHref("overview")}
            onClick={spaClick(() => handleViewClick("overview"))}
            className="px-1.5 py-1 rounded-md hover:bg-zinc-200/60 dark:hover:bg-zinc-800 transition-colors font-bold text-sm tracking-tight shrink-0"
          >
            CTM
          </a>
          <div className="relative flex-1 min-w-0">
            <button
              type="button"
              aria-label="워크스페이스 선택"
              aria-expanded={switcherOpen}
              onClick={() => setSwitcherOpen((v) => !v)}
              className="w-full flex items-center justify-between gap-1 px-2 py-1.5 rounded-md text-xs font-medium text-zinc-800 dark:text-zinc-200 hover:bg-zinc-200/60 dark:hover:bg-zinc-800 transition-colors"
            >
              <span className="truncate">
                {activeSpace ? (activeSpace === "shared" ? "shared (공용)" : activeSpace) : "워크스페이스"}
              </span>
              <ChevronsUpDown className="w-3.5 h-3.5 text-zinc-400 shrink-0" />
            </button>
            {switcherOpen && (
              <div className="absolute left-0 right-0 mt-1 z-30 rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-xl overflow-hidden">
                <div className="p-2 border-b border-zinc-100 dark:border-zinc-800">
                  <input
                    ref={filterInputRef}
                    type="text"
                    value={spaceFilter}
                    onChange={(e) => setSpaceFilter(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && filteredSpaces.length > 0) {
                        e.preventDefault();
                        setSwitcherOpen(false);
                        onSelectSpace(filteredSpaces[0].id);
                        onCloseMobile?.();
                      }
                    }}
                    placeholder="워크스페이스 검색..."
                    className="w-full px-2 py-1 text-xs rounded-md bg-zinc-100 dark:bg-zinc-800 text-zinc-900 dark:text-zinc-100 focus:outline-none"
                  />
                </div>
                <div className="max-h-72 overflow-y-auto thin-scroll p-1.5 space-y-2">
                  {!spaceFilter.trim() && (
                    <a
                      href={viewHref("overview")}
                      onClick={spaClick(() => {
                        setSwitcherOpen(false);
                        handleViewClick("overview");
                      })}
                      className={`block px-2 py-1.5 rounded-md text-xs ${
                        !activeSpace
                          ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300 font-medium"
                          : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-100 dark:hover:bg-zinc-800"
                      }`}
                    >
                      전체 워크스페이스
                    </a>
                  )}
                  {spaceFilter.trim() ? (
                    filteredSpaces.length === 0 ? (
                      <div className="px-2 py-4 text-center text-xs text-zinc-400">결과 없음</div>
                    ) : (
                      <div className="space-y-0.5">{filteredSpaces.map(renderSpaceRow)}</div>
                    )
                  ) : (
                    <>
                      {pinnedList.length > 0 && (
                        <div>
                          <div className="px-2 pb-0.5 text-[10.5px] font-semibold text-zinc-400">고정</div>
                          <div className="space-y-0.5">{pinnedList.map(renderSpaceRow)}</div>
                        </div>
                      )}
                      {recentList.length > 0 && (
                        <div>
                          <div className="px-2 pb-0.5 text-[10.5px] font-semibold text-zinc-400">최근</div>
                          <div className="space-y-0.5">{recentList.map(renderSpaceRow)}</div>
                        </div>
                      )}
                      <div>
                        <div className="px-2 pb-0.5 text-[10.5px] font-semibold text-zinc-400">전체</div>
                        <div className="space-y-0.5">{spaces.map(renderSpaceRow)}</div>
                      </div>
                    </>
                  )}
                </div>
              </div>
            )}
          </div>
          {onCollapseDesktop && (
            <button
              type="button"
              onClick={onCollapseDesktop}
              title="사이드바 숨기기"
              aria-label="사이드바 숨기기"
              className="hidden md:flex items-center justify-center p-1.5 rounded-md text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200 hover:bg-zinc-200/60 dark:hover:bg-zinc-800 transition-colors shrink-0"
            >
              <PanelLeftClose className="w-4 h-4" />
            </button>
          )}
        </div>
        <button
          type="button"
          onClick={onOpenSearch}
          className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-xs text-zinc-500 dark:text-zinc-400 bg-zinc-100/80 dark:bg-zinc-800/80 hover:bg-zinc-200/70 dark:hover:bg-zinc-800 transition-colors"
        >
          <Search className="w-3.5 h-3.5 shrink-0" />
          <span className="flex-1 text-left">검색</span>
          <kbd className="text-[10px] px-1.5 py-0.5 rounded bg-white/80 dark:bg-zinc-700 text-zinc-500 dark:text-zinc-300 font-mono">
            ⌘K
          </kbd>
        </button>
      </div>

      <div className="flex-1 overflow-y-auto thin-scroll px-2 py-2.5 space-y-4">
        {!activeSpace ? (
          <div className="space-y-0.5">
            {spaces.map((s) => (
              <a
                key={s.id}
                href={spaceHref(s.id)}
                onClick={spaClick(() => {
                  onSelectSpace(s.id);
                  onCloseMobile?.();
                })}
                className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-left text-[13px] text-zinc-700 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800/70"
              >
                <Folder className="w-3.5 h-3.5 text-zinc-400 shrink-0" />
                <span className="truncate flex-1">{s.id === "shared" ? "shared (공용)" : s.id}</span>
                <span className="text-[11px] text-zinc-400 tabular-nums">{s.docs}</span>
              </a>
            ))}
          </div>
        ) : (
          <>
            <div>
              <div className="flex items-center justify-between px-1.5 mb-1">
                <button
                  type="button"
                  onClick={() => setShowKnowledge((v) => !v)}
                  className="flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-500 dark:text-zinc-400 hover:text-zinc-800 dark:hover:text-zinc-200"
                >
                  {showKnowledge ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                  <BookOpen className="w-3 h-3" />
                  <span>지식</span>
                </button>
                <div className="flex items-center gap-0.5">
                  <button
                    type="button"
                    aria-label="새 폴더"
                    onClick={() => onOpenCreate("folder")}
                    className="p-0.5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-800 text-zinc-500"
                  >
                    <FolderPlus className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    aria-label="새 지식 문서"
                    onClick={() => onOpenCreate("doc")}
                    className="p-0.5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-800 text-zinc-500"
                  >
                    <Plus className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
              {showKnowledge && (
                <div className="space-y-0.5">
                  {loadingTree && !tree ? (
                    <div className="px-3 py-2 text-xs text-zinc-400">불러오는 중</div>
                  ) : tree && tree.knowledge.length > 0 ? (
                    tree.knowledge.map((node) => renderKnowledgeNode(node, 0))
                  ) : (
                    <div className="px-3 py-1.5 text-xs text-zinc-400">문서 없음</div>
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
                      className="text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200"
                      aria-label="스펙 목록 접기/펼치기"
                    >
                      {showSpecs ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                    </button>
                    <a
                      href={viewHref("specs", activeSpace)}
                      onClick={spaClick(() => handleViewClick("specs"))}
                      className={`flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wider transition-colors ${
                        activeView === "specs"
                          ? "text-indigo-600 dark:text-indigo-400"
                          : "text-zinc-500 dark:text-zinc-400 hover:text-zinc-800 dark:hover:text-zinc-200"
                      }`}
                    >
                      <LayoutGrid className="w-3 h-3" />
                      <span>스펙 & 작업</span>
                    </a>
                  </div>
                  <button
                    type="button"
                    title="새 스펙"
                    aria-label="새 스펙"
                    onClick={() => onOpenCreate("spec")}
                    className="p-0.5 rounded hover:bg-zinc-200 dark:hover:bg-zinc-800 text-zinc-500"
                  >
                    <Plus className="w-3.5 h-3.5" />
                  </button>
                </div>
                {showSpecs && (
                  <div className="space-y-0.5">
                    {activeSpecs.length === 0 && closedSpecs.length === 0 ? (
                      <div className="px-3 py-1.5 text-xs text-zinc-400">스펙 없음</div>
                    ) : (
                      <>
                        {activeSpecs.map(renderSpecGroup)}
                        {closedSpecs.length > 0 && (
                          <div className="pt-1">
                            <button
                              type="button"
                              onClick={() => setShowClosedSpecs((v) => !v)}
                              className="w-full flex items-center gap-1.5 px-2 py-1 text-[11.5px] text-zinc-400 dark:text-zinc-500 hover:text-zinc-600 dark:hover:text-zinc-300"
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
                          className="w-full flex items-center gap-1.5 px-2 py-1 text-[11.5px] text-zinc-400 dark:text-zinc-500 hover:text-zinc-600 dark:hover:text-zinc-300"
                        >
                          {showOrphans ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                          <span>미연결 작업 ({tree.orphan_tasks.length})</span>
                        </button>
                        {showOrphans && (
                          <div className="space-y-0.5 mt-0.5 pl-2">
                            {tree.orphan_tasks.map((task) => {
                              const isTaskActive = activeView === "doc" && activeDocPath === task.path;
                              return (
                                <a
                                  key={task.path}
                                  href={docHref(task.path, activeSpace)}
                                  onClick={spaClick(() => handleDocClick(task.path))}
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
                )}
              </div>
            )}
          </>
        )}
      </div>

      <div className="p-2 border-t border-zinc-200 dark:border-zinc-800 flex items-center justify-between gap-1">
        <div className="flex items-center gap-0.5">
          <a
            href={viewHref("attention", activeSpace)}
            onClick={spaClick(() => handleViewClick("attention"))}
            className={`relative flex items-center gap-1.5 px-2 py-1.5 rounded-md text-xs font-medium transition-colors ${
              activeView === "attention"
                ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-200/60 dark:hover:bg-zinc-800"
            }`}
            title="확인"
          >
            <Inbox className="w-3.5 h-3.5" />
            <span>확인</span>
            {attentionCount > 0 && (
              <span className="px-1.5 py-0.2 text-[10px] font-semibold rounded-full bg-amber-500 text-white tabular-nums">
                {attentionCount}
              </span>
            )}
          </a>
          <a
            href={viewHref("skills", activeSpace)}
            onClick={spaClick(() => handleViewClick("skills"))}
            className={`flex items-center gap-1 px-2 py-1.5 rounded-md text-xs font-medium transition-colors ${
              activeView === "skills"
                ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                : "text-zinc-600 dark:text-zinc-400 hover:bg-zinc-200/60 dark:hover:bg-zinc-800"
            }`}
            title="스킬"
          >
            <Layers className="w-3.5 h-3.5" />
            <span>스킬</span>
          </a>
        </div>
        <div className="flex items-center gap-0.5">
          <a
            href={viewHref("help", activeSpace)}
            onClick={spaClick(() => handleViewClick("help"))}
            className={`p-1.5 rounded-md transition-colors ${
              activeView === "help"
                ? "bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300"
                : "text-zinc-500 hover:bg-zinc-200/60 dark:hover:bg-zinc-800"
            }`}
            title="도움말"
            aria-label="도움말"
          >
            <HelpCircle className="w-3.5 h-3.5" />
          </a>
          <button
            type="button"
            onClick={onCycleTheme}
            className="p-1.5 rounded-md text-zinc-500 hover:bg-zinc-200/60 dark:hover:bg-zinc-800 transition-colors"
            title={`테마: ${theme}`}
            aria-label="테마 전환"
          >
            <ThemeIcon className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {contextMenu && (
        <div
          ref={contextMenuRef}
          role="menu"
          aria-label={`${contextMenu.name} 작업 메뉴`}
          style={{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }}
          className="fixed z-50 w-40 py-1 rounded-lg bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-700 shadow-lg text-xs"
        >
          {contextMenu.kind === "folder" && (
            <>
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  const rel = contextMenu.relFolder || "";
                  setContextMenu(null);
                  onOpenCreate("doc", { folder: rel });
                }}
                className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-zinc-700 dark:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                <Plus className="w-3.5 h-3.5 text-zinc-400" />
                <span>새 문서</span>
              </button>
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  const rel = contextMenu.relFolder || "";
                  setContextMenu(null);
                  onOpenCreate("folder", { folder: rel });
                }}
                className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-zinc-700 dark:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                <FolderPlus className="w-3.5 h-3.5 text-zinc-400" />
                <span>새 폴더</span>
              </button>
              <div className="my-1 border-t border-zinc-200 dark:border-zinc-800" />
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  const { path, name, docCount } = contextMenu;
                  setContextMenu(null);
                  onDeleteFolder(path, name, docCount);
                }}
                className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/10"
              >
                <Trash2 className="w-3.5 h-3.5" />
                <span>폴더 삭제</span>
              </button>
            </>
          )}
          {contextMenu.kind === "doc" && (
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                const { path, name } = contextMenu;
                setContextMenu(null);
                onDeleteDoc(path, name);
              }}
              className="w-full flex items-center gap-2 px-3 py-1.5 text-left text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/10"
            >
              <Trash2 className="w-3.5 h-3.5" />
              <span>문서 삭제</span>
            </button>
          )}
        </div>
      )}
    </aside>
  );
};
