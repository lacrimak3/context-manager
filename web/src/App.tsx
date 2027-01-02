import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, KeyRound, Menu, PanelLeftOpen, X } from "lucide-react";
import { apiGet, apiPost, eventsUrl, setUnauthorizedHandler } from "./api";
import { appPath } from "./base";
import { DocView } from "./components/DocView";
import { DevicesView } from "./components/HostViews";
import { CommandPalette, CreateModal } from "./components/Modals";
import { AttentionView, HelpView, OverviewView, SkillsView } from "./components/OtherViews";
import { Sidebar } from "./components/Sidebar";
import { inferSpaceFromPath, spaceHref, spaClick, viewHref } from "./nav";
import { findPluginView } from "./plugins/registry";
import type { PluginHostActions } from "./plugins/types";
import type { DocTab, OverviewData, SessionInfo, ThemeChoice, ToastTone, TreeNode, WorkspaceTree } from "./types";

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
  view: string;
  ws: string;
  doc: string;
  docTab: DocTab;
  skillPath: string;
  skillFile: string;
  device: string;
}

function readUrlState(): RouteState {
  const p = new URLSearchParams(window.location.search);
  const viewParam = p.get("view") || "";
  const doc = p.get("doc") || (viewParam === "skills" ? "" : p.get("path") || "");
  const ws = p.get("ws") || p.get("id") || (doc ? inferSpaceFromPath(doc) || "" : "");
  const rawTab = p.get("tab") || "";
  const docTab: DocTab = rawTab === "edit" || rawTab === "history" ? rawTab : "read";
  const device = (p.get("device") || "").trim();
  if (viewParam === "skills") {
    const rawSkill = p.get("skill") || p.get("path") || "";
    const skillPath = rawSkill === "skills" ? "" : rawSkill;
    const skillFile = p.get("file") || "";
    return { view: "skills", ws, doc: "", docTab: "read", skillPath, skillFile, device: "" };
  }
  if (doc) return { view: "doc", ws, doc, docTab, skillPath: "", skillFile: "", device: "" };
  if (viewParam === "devices" || viewParam === "hosts") {
    return { view: "devices", ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device };
  }
  if (
    viewParam === "attention" ||
    viewParam === "help" ||
    viewParam === "overview" ||
    (viewParam && findPluginView(viewParam))
  ) {
    return { view: viewParam, ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" };
  }
  if (ws) return { view: "doc", ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" };
  return { view: "overview", ws: "", doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" };
}

function buildUrl(state: RouteState): string {
  const url = new URL(window.location.href);
  url.pathname = appPath();
  url.search = "";
  if (state.ws) url.searchParams.set("ws", state.ws);
  if (state.view === "doc" && state.doc) {
    url.searchParams.set("doc", state.doc);
    if (state.docTab && state.docTab !== "read") {
      url.searchParams.set("tab", state.docTab);
    }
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
    if (state.view === "devices" && state.device) {
      url.searchParams.set("device", state.device);
    }
  }
  return url.toString();
}

const LoginView: React.FC<{ onAuthenticated: (info: SessionInfo) => void }> = ({ onAuthenticated }) => {
  const [token, setToken] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = token.trim();
    if (!trimmed || busy) return;
    setBusy(true);
    setError("");
    try {
      const info = await apiPost<SessionInfo>("auth/login", { token: trimmed });
      setToken("");
      onAuthenticated(info);
    } catch (err) {
      setError(err instanceof Error ? err.message : "인증에 실패했습니다");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="h-full flex items-center justify-center bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100 p-4">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-sm rounded-2xl border border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-900 shadow-lg p-6 space-y-4"
      >
        <div className="flex items-center gap-2">
          <KeyRound className="w-5 h-5 text-[var(--blue)] shrink-0" />
          <h1 className="text-lg font-bold tracking-tight">CTM 로그인</h1>
        </div>
        <div className="space-y-1.5">
          <label htmlFor="ctm-auth-token" className="block text-xs font-medium text-zinc-600 dark:text-zinc-300">
            인증 토큰
          </label>
          <input
            id="ctm-auth-token"
            type="password"
            autoFocus
            autoComplete="current-password"
            value={token}
            onChange={(e) => {
              setToken(e.target.value);
              if (error) setError("");
            }}
            placeholder="ctmt_..."
            className="w-full px-3 py-2 rounded-lg text-sm font-mono bg-zinc-50 dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-700 focus:outline-none focus:ring-2 focus:ring-indigo-500/40"
          />
          <div role="alert" aria-live="polite" className="min-h-[1.25rem] text-xs text-red-600 dark:text-red-400">
            {error}
          </div>
        </div>
        <button
          type="submit"
          disabled={busy || !token.trim()}
          className="w-full py-2 rounded-lg text-sm font-semibold bg-[var(--blue)] text-white hover:opacity-90 disabled:opacity-50 transition-opacity"
        >
          {busy ? "확인 중" : "로그인"}
        </button>
      </form>
    </div>
  );
};

export const App: React.FC = () => {
  const [session, setSession] = useState<SessionInfo | null>(null);
  const [route, setRoute] = useState<RouteState>(readUrlState);
  const [overview, setOverview] = useState<OverviewData>({ spaces: [], attention: 0 });
  const [tree, setTree] = useState<WorkspaceTree | null>(null);
  const [loadingTree, setLoadingTree] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState<boolean>(() => {
    try {
      return localStorage.getItem("ctm-sidebar-open") !== "0";
    } catch {
      return true;
    }
  });
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [sidebarWidth, setSidebarWidth] = useState<number>(() => {
    try {
      const saved = Number(localStorage.getItem("ctm-sidebar-width"));
      if (Number.isFinite(saved) && saved >= 220 && saved <= 440) {
        return saved;
      }
    } catch {}
    return 280;
  });
  const [searchOpen, setSearchOpen] = useState(false);
  const [createState, setCreateState] = useState<{
    open: boolean;
    kind: string;
    folder?: string;
    meta?: Record<string, string>;
  }>({ open: false, kind: "doc" });
  const [toast, setToast] = useState<{ message: string; tone: ToastTone } | null>(null);
  const toastTimerRef = useRef<number | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<{
    kind: "doc" | "folder";
    path: string;
    label: string;
    docCount?: number;
  } | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);
  const deleteCancelRef = useRef<HTMLButtonElement>(null);
  const [revTick, setRevTick] = useState(0);
  const lastRevRef = useRef("");
  const [theme, setTheme] = useState<ThemeChoice>(() => {
    try {
      const saved = localStorage.getItem("ctm-theme");
      if (saved === "light" || saved === "dark" || saved === "system") return saved;
    } catch {}
    return "system";
  });
  const draggingRef = useRef(false);

  const isAuthenticated = Boolean(session?.authenticated);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setSession({ authenticated: false, require_auth: true });
    });
    return () => setUnauthorizedHandler(null);
  }, []);

  useEffect(() => {
    let cancelled = false;
    apiGet<SessionInfo>("auth/session")
      .then((info) => {
        if (!cancelled) setSession(info);
      })
      .catch(() => {
        if (!cancelled) setSession({ authenticated: false, require_auth: true });
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    try {
      localStorage.setItem("ctm-sidebar-open", sidebarOpen ? "1" : "0");
    } catch {}
  }, [sidebarOpen]);

  useEffect(() => {
    try {
      localStorage.setItem("ctm-sidebar-width", String(sidebarWidth));
    } catch {}
  }, [sidebarWidth]);

  useEffect(() => {
    if (!deleteTarget) return;
    setTimeout(() => deleteCancelRef.current?.focus(), 0);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !deleteBusy) setDeleteTarget(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [deleteTarget, deleteBusy]);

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

  const dismissToast = useCallback(() => {
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
      toastTimerRef.current = null;
    }
    setToast(null);
  }, []);

  const showToast = useCallback((msg: string, tone: ToastTone = "default") => {
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    setToast({ message: msg, tone });
    toastTimerRef.current = window.setTimeout(() => {
      toastTimerRef.current = null;
      setToast(null);
    }, tone === "error" ? 5000 : 2400);
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const loadOverview = useCallback(async () => {
    try {
      const data = await apiGet<OverviewData>("overview");
      setOverview(data);
    } catch {
      setOverview({ spaces: [], attention: 0 });
    }
  }, []);

  const loadTree = useCallback(async (space: string) => {
    if (!space) {
      setTree(null);
      return;
    }
    setLoadingTree(true);
    try {
      const data = await apiGet<WorkspaceTree>("tree", { space });
      setTree(data);
    } catch {
      setTree(null);
    } finally {
      setLoadingTree(false);
    }
  }, []);

  useEffect(() => {
    if (!isAuthenticated) return;
    void loadOverview();
  }, [isAuthenticated, loadOverview]);

  useEffect(() => {
    if (!isAuthenticated) return;
    void loadTree(route.ws);
  }, [isAuthenticated, route.ws, loadTree]);

  useEffect(() => {
    if (!isAuthenticated) return;
    if (route.view === "doc" && !route.doc && route.ws && tree && tree.id === route.ws) {
      const first = pickDefaultDoc(tree.nodes || []);
      if (first) {
        navigate({ view: "doc", ws: route.ws, doc: first, docTab: "read", skillPath: "", skillFile: "", device: "" }, true);
      }
    }
  }, [isAuthenticated, route, tree, navigate]);

  useEffect(() => {
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = () => {
      if (theme === "system") applyTheme("system");
    };
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [theme]);

  useEffect(() => {
    if (!isAuthenticated) return;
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
  }, [isAuthenticated]);

  useEffect(() => {
    const stopDrag = () => {
      if (!draggingRef.current) return;
      draggingRef.current = false;
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    const onMove = (e: MouseEvent) => {
      if (!draggingRef.current) return;
      const next = Math.min(440, Math.max(220, e.clientX));
      setSidebarWidth(next);
    };
    window.addEventListener("mousemove", onMove);
    window.addEventListener("mouseup", stopDrag);
    window.addEventListener("blur", stopDrag);
    return () => {
      stopDrag();
      window.removeEventListener("mousemove", onMove);
      window.removeEventListener("mouseup", stopDrag);
      window.removeEventListener("blur", stopDrag);
    };
  }, []);

  const handleSelectSpace = useCallback((space: string) => {
    const defaultDoc = tree && tree.id === space ? pickDefaultDoc(tree.nodes || []) : "";
    navigate({ view: "doc", ws: space, doc: defaultDoc, docTab: "read", skillPath: "", skillFile: "", device: "" });
  }, [navigate, tree]);

  const handleSelectDoc = useCallback((path: string) => {
    const inferred = inferSpaceFromPath(path);
    navigate({ view: "doc", ws: inferred ?? route.ws, doc: path, docTab: "read", skillPath: "", skillFile: "", device: "" });
  }, [navigate, route.ws]);

  const handleSelectView = useCallback((view: string) => {
    if (view === "overview") {
      navigate({ view: "overview", ws: "", doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" });
    } else {
      navigate({ view, ws: route.ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" });
    }
  }, [navigate, route.ws]);

  const handleNavigateSkill = useCallback((skillPath: string, skillFile = "") => {
    const cleanPath = skillPath === "skills" ? "" : skillPath;
    navigate({ view: "skills", ws: route.ws, doc: "", docTab: "read", skillPath: cleanPath, skillFile, device: "" });
  }, [navigate, route.ws]);

  const handleOpenDeviceSettings = useCallback((deviceId = "") => {
    navigate({ view: "devices", ws: route.ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device: deviceId });
  }, [navigate, route.ws]);

  const handleCycleTheme = () => {
    const order: ThemeChoice[] = ["system", "light", "dark"];
    const next = order[(order.indexOf(theme) + 1) % order.length];
    setTheme(next);
    applyTheme(next);
  };

  const handleLogout = useCallback(async () => {
    try {
      const info = await apiPost<SessionInfo>("auth/logout", {});
      setSession(info);
    } catch {
      setSession({ authenticated: false, require_auth: true });
    }
  }, []);

  const refreshAll = useCallback(() => {
    void loadOverview();
    if (route.ws) void loadTree(route.ws);
  }, [loadOverview, loadTree, route.ws]);

  const refreshAllRef = useRef(refreshAll);
  refreshAllRef.current = refreshAll;

  useEffect(() => {
    if (!isAuthenticated || typeof EventSource === "undefined") return;
    lastRevRef.current = "";
    const es = new EventSource(eventsUrl());
    const onRevision = (e: MessageEvent) => {
      const rev = typeof e.data === "string" ? e.data.trim() : "";
      if (!rev) return;
      if (!lastRevRef.current) {
        lastRevRef.current = rev;
        return;
      }
      if (rev !== lastRevRef.current) {
        lastRevRef.current = rev;
        refreshAllRef.current();
        setRevTick((n) => n + 1);
      }
    };
    es.addEventListener("revision", onRevision as EventListener);
    return () => {
      es.removeEventListener("revision", onRevision as EventListener);
      es.close();
    };
  }, [isAuthenticated]);

  const openCreate = useCallback((kind: string, opts?: { folder?: string; meta?: Record<string, string> }) => {
    setCreateState({ open: true, kind, folder: opts?.folder, meta: opts?.meta });
  }, []);

  const hostActions: PluginHostActions = useMemo(() => ({
    selectDoc: handleSelectDoc,
    selectView: handleSelectView,
    openCreate,
    refreshTree: refreshAll,
    reloadDoc: async () => {},
    toast: showToast,
  }), [handleSelectDoc, handleSelectView, openCreate, refreshAll, showToast]);

  const activePluginView = findPluginView(route.view);

  if (session === null) {
    return (
      <div className="h-full flex items-center justify-center bg-white dark:bg-zinc-900 text-xs text-zinc-400">
        불러오는 중
      </div>
    );
  }

  if (!session.authenticated && session.require_auth) {
    return <LoginView onAuthenticated={(info) => setSession(info)} />;
  }

  const sidebarProps = {
    spaces: overview.spaces,
    activeSpace: route.ws,
    tree,
    loadingTree,
    activeView: route.view,
    activeDocPath: route.doc,
    attentionCount: overview.attention,
    refreshTick: revTick,
    theme,
    host: hostActions,
    onSelectSpace: handleSelectSpace,
    onSelectDoc: handleSelectDoc,
    onSelectView: handleSelectView,
    onOpenSearch: () => setSearchOpen(true),
    onOpenCreate: openCreate,
    onDeleteDoc: (path: string, label: string) => {
      setDeleteTarget({ kind: "doc", path, label });
    },
    onDeleteFolder: (path: string, name: string, docCount?: number) => {
      setDeleteTarget({ kind: "folder", path, label: name, docCount });
    },
    onCycleTheme: handleCycleTheme,
    onLogout: session.require_auth ? handleLogout : undefined,
  };

  return (
    <div className="h-full flex overflow-hidden bg-white dark:bg-zinc-900 text-zinc-900 dark:text-zinc-100">
      {sidebarOpen ? (
        <div className="hidden md:flex shrink-0 relative" style={{ width: `${sidebarWidth}px` }}>
          <div className="w-full h-full">
            <Sidebar {...sidebarProps} onCollapseDesktop={() => setSidebarOpen(false)} />
          </div>
          <div
            onMouseDown={(e) => {
              if (e.button !== 0) return;
              e.preventDefault();
              draggingRef.current = true;
              document.body.style.cursor = "col-resize";
              document.body.style.userSelect = "none";
            }}
            className="w-1 cursor-col-resize select-none hover:bg-indigo-500/40 active:bg-indigo-500/60 transition-colors absolute right-0 top-0 bottom-0"
            title="사이드바 너비 조절"
          />
        </div>
      ) : (
        <div className="hidden md:flex flex-col items-center w-10 shrink-0 border-r border-zinc-200 dark:border-zinc-800 bg-zinc-50 dark:bg-zinc-900 py-2.5">
          <button
            type="button"
            onClick={() => setSidebarOpen(true)}
            title="사이드바 보이기"
            aria-label="사이드바 보이기"
            className="flex items-center justify-center w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-800 dark:hover:text-zinc-200 hover:bg-zinc-200/60 dark:hover:bg-zinc-800 transition-colors"
          >
            <PanelLeftOpen className="w-4 h-4" />
          </button>
        </div>
      )}

      {mobileMenuOpen && (
        <div className="fixed inset-0 z-40 md:hidden flex">
          <div className="w-72 max-w-[85vw] h-full shadow-2xl bg-zinc-50 dark:bg-zinc-900">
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
          <a
            href={route.ws ? spaceHref(route.ws) : viewHref("overview")}
            onClick={spaClick(() => {
              if (route.ws) {
                handleSelectSpace(route.ws);
              } else {
                handleSelectView("overview");
              }
            })}
            className="text-sm font-semibold truncate rounded-md px-1.5 py-1 hover:bg-zinc-100 dark:hover:bg-zinc-800 transition-colors min-w-0"
          >
            {route.ws || "CTM"}
          </a>
        </div>

        <main className="flex-1 min-h-0 overflow-y-auto thin-scroll relative">
          {route.view === "doc" && route.doc ? (
            <DocView
              path={route.doc}
              tab={route.docTab}
              refreshTick={revTick}
              host={hostActions}
              onSelectTab={(nextTab) => navigate({ ...route, docTab: nextTab })}
              onSelectDoc={handleSelectDoc}
              onRefreshTree={refreshAll}
              onDeleted={() => {
                navigate({ view: route.ws ? "doc" : "overview", ws: route.ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" }, true);
              }}
              onToast={showToast}
            />
          ) : activePluginView ? (
            activePluginView.render({
              activeSpace: route.ws,
              refreshTick: revTick,
              host: hostActions,
            })
          ) : route.view === "devices" ? (
            <DevicesView
              selectedDeviceId={route.device}
              refreshTick={revTick}
              onSelectDevice={handleOpenDeviceSettings}
              onToast={showToast}
            />
          ) : route.view === "attention" ? (
            <AttentionView refreshTick={revTick} onSelectDoc={handleSelectDoc} onRefresh={refreshAll} onToast={showToast} />
          ) : route.view === "skills" ? (
            <SkillsView
              activeSpace={route.ws}
              browsePath={route.skillPath}
              filePath={route.skillFile}
              refreshTick={revTick}
              onNavigate={handleNavigateSkill}
              onOpenDeviceSettings={handleOpenDeviceSettings}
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
        defaultMeta={createState.meta}
        onClose={() => setCreateState((s) => ({ ...s, open: false }))}
        onToast={showToast}
        onCreated={(newPath, isFolder) => {
          showToast("생성했습니다");
          refreshAll();
          if (!isFolder) {
            handleSelectDoc(newPath);
          }
        }}
      />

      {deleteTarget && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4"
          onClick={() => {
            if (!deleteBusy) setDeleteTarget(null);
          }}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="delete-dialog-title"
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm rounded-xl bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 shadow-2xl p-5 space-y-3"
          >
            <h2 id="delete-dialog-title" className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">
              {deleteTarget.kind === "folder" ? "폴더 삭제" : "문서 삭제"}
            </h2>
            <p className="text-xs text-zinc-600 dark:text-zinc-300 break-all">
              <span className="font-medium text-zinc-900 dark:text-zinc-100">{deleteTarget.label}</span>
              <span className="block mt-1 font-mono text-[11px] text-zinc-400">{deleteTarget.path}</span>
            </p>
            <p className="text-xs text-zinc-500 dark:text-zinc-400">
              {deleteTarget.kind === "folder" && deleteTarget.docCount && deleteTarget.docCount > 0
                ? `하위 문서 ${deleteTarget.docCount}개도 함께 삭제되며, 삭제 전 내용은 변경 이력에 남습니다.`
                : "삭제 전 내용은 변경 이력에 남습니다."}
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <button
                ref={deleteCancelRef}
                type="button"
                disabled={deleteBusy}
                onClick={() => setDeleteTarget(null)}
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-zinc-600 dark:text-zinc-300 hover:bg-zinc-100 dark:hover:bg-zinc-800"
              >
                취소
              </button>
              <button
                type="button"
                disabled={deleteBusy}
                onClick={async () => {
                  const target = deleteTarget;
                  setDeleteBusy(true);
                  try {
                    const op = target.kind === "folder" ? "folder/delete" : "doc/delete";
                    await apiPost(op, { path: target.path });
                    setDeleteTarget(null);
                    if (
                      route.doc &&
                      (route.doc === target.path ||
                        (target.kind === "folder" && route.doc.startsWith(target.path + "/")))
                    ) {
                      navigate({ view: route.ws ? "doc" : "overview", ws: route.ws, doc: "", docTab: "read", skillPath: "", skillFile: "", device: "" }, true);
                    }
                    refreshAll();
                    showToast(target.kind === "folder" ? "폴더를 삭제했습니다" : "문서를 삭제했습니다");
                  } catch (err) {
                    showToast(err instanceof Error ? err.message : "삭제에 실패했습니다", "error");
                  } finally {
                    setDeleteBusy(false);
                  }
                }}
                className="px-3 py-1.5 rounded-lg text-xs font-medium bg-red-600 hover:bg-red-700 text-white disabled:opacity-50"
              >
                {deleteBusy ? "삭제 중" : "삭제"}
              </button>
            </div>
          </div>
        </div>
      )}

      {toast && (
        <div
          role={toast.tone === "error" ? "alert" : "status"}
          aria-live={toast.tone === "error" ? "assertive" : "polite"}
          className={`fixed bottom-4 right-4 z-[60] max-w-[calc(100vw-2rem)] sm:max-w-md px-3.5 py-2.5 rounded-lg text-xs font-medium shadow-lg flex items-start gap-2 whitespace-pre-wrap ${
            toast.tone === "error"
              ? "bg-red-50 dark:bg-red-950/95 border border-red-200 dark:border-red-900 text-[var(--danger)]"
              : "bg-zinc-900 dark:bg-zinc-100 text-white dark:text-zinc-900"
          }`}
        >
          {toast.tone === "error" && <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />}
          <span className="min-w-0 break-words">{toast.message}</span>
          {toast.tone === "error" && (
            <button
              type="button"
              onClick={dismissToast}
              aria-label="알림 닫기"
              className="shrink-0 p-0.5 -mr-1 rounded hover:bg-red-100 dark:hover:bg-red-900/60"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          )}
        </div>
      )}
    </div>
  );
};
