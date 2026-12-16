import { useEffect, type RefObject } from "react";

interface MermaidAPI {
  initialize(config: {
    startOnLoad: boolean;
    securityLevel: string;
    theme: string;
    fontFamily?: string;
    themeVariables?: { fontFamily?: string };
  }): void;
  render(id: string, text: string): Promise<{ svg: string }>;
}

declare global {
  interface Window {
    mermaid?: MermaidAPI;
  }
}

const MERMAID_CDN_URL = "https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.min.js";
const MERMAID_CDN_SRI = "sha384-rbtjAdnIQE/aQJGEgXrVUlMibdfTSa4PQju4HDhN3sR2PmaKFzhEafuePsl9H/9I";

let mermaidLoader: Promise<MermaidAPI> | null = null;
let mermaidSeq = 0;
let mermaidThemeApplied = "";
let mermaidQueue: Promise<void> = Promise.resolve();

function currentMermaidTheme(): "dark" | "default" {
  return document.documentElement.classList.contains("dark") ? "dark" : "default";
}

function loadMermaid(): Promise<MermaidAPI> {
  if (window.mermaid) return Promise.resolve(window.mermaid);
  if (mermaidLoader) return mermaidLoader;
  mermaidLoader = new Promise<MermaidAPI>((resolve, reject) => {
    const script = document.createElement("script");
    script.src = MERMAID_CDN_URL;
    script.integrity = MERMAID_CDN_SRI;
    script.crossOrigin = "anonymous";
    script.async = true;
    script.onload = () => {
      if (window.mermaid) {
        resolve(window.mermaid);
      } else {
        mermaidLoader = null;
        reject(new Error("mermaid unavailable"));
      }
    };
    script.onerror = () => {
      mermaidLoader = null;
      script.remove();
      reject(new Error("mermaid load failed"));
    };
    document.head.append(script);
  });
  return mermaidLoader;
}

function cleanupMermaidErrorDom(id: string) {
  for (const orphanId of [id, "d" + id]) {
    const node = document.getElementById(orphanId);
    if (node && !node.closest(".ctm-prose")) {
      node.remove();
    }
  }
}

function enqueueMermaid<T>(fn: () => Promise<T>): Promise<T> {
  const run = mermaidQueue.then(fn, fn);
  mermaidQueue = run.then(
    () => undefined,
    () => undefined
  );
  return run;
}

export async function renderMermaidBlocks(
  root: HTMLElement | null,
  rerender = false,
  isCancelled?: () => boolean
): Promise<void> {
  if (!root || !root.isConnected) return;
  const theme = currentMermaidTheme();
  const targets = rerender
    ? Array.from(root.querySelectorAll<HTMLElement>(".mermaid-diagram[data-mermaid-source]")).filter(
        (node) => node.dataset.mermaidTheme !== theme
      )
    : Array.from(root.querySelectorAll<HTMLElement>("pre > code.language-mermaid"));
  if (targets.length === 0) return;

  let mermaid: MermaidAPI;
  try {
    mermaid = await loadMermaid();
  } catch {
    return;
  }
  if (isCancelled?.() || !root.isConnected) return;
  if (document.fonts?.ready) {
    try {
      await document.fonts.ready;
    } catch {}
  }
  if (isCancelled?.() || !root.isConnected) return;

  for (const target of targets) {
    if (isCancelled?.() || !target.isConnected) continue;
    const source = rerender ? target.dataset.mermaidSource || "" : target.textContent || "";
    const id = "ctm-mermaid-" + ++mermaidSeq;
    const activeTheme = currentMermaidTheme();
    try {
      const result = await enqueueMermaid(async () => {
        if (mermaidThemeApplied !== activeTheme) {
          const fontFamily = getComputedStyle(document.body).fontFamily;
          mermaid.initialize({
            startOnLoad: false,
            securityLevel: "strict",
            theme: activeTheme,
            fontFamily,
            themeVariables: { fontFamily },
          });
          mermaidThemeApplied = activeTheme;
        }
        return mermaid.render(id, source);
      });
      if (isCancelled?.() || !target.isConnected) continue;
      const box = rerender ? target : document.createElement("div");
      if (!rerender) box.className = "mermaid-diagram";
      box.dataset.mermaidSource = source;
      box.dataset.mermaidTheme = activeTheme;
      box.classList.remove("mermaid-error");
      box.innerHTML = result.svg;
      if (!rerender) target.parentElement?.replaceWith(box);
    } catch {
      cleanupMermaidErrorDom(id);
      if (isCancelled?.() || !target.isConnected) continue;
      const box = rerender ? target : document.createElement("div");
      if (!rerender) box.className = "mermaid-diagram";
      delete box.dataset.mermaidSource;
      delete box.dataset.mermaidTheme;
      box.classList.add("mermaid-error");
      const note = document.createElement("p");
      note.className = "mermaid-error-note";
      note.textContent = "Mermaid 다이어그램을 렌더링할 수 없어 원본 코드를 표시합니다.";
      const pre = document.createElement("pre");
      const code = document.createElement("code");
      code.className = "language-mermaid";
      code.textContent = source;
      pre.append(code);
      box.replaceChildren(note, pre);
      if (!rerender) target.parentElement?.replaceWith(box);
    }
  }
}

export function useMermaid(ref: RefObject<HTMLElement | null>, deps: readonly unknown[]) {
  useEffect(() => {
    let cancelled = false;
    void renderMermaidBlocks(ref.current, false, () => cancelled);
    return () => {
      cancelled = true;
    };
  }, deps);

  useEffect(() => {
    let disconnected = false;
    const observer = new MutationObserver(() => {
      if (!disconnected && ref.current && ref.current.isConnected) {
        void renderMermaidBlocks(ref.current, true, () => disconnected);
      }
    });
    observer.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    return () => {
      disconnected = true;
      observer.disconnect();
    };
  }, [ref]);
}
