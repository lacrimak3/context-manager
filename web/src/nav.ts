import type React from "react";
import { appPath } from "./base";
import type { DocTab } from "./types";

export function inferSpaceFromPath(docPath: string): string | null {
  const parts = docPath.split("/");
  if (parts[0] === "knowledge" && parts[1] === "shared") return "shared";
  if (parts[0] === "knowledge" && parts[1] === "workspaces" && parts[2]) return parts[2];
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
  const p = new URLSearchParams();
  if (space) p.set("ws", space);
  const qs = p.toString();
  return qs ? appPath("?" + qs) : appPath();
}

export function viewHref(view: string, ws?: string): string {
  const p = new URLSearchParams();
  if (view === "overview") {
    return appPath();
  }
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

export function deviceHref(deviceId?: string): string {
  const p = new URLSearchParams();
  p.set("view", "devices");
  if (deviceId) p.set("device", deviceId);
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
