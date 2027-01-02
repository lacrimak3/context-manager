export type ThemeChoice = "system" | "light" | "dark";

export interface SessionInfo {
  authenticated: boolean;
  require_auth: boolean;
  device_id?: string;
  device_name?: string;
}

export interface OverviewSpace {
  id: string;
  docs: number;
  by_type?: Record<string, number>;
  attention: number;
  unverified?: number;
  demoted?: number;
  stale?: number;
}

export interface OverviewData {
  spaces: OverviewSpace[];
  attention: number;
}

export interface TreeNode {
  name: string;
  path: string;
  kind: "folder" | "doc";
  title?: string;
  type?: string;
  status?: string;
  trust?: string;
  demoted?: boolean;
  doc_count?: number;
  children?: TreeNode[];
}

export interface WorkspaceTree {
  id: string;
  nodes: TreeNode[];
}

export interface Neighbor {
  path: string;
  title: string;
  type?: string;
  status?: string;
  trust?: string;
  description?: string;
}

export interface ActorTime {
  by: string;
  at: string;
}

export interface InspectResult<T = unknown> {
  plugin: string;
  summary?: string;
  data?: T;
}

export interface DocSourceRef {
  id?: string;
  title?: string;
  resource?: string;
  last_modified?: string;
  author?: string;
}

export interface RawDoc {
  path: string;
  is_index?: boolean;
  type?: string;
  title?: string;
  description?: string;
  resource?: string;
  status?: string;
  trust?: string;
  demoted?: boolean;
  stale?: boolean;
  stale_after?: string;
  superseded_by?: string;
  tags?: string[];
  generated?: ActorTime;
  verified?: ActorTime[];
  sources?: DocSourceRef[];
  meta?: Record<string, unknown>;
  body?: string;
  source?: string;
  base?: string;
}

export interface RawDocDetail {
  doc: RawDoc;
  space: string;
  superseded_target?: string;
  outgoing?: Neighbor[];
  backlinks?: Neighbor[];
  inspect?: InspectResult[];
  editable: boolean;
  edit_reason?: string;
}

export interface DocDetail {
  path: string;
  is_index?: boolean;
  space: string;
  type: string;
  title: string;
  description?: string;
  resource?: string;
  status: string;
  trust: string;
  demoted?: boolean;
  stale?: boolean;
  stale_after?: string;
  superseded_by?: string;
  superseded_target?: string;
  tags?: string[];
  generated?: ActorTime;
  verified?: ActorTime[];
  sources?: DocSourceRef[];
  outgoing?: Neighbor[];
  backlinks?: Neighbor[];
  meta?: Record<string, unknown>;
  inspect?: InspectResult[];
  body: string;
  source: string;
  base: string;
  editable: boolean;
  edit_reason?: string;
}

export function normalizeDocDetail(raw: RawDocDetail): DocDetail {
  const d = raw.doc;
  return {
    path: d.path,
    is_index: d.is_index,
    space: raw.space,
    type: d.type || "",
    title: d.title || "",
    description: d.description,
    resource: d.resource,
    status: d.status || "",
    trust: d.trust || "",
    demoted: d.demoted,
    stale: d.stale,
    stale_after: d.stale_after,
    superseded_by: d.superseded_by,
    superseded_target: raw.superseded_target,
    tags: d.tags,
    generated: d.generated,
    verified: d.verified,
    sources: d.sources || [],
    outgoing: raw.outgoing || [],
    backlinks: raw.backlinks || [],
    meta: d.meta,
    inspect: raw.inspect,
    body: (d.body || "").replace(/\r\n/g, "\n").trim(),
    source: d.source || "",
    base: d.base || "",
    editable: raw.editable,
    edit_reason: raw.edit_reason,
  };
}

export interface CommitEntry {
  id: string;
  at: number;
  subject: string;
  body?: string;
  paths: string[];
}

