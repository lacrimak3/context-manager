import type React from "react";
import type { DocDetail, InspectResult, ToastTone, TreeNode } from "../types";

export interface PluginHostActions {
  selectDoc: (path: string) => void;
  selectView: (view: string) => void;
  openCreate: (kind: string, opts?: { folder?: string; meta?: Record<string, string> }) => void;
  refreshTree: () => void;
  reloadDoc: () => Promise<void>;
  toast: (msg: string, tone?: ToastTone) => void;
}

export interface PluginDocContext {
  doc: DocDetail;
  inspect?: InspectResult;
  proseRef: React.RefObject<HTMLDivElement | null>;
  host: PluginHostActions;
}

export interface PluginViewContext {
  activeSpace: string;
  refreshTick: number;
  host: PluginHostActions;
}

export interface PluginSidebarContext {
  activeSpace: string;
  activeView: string;
  activeDocPath: string;
  refreshTick: number;
  host: PluginHostActions;
  closeMobile?: () => void;
}

export interface PluginViewDef {
  id: string;
  title: string;
  render: (ctx: PluginViewContext) => React.ReactNode;
}

export interface PluginSidebarSection {
  id: string;
  title: string;
  viewId?: string;
  createKind?: string;
  shouldShow?: (space: string) => boolean;
  render: (ctx: PluginSidebarContext) => React.ReactNode;
}

export interface PluginDocViewHooks {
  getId?: (doc: DocDetail, inspect?: InspectResult) => string | undefined;
  statusOptions?: (doc: DocDetail) => string[] | null;
  showVerify?: boolean;
  renderHeaderActions?: (ctx: PluginDocContext) => React.ReactNode;
  renderMetaBadges?: (ctx: PluginDocContext) => React.ReactNode;
  renderMetaValue?: (key: string, value: string, ctx: PluginDocContext) => React.ReactNode | undefined;
  renderBeforeBody?: (ctx: PluginDocContext) => React.ReactNode;
  renderAfterBody?: (ctx: PluginDocContext) => React.ReactNode;
  renderCustomView?: (ctx: PluginDocContext) => React.ReactNode;
  onProseRendered?: (ctx: PluginDocContext) => void;
  onProseClick?: (e: React.MouseEvent<HTMLDivElement>, ctx: PluginDocContext) => Promise<boolean> | boolean;
}

export interface PluginCreateExtraProps {
  space: string;
  extra: Record<string, string>;
  setExtra: React.Dispatch<React.SetStateAction<Record<string, string>>>;
}

export interface PluginCreateTemplate {
  kind: string;
  label: string;
  titlePlaceholder: string;
  pathLabel?: string;
  pathPlaceholder?: string;
  bodyLabel?: string;
  renderExtraFields?: (props: PluginCreateExtraProps) => React.ReactNode;
  buildRequest: (input: {
    space: string;
    title: string;
    relPath: string;
    body: string;
    extra: Record<string, string>;
  }) => {
    space: string;
    path: string;
    type: string;
    title: string;
    status?: string;
    body: string;
    meta?: Record<string, unknown>;
    by: string;
  };
}

export interface PluginHelpItem {
  id: string;
  label: string;
  content?: string;
  render?: () => React.ReactNode;
}

export interface PluginHelpDef {
  items?: PluginHelpItem[];
}

export interface WebPlugin {
  name: string;
  match?: (doc: DocDetail) => boolean;
  views?: PluginViewDef[];
  sidebarSections?: PluginSidebarSection[];
  decorateNode?: (node: TreeNode) => { icon?: React.ReactNode; badge?: React.ReactNode; strikethrough?: boolean } | null;
  docView?: PluginDocViewHooks;
  createTemplates?: PluginCreateTemplate[];
  help?: PluginHelpDef;
}
