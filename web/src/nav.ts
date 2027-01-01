import type React from "react";
import { getActiveHost, getDefaultHost } from "./api";
import { appPath } from "./base";
import type { DocTab } from "./types";

function withHost(p: URLSearchParams, host?: string): URLSearchParams {
  const h = (host ?? getActiveHost()).trim();
  if (h && h !== getDefaultHost()) p.set("host", h);
  return p;
}

export function inferSpaceFromPath(docPath: string): string | null {
  const parts = docPath.split("/");
  if (parts[0] === "knowledge" && parts[1] === "shared") return "shared";
  if (parts[0] === "knowledge" && parts[1] === "workspaces" && parts[2]) return parts[2];
  return null;
}

export function docHref(docPath: string, fallbackSpace?: string, tab?: DocTab, host?: string): string {
  const ws = inferSpaceFromPath(docPath) ?? fallbackSpace ?? "";
  const p = withHost(new URLSearchParams(), host);
  if (ws) p.set("ws", ws);
  p.set("doc", docPath);
  if (tab && tab !== "read") p.set("tab", tab);
  return appPath("?" + p.toString());
}

export function spaceHref(space: string, host?: string): string {
  const p = withHost(new URLSearchParams(), host);
  if (space) p.set("ws", space);
  const qs = p.toString();
  return qs ? appPath("?" + qs) : appPath();
}

export function viewHref(view: string, ws?: string, host?: string): string {
  const p = withHost(new URLSearchParams(), host);
  if (view === "overview") {
    const qs = p.toString();
    return qs ? appPath("?" + qs) : appPath();
  }
  if (ws) p.set("ws", ws);
  p.set("view", view);
  return appPath("?" + p.toString());
}

export function skillHref(skillPath: string, ws?: string, filePath?: string, host?: string): string {
  const p = withHost(new URLSearchParams(), host);
  if (ws) p.set("ws", ws);
  p.set("view", "skills");
  if (skillPath && skillPath !== "skills") p.set("skill", skillPath);
  if (filePath) p.set("file", filePath);
  return appPath("?" + p.toString());
}

export function deviceHref(deviceId?: string, host?: string): string {
  const p = withHost(new URLSearchParams(), host);
  p.set("view", "hosts");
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
