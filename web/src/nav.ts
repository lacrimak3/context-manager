import type React from "react";
import { appPath } from "./base";
import type { DocTab } from "./types";

export function inferSpaceFromPath(docPath: string): string | null {
  const parts = docPath.split("/");
  if (parts[0] === "knowledge" && parts[1] === "shared") return "shared";
  if (parts[0] === "knowledge" && parts[1] === "workspaces" && parts[2]) return parts[2];
  if ((parts[0] === "specs" || parts[0] === "tasks") && parts[1]) return parts[1];
  return null;
}

export function docHref(docPath: string, fallbackSpace?: string, tab?: DocTab): string {
  const ws = inferSpaceFromPath(docPath) ?? fallbackSpace ?? "";
  const p = new URLSearchParams();
  if (ws) p.set("ws", ws);
  p.set("doc", docPath);
  if (tab && tab !== "read") p.set("tab", tab);
  return appPath("?" + p.toString());
}

export function spaceHref(space: string): string {
  if (!space) return appPath();
  const p = new URLSearchParams();
  p.set("ws", space);
  return appPath("?" + p.toString());
}

export function viewHref(view: string, ws?: string): string {
  if (view === "overview") return appPath();
  const p = new URLSearchParams();
  if (ws) p.set("ws", ws);
  p.set("view", view);
  return appPath("?" + p.toString());
}

export function skillHref(skillPath: string, ws?: string, filePath?: string): string {
  const p = new URLSearchParams();
  if (ws) p.set("ws", ws);
  p.set("view", "skills");
  if (skillPath && skillPath !== "skills") p.set("skill", skillPath);
  if (filePath) p.set("file", filePath);
  return appPath("?" + p.toString());
}

export function isPlainLeftClick(e: React.MouseEvent): boolean {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;
}

export function spaClick(fn: () => void) {
  return (e: React.MouseEvent) => {
    if (!isPlainLeftClick(e)) return;
    e.preventDefault();
    fn();
  };
}
