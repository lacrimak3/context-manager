export type ThemeChoice = "system" | "light" | "dark";

export interface OverviewSpace {
  id: string;
  docs: number;
  specs: number;
  tasks: number;
  attention: number;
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

export interface CheckItem {
  index: number;
  text: string;
  checked: boolean;
}

export interface SpecItem {
  id: string;
  kind: string;
  text: string;
  resolved?: boolean;
}

export interface Spec {
  id: string;
  path: string;
  title: string;
  description?: string;
  status: string;
  trust: string;
  demoted?: boolean;
  tasks_total?: number;
  tasks_done?: number;
  open_questions?: number;
  items?: SpecItem[];
}

export interface Task {
  id: string;
  path: string;
  title: string;
  description?: string;
  status: string;
  priority: string;
  owner?: string;
  updated?: string;
  spec?: string;
  covers?: string[];
  depends_on?: string[];
  open_deps?: string[];
  blocked?: boolean;
  frontier?: boolean;
  check_done: number;
  check_total: number;
  checks?: CheckItem[];
  next?: string;
}

export interface SpecGroup {
  spec: Spec;
  tasks: Task[];
}

export interface WorkspaceTree {
  id: string;
  knowledge: TreeNode[];
  specs: SpecGroup[];
  orphan_tasks: Task[];
}

export interface Neighbor {
  path: string;
  title: string;
  type?: string;
  status?: string;
}

export interface ActorTime {
  by: string;
  at: string;
}

export interface DocDetail {
  path: string;
  layer: string;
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
  sources?: { id?: string; title?: string; resource?: string; last_modified?: string; author?: string }[];
  outgoing?: Neighbor[];
  backlinks?: Neighbor[];
  meta?: Record<string, unknown>;
  body: string;
  html: string;
  source: string;
  base: string;
  editable: boolean;
  edit_reason?: string;
  spec?: Spec;
  spec_tasks?: Task[];
  task?: Task;
  spec_path?: string;
  dep_tasks?: { id: string; title: string; status: string; path?: string }[];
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
  history: CommitEntry[];
  issues: ValidationIssue[];
}

export interface SearchHit {
  path: string;
  space: string;
  layer: string;
  type: string;
  title: string;
  description?: string;
  status: string;
  trust: string;
  snippet?: string;
}

export interface SearchResponse {
  items?: SearchHit[];
  results?: SearchHit[];
  hits?: SearchHit[];
  total?: number;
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

export interface HelpPage {
  command: string;
  title?: string;
  group?: string;
  parent?: string;
  content: string;
}

export interface HelpData {
  pages: HelpPage[];
  setup: string;
  start_guide: string;
  spec_guide: string;
  task_guide: string;
}

export type ToastTone = "default" | "error";
export type DocTab = "read" | "edit" | "history";