export interface AttentionItem {
  path: string;
  space: string;
  type: string;
  title: string;
  description?: string;
  trust: string;
  status?: string;
  demoted?: boolean;
  stale?: boolean;
}

export interface ValidationIssue {
  path: string;
  code: string;
  severity: string;
  message: string;
}

export interface SkillUpdate {
  source: string;
  summary?: string;
}

export interface AttentionData {
  items: AttentionItem[];
  skills: SkillUpdate[];
  history?: CommitEntry[];
  issues?: ValidationIssue[];
}

export interface ViaEdge {
  from: string;
  type: string;
  direction: string;
}

export interface EpistemicAlert {
  path: string;
  target: string;
  target_title?: string;
  type: string;
  direction: string;
}

export interface SearchHit {
  path: string;
  space: string;
  type: string;
  title: string;
  description?: string;
  status: string;
  trust: string;
  snippet?: string;
  graph_boost?: number;
  graph_expanded?: boolean;
  via_edges?: ViaEdge[];
  epistemic_alerts?: EpistemicAlert[];
}

export interface SearchResponse {
  items?: SearchHit[];
  total?: number;
  expand_hops?: number;
  epistemic_alerts?: EpistemicAlert[];
}

export interface SkillInfo {
  id: string;
  name: string;
  source: string;
  description?: string;
  path: string;
  enabled: boolean;
  problem?: string;
}

export interface SkillEntry {
  name: string;
  path: string;
  kind: "source" | "folder" | "skill" | "file";
  skill?: SkillInfo;
  skills: number;
  enabled: number;
  size?: number;
  url?: string;
  missing?: boolean;
  update?: string;
}

export interface SkillBrowseData {
  path: string;
  source?: string;
  own?: boolean;
  url?: string;
  missing?: boolean;
  skill?: SkillInfo;
  update?: SkillUpdate;
  entries: SkillEntry[];
  skills?: SkillInfo[];
}

export interface SkillFileResponse {
  path: string;
  name: string;
  source: string;
  content?: string;
  binary?: boolean;
  markdown?: boolean;
  meta?: Record<string, unknown>;
  body?: string;
}

export interface HelpPage {
  command: string;
  title?: string;
  group?: string;
  parent?: string;
  plugin?: string;
  content: string;
}

export interface SkillTargetOverride {
  include?: string[];
  exclude?: string[];
}

export interface DeviceSkillsConfig {
  selected: string[];
  targets?: Record<string, SkillTargetOverride>;
}

export interface DeviceInfo {
  id: string;
  name: string;
  kind: "host" | "peer" | string;
  self?: boolean;
  created_at?: string;
  last_seen_at?: string;
  last_synced_at?: string;
  skills: DeviceSkillsConfig;
}

export interface SkillSource {
  name: string;
  kind: string;
  url?: string;
  missing?: boolean;
  skills: SkillInfo[];
}

export interface DevicesResponse {
  caller_device_id: string;
  devices: DeviceInfo[];
  catalog: SkillSource[];
  default_targets: string[];
}

export interface DeviceSkillApplyResult {
  device: DeviceInfo;
  skills?: SkillInfo[];
}

export interface PeerInfo {
  id: string;
  name: string;
  created_at: string;
  last_seen_at?: string;
}

export interface PeersResponse {
  peers: PeerInfo[];
}

export interface PairingTicket {
  code: string;
  expires_at: string;
}

export interface GuideDoc {
  name: string;
  title: string;
  description?: string;
  content: string;
}

export interface PluginHelpData {
  name: string;
  title?: string;
  description?: string;
  guide?: GuideDoc;
  commands?: HelpPage[];
}

export interface HelpData {
  pages: HelpPage[];
  setup: string;
  start_guide: string;
  guides: GuideDoc[];
  plugins?: PluginHelpData[];
}

export type ToastTone = "default" | "error";
export type DocTab = "read" | "edit" | "history";
