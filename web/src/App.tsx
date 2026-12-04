import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  BookOpen,
  CheckSquare,
  Layers,
  Menu,
  Monitor,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Sun,
  X,
} from "lucide-react";
import { apiGet } from "./api";
import { DocView } from "./components/DocView";
import { CommandPalette, CreateModal } from "./components/Modals";
import { AttentionView, HelpView, OverviewView, SkillsView } from "./components/OtherViews";
import { Sidebar, type NavView } from "./components/Sidebar";
import { SpecsBoardView } from "./components/SpecsBoardView";
import type { OverviewData, ThemeChoice, TreeNode, WorkspaceTree } from "./types";

function applyTheme(choice: ThemeChoice) {
  try {
    localStorage.setItem("ctm-theme", choice);
  } catch {}
  document.documentElement.dataset.theme = choice;
  const dark =
    choice === "dark" ||
    (choice === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.classList.toggle("dark", dark);
}

function inferSpaceFromPath(docPath: string): string | null {
  const parts = docPath.split("/");
  if (parts[0] === "knowledge" && parts[1] === "shared") return "shared";
  if (parts[0] === "knowledge" && parts[1] === "workspaces" && parts[2]) return parts[2];
  if ((parts[0] === "specs" || parts[0] === "tasks") && parts[1]) return parts[1];
  return null;
}

function pickDefaultDoc(nodes: TreeNode[]): string {
  for (const n of nodes) {
    if (n.kind === "doc" && n.name === "start.md") return n.path;
  }
  for (const n of nodes) {
    if (n.kind === "doc" && n.name === "index.md") return n.path;
  }
  for (const n of nodes) {
    if (n.kind === "doc") return n.path;
  }
  for (const n of nodes) {
    if (n.kind === "folder" && n.children) {
      const found = pickDefaultDoc(n.children);
      if (found) return found;
    }
  }
  return "";
}

interface RouteState {
  view: NavView;
  ws: string;
  doc: string;
}

function readUrlState(): RouteState {
  const p = new URLSearchParams(window.location.search);
  const doc = p.get("doc") || p.get("path") || "";
  const viewParam = p.get("view") || "";
  const ws = p.get("ws") || p.get("id") || (doc ? inferSpaceFromPath(doc) || "" : "");
  if (doc) return { view: "doc", ws, doc };
  if (viewParam === "specs" || viewParam === "attention" || viewParam === "skills" || viewParam === "help" || viewParam === "overview") {
    return { view: viewParam, ws, doc: "" };
  }
  if (ws) return { view: "doc", ws, doc: "" };
  return { view: "overview", ws: "", doc: "" };
}

function buildUrl(state: RouteState): string {
  const url = new URL(window.location.href);
  url.search = "";
  if (state.ws) url.searchParams.set("ws", state.ws);
  if (state.view === "doc" && state.doc) {
    url.searchParams.set("doc", state.doc);
  } else if (state.view !== "overview") {
    url.searchParams.set("view", state.view);
  }
  return url.toString();
}

export const App: React.FC = () => {
  const [route, setRoute] = useState<RouteState>(readUrlState);
  const [overview, setOverview] = useState<OverviewData>({ spaces: [], attention: 0 });
  const [tree, setTree] = useState<WorkspaceTree | null>(null);
  const [loadingTree, setLoadingTree] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [sidebarWidth, setSidebarWidth] = useState(268);
  const [searchOpen, setSearchOpen] = useState(false);
  const [createState, setCreateState] = useState<{
    open: boolean;
    kind: "doc" | "spec" | "task";
    folder?: string;
    specId?: string;
  }>({ open: false, kind: "doc" });
  const [toast, setToast] = useState("");
  const [theme, setTheme] = useState<ThemeChoice>(() => {
    try {
      const saved = localStorage.getItem("ctm-theme");
      if (saved === "light" || saved === "dark" || saved === "system") return saved;
    } catch {}
    return "system";
  });
  const draggingRef = useRef(false);

  const navigate = useCallback((next: RouteState, replace = false) => {
    setRoute(next);
    const targetUrl = buildUrl(next);
    if (replace) {
      window.history.replaceState(next, "", targetUrl);
    } else if (window.location.href !== targetUrl) {
      window.history.pushState(next, "", targetUrl);
    }
  }, []);

  useEffect(() => {
    const onPop = () => {
      setRoute(readUrlState());
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    setTimeout(() => setToast((cur) => (cur === msg ? "" : cur)), 2400);
  }, []);

  const loadOverview = useCallback(async () => {
    try {
      const data = await apiGet<OverviewData>("overview");
      setOverview(data);
    } catch {}
  }, []);

  const loadTree = useCallback(async (space: string) => {
    if (!space) {
      setTree(null);
      return;
    }
    setLoadingTree(true);
    try {
      const data = await apiGet<WorkspaceTree>("tree", { id: space });
      setTree(data);
    } catch {
      setTree(null);
    } finally {
      setLoadingTree(false);
    }
  }, []);

  useEffect(() => {
    void loadOverview();
  }, [loadOverview]);

  useEffect(() => {
    void loadTree(route.ws);
  }, [route.ws, loadTree]);

  useEffect(() => {
    if (route.view === "doc" && !route.doc && route.ws && tree && tree.id === route.ws) {
      const first = pickDefaultDoc(tree.knowledge);
      if (first) {
        navigate({ view: "doc", ws: route.ws, doc: first }, true);
      } else if (route.ws !== "shared" && tree.specs.length > 0) {
        navigate({ view: "specs", ws: route.ws, doc: "" }, true);
      }
    }
  }, [route, tree, navigate]);

  useEffect(() => {
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => {
      if (theme === "system") applyTheme("system");
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [theme]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchOpen((v) => !v);
        return;
      }
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (e.key === "/" && tag !== "INPUT" && tag !== "TEXTAREA" && tag !== "SELECT") {
        e.preventDefault();
        setSearchOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    const onMove = (e: MouseEvent) => {
      if (!draggingRef.current) return;
      const next = Math.min(420, Math.max(220, e.clientX));
      setSidebarWidth(next);
    };
    const onUp = () => {
      draggingRef.current = false;
      document.body.style.cursor = "";
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", onUp);
    return () => {
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", onUp);
    };
  }, []);

  const handleSelectSpace = (space: string) => {
    navigate({ view: "doc", ws: space, doc: "" });
  };

  const handleSelectDoc = (path: string) => {
    const inferred = inferSpaceFromPath(path);
    navigate({ view: "doc", ws: inferred ?? route.ws, doc: path });
  };

  const handleSelectView = (view: NavView) => {
    if (view === "overview") {
      navigate({ view: "overview", ws: "", doc: "" });
    } else if (view === "specs") {
      navigate({ view: "specs", ws: route.ws, doc: "" });
    } else {
      navigate({ view, ws: "", doc: "" });
    }
  };

  const handleCycleTheme = () => {
    const order: ThemeChoice[] = ["system", "light", "dark"];
    const next = order[(order.indexOf(theme) + 1) % order.length];
    setTheme(next);
    applyTheme(next);
  };

  const refreshAll = useCallback(() => {
    void loadOverview();
    if (route.ws) void loadTree(route.ws);
  }, [loadOverview, loadTree, route.ws]);

  const showWorkspaceSidebar = Boolean(route.ws) && (route.view === "doc" || route.view === "specs");
  const ThemeIcon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;

  const sidebarProps = {
    spaces: overview.spaces,
    activeSpace: route.ws,
    tree,
    loadingTree,
    activeView: route.view,
    activeDocPath: route.doc,
    onSelectSpace: handleSelectSpace,
    onSelectDoc: handleSelectDoc,
    onSelectView: handleSelectView,
    onOpenCreate: (kind: "doc" | "spec" | "task", opts?: { folder?: string; specId?: string }) => {
      setCreateState({ open: true, kind, folder: opts?.folder, specId: opts?.specId });
    },
  };

  return (
    <div className="h-full flex flex-col overflow-hidden bg-[var(--bg)] text-[var(--text)]">
      <header className="h-14 shrink-0 border-b border-[var(--border)] bg-[var(--surface)] px-4 flex items-center justify-between gap-2 z-20">
        <div className="flex items-center gap-2 min-w-0">
          {showWorkspaceSidebar && (
            <>
              <button
                type="button"
                onClick={() => setMobileMenuOpen(true)}
                className="md:hidden p-2 rounded-lg text-[var(--secondary)] hover:bg-[var(--hover)]"
                aria-label="사이드바 열기"
              >
                <Menu className="w-4 h-4" />
              </button>
              <button
                type="button"
                onClick={() => setSidebarOpen((v) => !v)}
                className="hidden md:inline-flex p-2 rounded-lg text-[var(--secondary)] hover:bg-[var(--hover)]"
                aria-label={sidebarOpen ? "사이드바 숨기기" : "사이드바 보이기"}
                title={sidebarOpen ? "사이드바 숨기기" : "사이드바 보이기"}
              >
                {sidebarOpen ? <PanelLeftClose className="w-4 h-4" /> : <PanelLeftOpen className="w-4 h-4" />}
              </button>
            </>
          )}
          <button
            type="button"
            onClick={() => handleSelectView("overview")}
            className="inline-flex items-center gap-2 px-1 py-1 rounded-lg hover:bg-[var(--hover)]"
          >
            <span className="w-6 h-6 rounded-lg bg-[var(--blue)] text-white text-sm font-extrabold flex items-center justify-center">
              C
            </span>
            <span className="font-bold text-[15px] tracking-tight">CTM</span>
          </button>
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setSearchOpen(true)}
            className="p-2.5 rounded-xl text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
            title="검색 (⌘K)"
            aria-label="검색"
          >
            <Search className="w-[18px] h-[18px]" />
          </button>
          <button
            type="button"
            onClick={() => handleSelectView("attention")}
            className={`relative p-2.5 rounded-xl transition-colors ${
              route.view === "attention"
                ? "bg-[var(--selected)] text-[var(--blue)]"
                : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
            }`}
            title="확인"
            aria-label="확인"
          >
            <CheckSquare className="w-[18px] h-[18px]" />
            {overview.attention > 0 && (
              <span className="absolute top-1.5 right-1 min-w-[16px] h-4 px-1 rounded-full bg-amber-500 text-white text-[10px] font-bold flex items-center justify-center tabular-nums">
                {overview.attention}
              </span>
            )}
          </button>
          <button
            type="button"
            onClick={() => handleSelectView("skills")}
            className={`p-2.5 rounded-xl transition-colors ${
              route.view === "skills"
                ? "bg-[var(--selected)] text-[var(--blue)]"
                : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
            }`}
            title="스킬"
            aria-label="스킬"
          >
            <Layers className="w-[18px] h-[18px]" />
          </button>
          <button
            type="button"
            onClick={handleCycleTheme}
            className="p-2.5 rounded-xl text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
            title={`테마: ${theme}`}
            aria-label="테마 전환"
          >
            <ThemeIcon className="w-[18px] h-[18px]" />
          </button>
          <button
            type="button"
            onClick={() => handleSelectView("help")}
            className={`p-2.5 rounded-xl transition-colors ${
              route.view === "help"
                ? "bg-[var(--selected)] text-[var(--blue)]"
                : "text-[var(--secondary)] hover:bg-[var(--hover)] hover:text-[var(--text)]"
            }`}
            title="도움말"
            aria-label="도움말"
          >
            <BookOpen className="w-[18px] h-[18px]" />
          </button>
        </div>
      </header>

      <div className="flex-1 flex min-h-0 overflow-hidden">
        {showWorkspaceSidebar && sidebarOpen && (
          <div className="hidden md:flex shrink-0 relative" style={{ width: `${sidebarWidth}px` }}>
            <div className="w-full h-full">
              <Sidebar {...sidebarProps} />
            </div>
            <div
              onMouseDown={() => {
                draggingRef.current = true;
                document.body.style.cursor = "col-resize";
              }}
              className="w-1 cursor-col-resize hover:bg-[var(--blue)]/40 transition-colors absolute right-0 top-0 bottom-0"
              title="사이드바 너비 조절"
            />
          </div>
        )}

        {showWorkspaceSidebar && mobileMenuOpen && (
          <div className="fixed inset-0 z-40 md:hidden flex">
            <div className="w-72 max-w-[85vw] h-full shadow-2xl">
              <Sidebar {...sidebarProps} onCloseMobile={() => setMobileMenuOpen(false)} />
            </div>
            <div className="flex-1 bg-black/40" onClick={() => setMobileMenuOpen(false)}>
              <button
                type="button"
                aria-label="메뉴 닫기"
                onClick={() => setMobileMenuOpen(false)}
                className="m-3 p-2 rounded-lg bg-[var(--surface)] text-[var(--text)]"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
          </div>
        )}

        <main className="flex-1 min-w-0 h-full overflow-y-auto thin-scroll">
          {route.view === "doc" && route.doc ? (
            <DocView
              path={route.doc}
              onSelectDoc={handleSelectDoc}
              onRefreshTree={refreshAll}
              onDeleted={() => {
                navigate({ view: route.ws ? "doc" : "overview", ws: route.ws, doc: "" }, true);
              }}
              onOpenCreate={(kind, opts) => setCreateState({ open: true, kind, specId: opts?.specId })}
              onToast={showToast}
            />
          ) : route.view === "specs" && route.ws && route.ws !== "shared" ? (
            <SpecsBoardView
              tree={tree}
              onSelectDoc={handleSelectDoc}
              onOpenCreate={(kind, opts) => setCreateState({ open: true, kind, specId: opts?.specId })}
            />
          ) : route.view === "attention" ? (
            <AttentionView onSelectDoc={handleSelectDoc} onRefresh={refreshAll} onToast={showToast} />
          ) : route.view === "skills" ? (
            <SkillsView onToast={showToast} />
          ) : route.view === "help" ? (
            <HelpView />
          ) : route.view === "doc" && route.ws && !route.doc ? (
            <div className="p-8 text-sm text-[var(--tertiary)]">
              {loadingTree ? "불러오는 중" : "문서 없음"}
            </div>
          ) : (
            <OverviewView
              spaces={overview.spaces}
              onSelectSpace={handleSelectSpace}
              onSelectDoc={handleSelectDoc}
            />
          )}
        </main>
      </div>

      <CommandPalette
        open={searchOpen}
        activeSpace={route.ws}
        onClose={() => setSearchOpen(false)}
        onSelectDoc={handleSelectDoc}
      />

      <CreateModal
        open={createState.open}
        space={route.ws || "shared"}
        kind={createState.kind}
        defaultFolder={createState.folder}
        defaultSpecId={createState.specId}
        specs={tree?.specs || []}
        onClose={() => setCreateState((s) => ({ ...s, open: false }))}
        onCreated={(newPath) => {
          showToast("생성했습니다");
          refreshAll();
          handleSelectDoc(newPath);
        }}
      />

      {toast && (
        <div className="fixed bottom-4 right-4 z-50 px-3.5 py-2 rounded-lg bg-zinc-900 dark:bg-zinc-100 text-white dark:text-zinc-900 text-xs font-medium shadow-lg">
          {toast}
        </div>
      )}
    </div>
  );
};
