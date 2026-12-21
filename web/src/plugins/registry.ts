import type React from "react";
import type { DocDetail, TreeNode } from "../types";
import type { PluginCreateTemplate, PluginSidebarSection, PluginViewDef, WebPlugin } from "./types";

const plugins: WebPlugin[] = [];

export function registerPlugin(plugin: WebPlugin): void {
  if (plugins.some((p) => p.name === plugin.name)) return;
  plugins.push(plugin);
}

export function getPlugins(): WebPlugin[] {
  return plugins;
}

export function findPlugin(name: string): WebPlugin | undefined {
  return plugins.find((p) => p.name === name);
}

export function matchPlugins(doc: DocDetail): WebPlugin[] {
  return plugins.filter((p) => (p.match ? p.match(doc) : false));
}

export function findPluginView(id: string): PluginViewDef | undefined {
  for (const p of plugins) {
    const found = p.views?.find((v) => v.id === id);
    if (found) return found;
  }
  return undefined;
}

export function allSidebarSections(space: string): PluginSidebarSection[] {
  const out: PluginSidebarSection[] = [];
  for (const p of plugins) {
    for (const sec of p.sidebarSections || []) {
      if (!sec.shouldShow || sec.shouldShow(space)) {
        out.push(sec);
      }
    }
  }
  return out;
}

export function allCreateTemplates(): PluginCreateTemplate[] {
  const out: PluginCreateTemplate[] = [];
  for (const p of plugins) {
    for (const tpl of p.createTemplates || []) {
      out.push(tpl);
    }
  }
  return out;
}

export function findCreateTemplate(kind: string): PluginCreateTemplate | undefined {
  return allCreateTemplates().find((t) => t.kind === kind);
}

export function decorateTreeNode(
  node: TreeNode,
): { icon?: React.ReactNode; badge?: React.ReactNode; strikethrough?: boolean } | null {
  for (const p of plugins) {
    if (!p.decorateNode) continue;
    const dec = p.decorateNode(node);
    if (dec) return dec;
  }
  return null;
}
