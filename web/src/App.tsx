import React, { useCallback, useEffect, useRef, useState } from "react";
import { Menu, PanelLeftClose, PanelLeftOpen, X } from "lucide-react";
import { apiGet } from "./api";
import { appPath } from "./base";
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
  skillPath: string;
  skillFile: string;
}

function readUrlState(): RouteState {
  const p = new URLSearchParams(window.location.search);
  const viewParam = p.get("view") || "";
  const doc = p.get("doc") || (viewParam === "skills" ? "" : p.get("path") || "");
  const ws = p.get("ws") || p.get("id") || (doc ? inferSpaceFromPath(doc) || "" : "");
  if (viewParam === "skills") {
    const rawSkill = p.get("skill") || p.get("path") || "";
    const skillPath = rawSkill === "skills" ? "" : rawSkill;
    const skillFile = p.get("file") || "";
    return { view: "skills", ws, doc: "", skillPath, skillFile };
  }
  if (doc) return { view: "doc", ws, doc, skillPath: "", skillFile: "" };
  if (viewParam === "specs" || viewParam === "attention" || viewParam === "help" || viewParam === "overview") {
    return { view: viewParam, ws, doc: "", skillPath: "", skillFile: "" };
  }
  if (ws) return { view: "doc", ws, doc: "", skillPath: "", skillFile: "" };
  return { view: "overview", ws: "", doc: "", skillPath: "", skillFile: "" };
}

function buildUrl(state: RouteState): string {
  const url = new URL(window.location.href);
  url.pathname = appPath();
  url.search = "";
  if (state.ws) url.searchParams.set("ws", state.ws);
  if (state.view === "doc" && state.doc) {
    url.searchParams.set("doc", state.doc);
  } else if (state.view === "skills") {
    url.searchParams.set("view", "skills");
    if (state.skillPath && state.skillPath !== "skills") {
      url.searchParams.set("skill", state.skillPath);
    }
    if (state.skillFile) {
      url.searchParams.set("file", state.skillFile);
    }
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
  const [sidebarWidth, setSidebarWidth] = useState(280);
  const [searchOpen, setSearchOpen] = useState(false);
  const [createState, setCreateState] = useState<{
    open: boolean;
    kind: "doc" | "folder" | "spec" | "task";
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
        navigate({ view: "doc", ws: route.ws, doc: first, skillPath: "", skillFile: "" }, true);
      } else if (route.ws !== "shared" && tree.specs.length > 0) {
        navigate({ view: "specs", ws: route.ws, doc: "", skillPath: "", skillFile: "" }, true);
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
      const next = Math.min(440, Math.max(220, e.clientX));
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
    navigate({ view: "doc", ws: space, doc: "", skillPath: "", skillFile: "" });
  };

  const handleSelectDoc = (path: string) => {
    const inferred = inferSpaceFromPath(path);
    navigate({ view: "doc", ws: inferred ?? route.ws, doc: path, skillPath: "", skillFile: "" });
  };

  const handleSelectView = (view: NavView) => {
    if (view === "overview") {
      navigate({ view: "overview", ws: "", doc: "", skillPath: "", skillFile: "" });
    } else if (view === "specs") {
      navigate({ view: "specs", ws: route.ws, doc: "", skillPath: "", skillFile: "" });
    } else {
      navigate({ view, ws: route.ws, doc: "", skillPath: "", skillFile: "" });
    }
  };

  const handleNavigateSkill = useCallback((skillPath: string, skillFile = "") => {
    const cleanPath = skillPath === "skills" ? "" : skillPath;
    navigate({ view: "skills", ws: route.ws, doc: "", skillPath: cleanPath, skillFile });
  }, [navigate, route.ws]);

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

  const sidebarProps = {
    spaces: overview.spaces,
    activeSpace: route.ws,
    tree,
    loadingTree,
    activeView: route.view,
    activeDocPath: route.doc,
    attentionCount: overview.attention,
    theme,
    onSelectSpace: handleSelectSpace,
    onSelectDoc: handleSelectDoc,
    onSelectView: handleSelectView,
    onOpenSearch: () => setSearchOpen(true),
    onOpenCreate: (kind: "doc" | "folder" | "spec" | "task", opts?: { folder?: string; specId?: string }) => {
      setCreateState({ open: true, kind, folder: opts?.folder, specId: opts?.specId });
    },
    onCycleTheme: handleCycleTheme,
  };

  return (
    <div className="h-full flex overflow-hidden bg-white dark:bg-zinc-950 text-zinc-900 dark:text-zinc-100">
      {sidebarOpen && (
        <div className="hidden md:flex shrink-0 relative" style={{ width: `${sidebarWidth}px` }}>
          <div className="w-full h-full">
            <Sidebar {...sidebarProps} />
          </div>
          <div
            onMouseDown={() => {
              draggingRef.current = true;
              document.body.style.cursor = "col-resize";
            }}
            className="w-1 cursor-col-resize hover:bg-indigo-500/40 active:bg-indigo-500/60 transition-colors absolute right-0 top-0 bottom-0"
            title="사이드바 너비 조절"
          />
        </div>
      )}

      {mobileMenuOpen && (
        <div className="fixed inset-0 z-40 md:hidden flex">
          <div className="w-72 max-w-[85vw] h-full shadow-2xl">
            <Sidebar {...sidebarProps} onCloseMobile={() => setMobileMenuOpen(false)} />
          </div>
          <div className="flex-1 bg-black/40" onClick={() => setMobileMenuOpen(false)}>
            <button
              type="button"
              aria-label="메뉴 닫기"
              onClick={() => setMobileMenuOpen(false)}
              className="m-3 p-2 rounded-lg bg-white/90 dark:bg-zinc-900/90 text-zinc-700 dark:text-zinc-200"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>
      )}

      <div className="flex-1 flex flex-col min-w-0 h-full overflow-hidden">
        <div className="flex items-center gap-2 px-3 py-2 border-b border-zinc-200 dark:border-zinc-800 md:hidden">
          <button
            type="button"
            onClick={() => setMobileMenuOpen(true)}
            className="p-1.5 rounded-md hover:bg-zinc-100 dark:hover:bg-zinc-800"
            aria-label="사이드바 열기"
          >
            <Menu className="w-4 h-4" />
          </button>
          <span className="text-sm font-semibold truncate">{route.ws || "CTM"}</span>
        </div>

        <main className="flex-1 min-h-0 overflow-y-auto thin-scroll relative">
          <button
            type="button"
            onClick={() => setSidebarOpen((v) => !v)}
            title={sidebarOpen ? "사이드바 숨기기" : "사이드바 보이기"}
            aria-label={sidebarOpen ? "사이드바 숨기기" : "사이드바 보이기"}
            className="hidden md:flex items-center justify-center fixed bottom-3 left-3 z-20 w-7 h-7 rounded-md bg-white/90 dark:bg-zinc-900/90 border border-zinc-200 dark:border-zinc-800 text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200 shadow-xs"
            style={{ left: sidebarOpen ? `${sidebarWidth + 10}px` : "10px" }}
          >
            {sidebarOpen ? <PanelLeftClose className="w-3.5 h-3.5" /> : <PanelLeftOpen className="w-3.5 h-3.5" />}
          </button>

          {route.view === "doc" && route.doc ? (
            <DocView
              path={route.doc}
              onSelectDoc={handleSelectDoc}
              onRefreshTree={refreshAll}
              onDeleted={() => {
                navigate({ view: route.ws ? "doc" : "overview", ws: route.ws, doc: "", skillPath: "", skillFile: "" }, true);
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
            <SkillsView
              activeSpace={route.ws}
              browsePath={route.skillPath}
              filePath={route.skillFile}
              onNavigate={handleNavigateSkill}
              onToast={showToast}
            />
          ) : route.view === "help" ? (
            <HelpView />
          ) : route.view === "doc" && route.ws && !route.doc ? (
            <div className="p-8 text-sm text-zinc-400">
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
        spaces={overview.spaces}
        onClose={() => setSearchOpen(false)}
        onSelectDoc={handleSelectDoc}
        onSelectSpace={handleSelectSpace}
      />

      <CreateModal
        open={createState.open}
        space={route.ws || "shared"}
        kind={createState.kind}
        defaultFolder={createState.folder}
        defaultSpecId={createState.specId}
        specs={tree?.specs || []}
        onClose={() => setCreateState((s) => ({ ...s, open: false }))}
        onCreated={(newPath, isFolder) => {
          showToast("생성했습니다");
          refreshAll();
          if (!isFolder) {
            handleSelectDoc(newPath);
          }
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
