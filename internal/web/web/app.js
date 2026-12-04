"use strict";
const $ = id => document.getElementById(id);
const SVG_NS = "http://www.w3.org/2000/svg";
const MERMAID_CDN_URL = "https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.min.js";
const MERMAID_CDN_SRI = "sha384-rbtjAdnIQE/aQJGEgXrVUlMibdfTSa4PQju4HDhN3sR2PmaKFzhEafuePsl9H/9I";
let mermaidLoader = null, mermaidSeq = 0, mermaidThemeApplied = "";
function currentMermaidTheme() {
  const mode = document.documentElement.dataset.theme || "system";
  if (mode === "dark") return "dark";
  if (mode === "light") return "default";
  return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "default";
}
function loadMermaid() {
  if (window.mermaid) return Promise.resolve(window.mermaid);
  if (mermaidLoader) return mermaidLoader;
  mermaidLoader = new Promise((resolve, reject) => {
    const script = document.createElement("script");
    script.src = MERMAID_CDN_URL;
    script.integrity = MERMAID_CDN_SRI;
    script.crossOrigin = "anonymous";
    script.async = true;
    script.onload = () => {
      if (window.mermaid) resolve(window.mermaid);
      else { mermaidLoader = null; reject(new Error("mermaid unavailable")); }
    };
    script.onerror = () => { mermaidLoader = null; script.remove(); reject(new Error("mermaid load failed")); };
    document.head.append(script);
  });
  return mermaidLoader;
}
function cleanupMermaidErrorDom(id) {
  for (const orphanId of [id, "d" + id]) {
    const node = document.getElementById(orphanId);
    if (node && !node.closest("#doc-content, #skill-file-content")) node.remove();
  }
}
async function renderMermaidBlocks(root, rerender = false) {
  if (!root) return;
  const targets = rerender
    ? Array.from(root.querySelectorAll(".mermaid-diagram[data-mermaid-source]"))
    : Array.from(root.querySelectorAll("pre > code.language-mermaid"));
  if (!targets.length) return;
  let mermaid;
  try { mermaid = await loadMermaid(); } catch (_) { return; }
  if (!root.isConnected) return;
  const theme = currentMermaidTheme();
  if (mermaidThemeApplied !== theme) {
    mermaid.initialize({startOnLoad: false, securityLevel: "strict", theme});
    mermaidThemeApplied = theme;
  }
  for (const target of targets) {
    if (!target.isConnected) continue;
    const source = rerender ? target.dataset.mermaidSource : (target.textContent || "");
    const id = "ctm-mermaid-" + (++mermaidSeq);
    try {
      const result = await mermaid.render(id, source);
      if (!target.isConnected) continue;
      const box = rerender ? target : el("div", "mermaid-diagram");
      box.dataset.mermaidSource = source;
      box.classList.remove("mermaid-error");
      box.innerHTML = result.svg;
      if (!rerender) target.parentElement.replaceWith(box);
    } catch (_) {
      cleanupMermaidErrorDom(id);
      if (!target.isConnected) continue;
      const box = rerender ? target : el("div", "mermaid-diagram");
      delete box.dataset.mermaidSource;
      box.classList.add("mermaid-error");
      const note = el("p", "mermaid-error-note", "Mermaid 다이어그램을 렌더링할 수 없어 원본 코드를 표시합니다.");
      const pre = el("pre");
      pre.append(el("code", "language-mermaid", source));
      box.replaceChildren(note, pre);
      if (!rerender) target.parentElement.replaceWith(box);
    }
  }
}
function rerenderMermaid() {
  if (mermaidThemeApplied === currentMermaidTheme()) return;
  for (const id of ["doc-content", "skill-file-content"]) {
    const root = $(id);
    if (root && !root.closest(".view[hidden]") && root.querySelector(".mermaid-diagram[data-mermaid-source]")) renderMermaidBlocks(root, true);
  }
}
const ICONS = {
  more: ["M5 12h.01", "M12 12h.01", "M19 12h.01"],
  book: ["M4 3h6a3 3 0 0 1 3 3v15a4 4 0 0 0-4-2H4z", "M13 6a3 3 0 0 1 3-3h5v16h-4a4 4 0 0 0-4 2"],
  edit: ["m16 3 5 5-12 12-6 1 1-6z", "m14 5 5 5"],
  search: ["m21 21-4.35-4.35", "M19 11a8 8 0 1 1-16 0 8 8 0 0 1 16 0"],
  sliders: ["M4 6h16", "M4 12h16", "M4 18h16", "M8 4v4", "M16 10v4", "M11 16v4"],
  check: ["M9 11l3 3 8-8", "M20 12v6a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h9"],
  layers: ["m12 3 9 5-9 5-9-5z", "m3 13 9 5 9-5", "m3 17.5 9 5 9-5"],
  package: ["m21 8-9-5-9 5v8l9 5 9-5z", "m3 8 9 5 9-5", "M12 13v8"],
  "arrow-left": ["m12 19-7-7 7-7", "M5 12h14"],
  "chevron-right": ["m9 18 6-6-6-6"],
  "chevron-down": ["m6 9 6 6 6-6"],
  folder: ["M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v10H3z"],
  "file-text": ["M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z", "M14 2v6h6", "M8 13h8", "M8 17h8"],
  sun: ["M12 3v2", "M12 19v2", "M3 12h2", "M19 12h2", "m5.64 5.64 1.42 1.42", "m16.94 16.94 1.42 1.42", "m5.64 18.36 1.42-1.42", "m16.94 7.06 1.42-1.42", "M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8"],
  moon: ["M20.5 13A8.5 8.5 0 0 1 11 3.5 8.5 8.5 0 1 0 20.5 13z"],
  monitor: ["M4 3h16a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z", "M8 22h8", "M12 18v4"]
};
function icon(name, className = "") {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "icon" + (className ? " " + className : ""));
  svg.setAttribute("aria-hidden", "true");
  for (const shape of ICONS[name] || ICONS["file-text"]) {
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("d", shape);
    svg.append(path);
  }
  return svg;
}
document.querySelectorAll("[data-icon]").forEach(node => node.replaceWith(icon(node.dataset.icon)));

const TABS = {concepts: "지식", specs: "스펙", tasks: "작업"};
const SPACE_FILTERS = {
  concepts: {default: "open", options: ["open", "active", "draft", "deprecated", "all"]},
  specs: {default: "open", options: ["open", "active", "draft", "done", "deprecated", "all"]},
  tasks: {default: "open", options: ["open", "doing", "review", "todo", "blocked", "waiting", "done", "deprecated", "all"]}
};
const SPEC_STATUS_ORDER = {active: 0, draft: 1, done: 2, deprecated: 3};
const PRIORITIES = {high: "높음", normal: "보통", low: "낮음"};
let lastSpaceFilter = {};
function isClosedStatus(status) {
  return status === "deprecated" || status === "done";
}
function docStatusOf(item, fallback = "") {
  return item?.status || fallback;
}
function taskStatusOf(task) {
  if (task.blocked && task.status === "todo") return "blocked";
  return task.status || "todo";
}
function trustStatusOf(item) {
  if (item?.demoted) return "demoted";
  return item?.trust || "unverified";
}
function isConfirmedDoc(item) {
  return !!item && !item.demoted && (item.trust === "human-reviewed" || item.trust === "machine-confirmed");
}
function spaceFilterOf(tab, raw) {
  const cfg = SPACE_FILTERS[tab] || SPACE_FILTERS.concepts;
  return cfg.options.includes(raw) ? raw : cfg.default;
}
function matchesSpecFilter(spec, filter) {
  const st = docStatusOf(spec, "draft");
  if (filter === "all") return true;
  if (filter === "open") return st === "active" || st === "draft";
  return st === filter;
}
function matchesTaskFilter(task, filter) {
  const st = taskStatusOf(task);
  if (filter === "all") return true;
  if (filter === "open") return !isClosedStatus(st);
  return st === filter;
}

let epoch = 0, doc = null, editing = false, editSources = [], editInitial = "", change = null, cachedSpaces = null;
let statusTimer, searchTimer, searchFocus, lastUrl = location.href;

function el(tag, className = "", text = "") {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text) node.textContent = text;
  return node;
}
function message(label) {
  clearTimeout(statusTimer);
  $("status").textContent = label;
  if (label) statusTimer = setTimeout(() => { $("status").textContent = ""; }, 3000);
}
async function copyText(text) {
  if (!text) return;
  let copied = false;
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      copied = true;
    } catch (_) {}
  }
  if (!copied) {
    const area = el("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.opacity = "0";
    document.body.append(area);
    area.select();
    try { copied = document.execCommand("copy"); } catch (_) {}
    area.remove();
  }
  message(copied ? "복사됨" : "복사 실패");
}
function copyChip(value, label) {
  const btn = el("button", "slug-id copy-chip", value);
  btn.type = "button";
  btn.title = "클릭하여 복사";
  btn.setAttribute("aria-label", label + " 복사: " + value);
  btn.addEventListener("click", () => { copyText(value).catch(report); });
  return btn;
}
function report(error) { message(error?.message || "요청 실패"); }
async function api(operation, params = {}, body = null) {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) if (value !== null && value !== undefined && value !== "") query.set(key, value);
  const response = await fetch("/api/" + operation + "?" + query, body === null ? {} : {
    method: "POST", headers: {"Content-Type": "application/json", "X-CTM": "1"}, body: JSON.stringify(body)
  });
  const result = await response.json().catch(() => ({error: "응답 오류"}));
  if (!response.ok) {
    const error = new Error(result.error || "요청 실패");
    error.code = result.code;
    error.status = response.status;
    error.conflicts = Array.isArray(result.conflicts) ? result.conflicts : [];
    error.doneTarget = result.target || "";
    error.doneMessage = result.message || "";
    error.items = Array.isArray(result.items) ? result.items : [];
    throw error;
  }
  return result;
}
function spaceLabel(id) { return id === "shared" ? "공용" : id; }
function moment(unix) {
  const d = new Date(unix * 1000), two = n => String(n).padStart(2, "0");
  return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()) + " " + two(d.getHours()) + ":" + two(d.getMinutes());
}
function button(id, action) { $(id).addEventListener("click", () => Promise.resolve().then(action).catch(report)); }
function busy(node, on) { node.setAttribute("aria-busy", String(on)); node.disabled = on; }
function empty(node, label) { node.replaceChildren(el("p", "empty-state", label)); }

function trustMarks(item, {draftQuiet = false} = {}) {
  const marks = [];
  const closed = isClosedStatus(item.status);
  const draftKnowledge = draftQuiet && item.status === "draft";
  if (!closed && !draftKnowledge) {
    if (item.demoted) marks.push({label: "demoted", warn: true});
    else if (item.trust === "unverified") marks.push({label: "unverified", warn: true});
    if (item.stale) marks.push({label: "stale", warn: true});
  }
  if (draftKnowledge) marks.push({label: "draft", warn: false});
  if (item.status === "deprecated") marks.push({label: "deprecated", warn: true});
  else if (item.status === "done") marks.push({label: "done", warn: false});
  return marks;
}

function statusPill(status) {
  const cls = ["doing", "review", "todo", "blocked", "waiting", "done", "active", "draft", "deprecated", "missing"].includes(status) ? "status-pill status-" + status : "status-pill";
  return el("span", cls, status);
}

function row(title, {sub = "", subNodes = null, excerpt = "", excerptClass = "", trailing = "", iconName = "file-text", leading = null, marks = [], rowClass = "", onClick}) {
  const wrap = el("div", "entry-wrap"); wrap.setAttribute("role", "listitem");
  const node = el("button", "file-row" + (rowClass ? " " + rowClass : "")); node.type = "button";
  node.append(leading || icon(iconName, "item-icon"));
  const main = el("span", "item-main"), head = el("span", "item-head");
  head.append(el("span", "item-title", title));
  for (const mark of marks) {
    const label = typeof mark === "string" ? mark : mark.label;
    const cls = typeof mark === "object" && mark.warn ? "mark mark-warn" : "mark";
    head.append(el("span", cls, label));
  }
  main.append(head);
  if (subNodes && subNodes.length) {
    const subWrap = el("span", "item-sub item-meta");
    subWrap.append(...subNodes);
    main.append(subWrap);
  } else if (sub) {
    main.append(el("span", "item-sub", sub));
  }
  if (excerpt) main.append(el("span", "item-excerpt" + (excerptClass ? " " + excerptClass : ""), excerpt));
  node.append(main);
  if (trailing) node.append(el("span", "item-trailing", trailing));
  node.append(icon("chevron-right"));
  node.addEventListener("click", () => Promise.resolve().then(onClick).catch(report));
  wrap.append(node);
  return wrap;
}

function params() { return Object.fromEntries(new URL(location.href).searchParams); }
async function go(next, replace = false, hash = "") {
  if (!(await leaveEdit())) return;
  const url = new URL(location.origin + "/");
  for (const [key, value] of Object.entries(next)) if (value) url.searchParams.set(key, value);
  if (hash) url.hash = hash.startsWith("#") ? hash : "#" + hash;
  history[replace ? "replaceState" : "pushState"]({}, "", url);
  lastUrl = url.href;
  await render();
}
let shownUrl = "";
function show(id) {
  const fresh = shownUrl !== location.href;
  shownUrl = location.href;
  for (const view of document.querySelectorAll("main > .view")) view.hidden = view.id !== id;
  closeMenu();
  if (fresh && !location.hash) window.scrollTo(0, 0);
  return fresh;
}
async function render() {
  const p = params(), current = ++epoch;
  closeSearch(false);
  if (p.view) refreshBadge();
  const views = {space: openSpace, doc: openDoc, attention: openAttention, change: openChange, "skill-file": openSkillFile, skills: openSkills, help: openHelp};
  await (views[p.view] || openOverview)(p, current);
}
function showBadge(count) {
  const badge = $("attention-badge");
  badge.hidden = !count; badge.textContent = count;
  $("attention-open").setAttribute("aria-label", count ? "확인 " + count + "건" : "확인");
}
async function refreshBadge() {
  try { showBadge((await api("attention-count")).count); } catch (_) {}
}

async function openOverview(_, current) {
  show("overview-view"); $("overview-error").textContent = "";
  try {
    const overview = await api("overview");
    if (current !== epoch) return;
    cachedSpaces = overview.spaces.map(s => s.id);
    showBadge(overview.attention);
    $("spaces").replaceChildren();
    for (const space of overview.spaces) {
      const counts = ["지식 " + space.concepts, space.specs ? "스펙 " + space.specs : "", space.tasks ? "작업 " + space.tasks : ""].filter(Boolean).join(" · ");
      $("spaces").append(row(spaceLabel(space.id), {sub: counts, iconName: "folder", trailing: space.attention ? "확인 " + space.attention : "",
        onClick: () => go({view: "space", id: space.id})}));
    }
  } catch (error) { if (current === epoch) $("overview-error").textContent = error.message; }
}

function renderFilterBar(id, tab, filter, totalCount, dir = "") {
  const bar = $("space-filters");
  const cfg = SPACE_FILTERS[tab] || SPACE_FILTERS.concepts;
  if (totalCount === 0 && filter === cfg.default) {
    bar.hidden = true;
    bar.replaceChildren();
    return;
  }
  bar.hidden = false;
  bar.replaceChildren(...cfg.options.map(option => {
    const btn = el("button", "filter-chip" + (option === filter ? " active" : ""), option);
    btn.type = "button";
    btn.dataset.status = option;
    btn.setAttribute("aria-pressed", String(option === filter));
    btn.addEventListener("click", () => {
      if (option === filter) return;
      const next = {view: "space", id, tab, status: option === cfg.default ? "" : option};
      if (tab === "concepts" && dir) next.dir = dir;
      go(next, true).catch(report);
    });
    return btn;
  }));
}

function taskRow(task, open) {
  const st = taskStatusOf(task);
  const subNodes = [el("span", "slug-id", task.id)];
  if (task.owner) subNodes.push(el("span", "meta-chip", "@" + task.owner));
  if (task.covers?.length) subNodes.push(el("span", "meta-chip", task.covers.join(", ")));
  if (task.priority && task.priority !== "normal") subNodes.push(el("span", "meta-chip", PRIORITIES[task.priority] || task.priority));
  let excerpt = "", excerptClass = "";
  if (task.problem) {
    excerpt = "확인 필요: " + task.problem;
    excerptClass = "item-warn";
  } else if (!isClosedStatus(task.status) && task.blocked && task.open_deps?.length) {
    excerpt = "선행 대기: " + task.open_deps.join(", ");
    excerptClass = "item-blocked";
  } else if (task.next) {
    excerpt = "다음: " + task.next;
  }
  return row(task.title, {
    leading: statusPill(st),
    subNodes,
    excerpt,
    excerptClass,
    trailing: task.check_total ? task.check_done + "/" + task.check_total : "",
    rowClass: "task-row",
    onClick: () => open(task.path)
  });
}

function renderTaskGroups(list, allTasks, filteredTasks, allSpecs, open) {
  const specMap = new Map((allSpecs || []).map(s => [s.id, s]));
  const totalBySpec = new Map();
  for (const t of allTasks || []) {
    if (!t.spec || t.status === "deprecated") continue;
    const rec = totalBySpec.get(t.spec) || {done: 0, total: 0};
    rec.total++;
    if (t.status === "done") rec.done++;
    totalBySpec.set(t.spec, rec);
  }
  const bySpec = new Map(), standalone = [];
  for (const t of filteredTasks) {
    if (t.spec) {
      if (!bySpec.has(t.spec)) bySpec.set(t.spec, []);
      bySpec.get(t.spec).push(t);
    } else {
      standalone.push(t);
    }
  }
  const specIDs = [...bySpec.keys()].sort((a, b) => {
    const sa = specMap.get(a), sb = specMap.get(b);
    const oa = sa ? (SPEC_STATUS_ORDER[docStatusOf(sa, "draft")] ?? 4) : 5;
    const ob = sb ? (SPEC_STATUS_ORDER[docStatusOf(sb, "draft")] ?? 4) : 5;
    if (oa !== ob) return oa - ob;
    return a.localeCompare(b);
  });
  if (!specIDs.length) {
    list.classList.remove("grouped-list");
    const entries = el("div", "entries task-entries");
    entries.setAttribute("role", "list");
    for (const t of standalone) entries.append(taskRow(t, open));
    list.append(entries);
    return;
  }
  list.classList.add("grouped-list");
  for (const slug of specIDs) {
    const spec = specMap.get(slug);
    const group = el("section", "task-group");
    const counts = totalBySpec.get(slug) || {done: 0, total: 0};
    const progress = spec ? spec.tasks_done + "/" + spec.tasks_total : counts.done + "/" + counts.total;
    const head = spec ? el("button", "task-group-head task-group-link") : el("div", "task-group-head");
    if (spec) {
      head.type = "button";
      head.addEventListener("click", () => open(spec.path).catch(report));
    }
    const status = spec ? docStatusOf(spec, "draft") : "missing";
    const info = el("span", "task-group-main");
    const line = el("span", "task-group-line");
    line.append(statusPill(status), el("span", "task-group-title", spec ? spec.title : slug));
    info.append(line, el("span", "slug-id", slug));
    head.append(info, el("span", "task-group-progress", progress));
    if (spec) head.append(icon("chevron-right"));
    const entries = el("div", "entries task-entries");
    entries.setAttribute("role", "list");
    for (const t of bySpec.get(slug)) entries.append(taskRow(t, open));
    group.append(head, entries);
    list.append(group);
  }
  if (standalone.length) {
    const group = el("section", "task-group");
    const head = el("div", "task-group-head");
    const info = el("span", "task-group-main");
    info.append(el("span", "task-group-title", "단독 작업"));
    const doneCount = (allTasks || []).filter(t => !t.spec && t.status === "done").length;
    const totalCount = (allTasks || []).filter(t => !t.spec && t.status !== "deprecated").length;
    head.append(info, el("span", "task-group-progress", doneCount + "/" + totalCount));
    const entries = el("div", "entries task-entries");
    entries.setAttribute("role", "list");
    for (const t of standalone) entries.append(taskRow(t, open));
    group.append(head, entries);
    list.append(group);
  }
}

async function openSpace(p, current) {
  show("space-view");
  let tab = TABS[p.tab] ? p.tab : "concepts";
  const selectTab = () => {
    for (const node of $("space-tabs").children) {
      const selected = node.dataset.tab === tab;
      node.classList.toggle("selected", selected); node.setAttribute("aria-selected", String(selected));
    }
  };
  $("space-title").textContent = spaceLabel(p.id);
  const isShared = p.id === "shared";
  $("space-more-wrap").hidden = isShared;
  $("tab-specs").hidden = isShared;
  $("tab-tasks").hidden = isShared;
  if (isShared && tab !== "concepts") tab = "concepts";
  const dir = tab === "concepts" ? (p.dir || "").replace(/\/+$/, "") : "";
  const filter = spaceFilterOf(tab, p.status);
  const cfg = SPACE_FILTERS[tab] || SPACE_FILTERS.concepts;
  lastSpaceFilter[p.id + ":" + tab] = filter === cfg.default ? "" : filter;
  $("space-path").textContent = dir ? spaceLabel(p.id) + " / " + dir.split("/").join(" / ") : "";
  $("space-back").setAttribute("aria-label", dir ? "상위 폴더" : "지식 목록");
  $("space-back").setAttribute("title", dir ? "상위 폴더" : "지식 목록");
  selectTab();
  $("space-error").textContent = ""; $("space-list").replaceChildren();
  $("space-list").classList.remove("grouped-list");
  $("space-list").setAttribute("aria-busy", "true");
  try {
    const space = await api("space", {id: p.id, dir: tab === "concepts" ? dir : "", status: tab === "concepts" ? filter : ""});
    if (current !== epoch) return;
    selectTab();
    const list = $("space-list"), open = path => go({view: "doc", path});
    const folders = space.folders || [];
    const docs = space.docs || [];
    const allItems = tab === "specs" ? (space.specs || []) : tab === "tasks" ? (space.tasks || []) : [];
    const filterCount = tab === "concepts" ? 1 : allItems.length;
    renderFilterBar(p.id, tab, filter, filterCount, dir);
    if (tab === "specs") {
      const filtered = allItems.filter(spec => matchesSpecFilter(spec, filter));
      for (const spec of filtered) {
        const marks = trustMarks(spec);
        const markLabels = new Set(marks.map(m => m.label));
        const specStatus = docStatusOf(spec, "draft");
        const specTrust = trustStatusOf(spec);
        const meta = [
          !markLabels.has(specStatus) ? specStatus : "",
          !isClosedStatus(specStatus) && !markLabels.has(specTrust) ? specTrust : "",
          spec.tasks_total ? "작업 " + spec.tasks_done + "/" + spec.tasks_total : "",
          spec.open_questions?.length ? "미정 " + spec.open_questions.length : ""
        ].filter(Boolean).join(" · ");
        const subNodes = [el("span", "slug-id", spec.id)];
        if (meta) subNodes.push(el("span", "", meta));
        list.append(row(spec.title, {
          subNodes,
          marks,
          excerpt: spec.problem ? "확인 필요: " + spec.problem : spec.description || "",
          onClick: () => open(spec.path)
        }));
      }
      if (!filtered.length) empty(list, allItems.length && filter !== "all" ? filter + " 스펙 없음" : "스펙 없음");
    }
    if (tab === "tasks") {
      const filtered = allItems.filter(task => matchesTaskFilter(task, filter));
      if (filtered.length) {
        renderTaskGroups(list, allItems, filtered, space.specs || [], open);
      } else {
        empty(list, allItems.length && filter !== "all" ? filter + " 작업 없음" : "작업 없음");
      }
    }
    if (tab === "concepts") {
      for (const folder of folders) {
        const nextDir = dir ? dir + "/" + folder.name : folder.name;
        list.append(row(folder.name, {
          iconName: "folder",
          trailing: "문서 " + folder.docs,
          onClick: () => go({view: "space", id: p.id, tab: "concepts", dir: nextDir, status: filter === cfg.default ? "" : filter})
        }));
      }
      for (const item of docs) {
        const isOKF = item.layer === "okf";
        list.append(row(item.title, {
          sub: item.description || (isOKF ? item.path.split("/").pop() : ""),
          marks: isOKF ? [] : trustMarks(item, {draftQuiet: true}),
          trailing: item.type || "",
          excerpt: item.tags?.length ? "#" + item.tags.join(" #") : "",
          onClick: () => open(item.path)
        }));
      }
      if (!folders.length && !docs.length) empty(list, filter !== "all" ? filter + " 지식 없음" : "지식 없음");
    }
  } catch (error) { if (current === epoch) $("space-error").textContent = error.message; }
  finally { if (current === epoch) $("space-list").setAttribute("aria-busy", "false"); }
}

function docHome(path) {
  const parts = path.split("/");
  let home = {};
  if (parts[0] === "specs") home = {view: "space", id: parts[1], tab: "specs"};
  else if (parts[0] === "tasks") home = {view: "space", id: parts[1], tab: "tasks"};
  else if (parts[0] === "knowledge" && parts[1] === "shared") {
    home = {view: "space", id: "shared", tab: "concepts"};
    const dir = parts.slice(2, -1).join("/");
    if (dir) home.dir = dir;
  } else if (parts[0] === "knowledge" && parts[1] === "workspaces") {
    home = {view: "space", id: parts[2], tab: "concepts"};
    const dir = parts.slice(3, -1).join("/");
    if (dir) home.dir = dir;
  }
  if (home.id && home.tab) {
    const saved = lastSpaceFilter[home.id + ":" + home.tab];
    if (saved) home.status = saved;
  }
  return home;
}
function showDocTab(source) {
  $("doc-tab-content").classList.toggle("selected", !source); $("doc-tab-content").setAttribute("aria-selected", String(!source));
  $("doc-tab-source").classList.toggle("selected", source); $("doc-tab-source").setAttribute("aria-selected", String(source));
  $("doc-content").hidden = source; $("doc-source").hidden = !source;
  const verifiable = !!doc && (doc.layer === "knowledge" || (doc.layer === "specs" && !!doc.spec));
  const completable = !!doc && (
    (doc.layer === "specs" && !!doc.spec && !isClosedStatus(docStatusOf(doc, "draft"))) ||
    (doc.layer === "tasks" && !!doc.task && !isClosedStatus(doc.task.status))
  );
  $("doc-verify").hidden = !verifiable;
  $("doc-done").hidden = !completable;
  $("doc-verify-actions").hidden = source || editing || (!verifiable && !completable);
  if (doc && verifiable) {
    $("doc-verify").textContent = isConfirmedDoc(doc) ? "확인 해제" : "확인 표시";
  }
}
function clearDocConflict() {
  const box = $("doc-conflict");
  box.hidden = true;
  box.replaceChildren();
}
function showDocConflict(msg, conflicts = []) {
  const box = $("doc-conflict");
  box.replaceChildren();
  box.append(el("p", "", msg || "다른 변경과 충돌했습니다."));
  if (conflicts.length) {
    box.append(el("p", "conflict-items", "충돌 항목: " + conflicts.join(", ")));
  }
  const actions = el("div", "conflict-actions");
  const reload = el("button", "secondary-button", "최신 내용 불러오기");
  reload.type = "button";
  reload.id = "doc-reload-latest";
  reload.addEventListener("click", () => {
    editing = false;
    editInitial = "";
    clearDocConflict();
    $("doc-error").textContent = "";
    render().catch(report);
  });
  actions.append(reload);
  box.append(actions);
  box.hidden = false;
  reload.focus();
}
function normalizeRelParts(parts) {
  const stack = [];
  for (const part of parts) {
    if (!part || part === ".") continue;
    if (part === "..") {
      if (!stack.length) return null;
      stack.pop();
      continue;
    }
    if (part.startsWith(".")) return null;
    stack.push(part);
  }
  return stack.length ? stack.join("/") : null;
}
function resolveDocHref(base, cleanHref) {
  let decoded;
  try { decoded = decodeURIComponent(cleanHref); } catch (_) { return null; }
  if (decoded.includes("\\")) return null;
  let target;
  if (decoded.startsWith("/")) {
    const joined = normalizeRelParts(decoded.slice(1).split("/"));
    if (!joined) return null;
    target = joined.startsWith("knowledge/") || joined.startsWith("specs/") ? joined : "knowledge/" + joined;
  } else {
    const baseParts = base ? base.split("/").slice(0, -1) : [];
    target = normalizeRelParts(baseParts.concat(decoded.split("/")));
  }
  if (!target || (!target.startsWith("knowledge/") && !target.startsWith("specs/"))) return null;
  return target;
}
function headingSlug(text) {
  return String(text || "").trim().toLowerCase().replace(/[^\p{L}\p{N}\s-]/gu, "").replace(/\s+/g, "-");
}
function scrollDocHash() {
  if (!location.hash || location.hash === "#") return;
  let id;
  try { id = decodeURIComponent(location.hash.slice(1)); } catch (_) { id = location.hash.slice(1); }
  if (!id) return;
  let target = document.getElementById(id);
  if (!target) {
    const want = headingSlug(id);
    for (const h of $("doc-content").querySelectorAll("h1, h2, h3, h4, h5, h6")) {
      if (h.id === id || headingSlug(h.textContent) === want) {
        target = h;
        break;
      }
    }
  }
  if (target) target.scrollIntoView();
}
function linkKnowledgeDocs(body, base) {
  for (const link of body.querySelectorAll("a[href]")) {
    const href = link.getAttribute("href");
    if (/^([a-z][a-z0-9+.-]*:|#)/i.test(href)) continue;
    const hashIdx = href.indexOf("#");
    const hash = hashIdx >= 0 ? href.slice(hashIdx) : "";
    const cleanHref = (hashIdx >= 0 ? href.slice(0, hashIdx) : href).split("?")[0];
    if (!cleanHref) continue;
    const target = resolveDocHref(base, cleanHref);
    if (!target) continue;
    const next = {view: "doc", path: target};
    link.href = "/?" + new URLSearchParams(next) + hash;
    link.addEventListener("click", event => { if (event.ctrlKey || event.metaKey || event.shiftKey) return; event.preventDefault(); go(next, false, hash).catch(report); });
  }
}
function renderDocStatusSelect(statusText, options, ariaLabel, onChange) {
  const wrap = el("span", "meta-select-wrap");
  const select = el("select", "meta-select");
  select.id = "doc-status-select";
  select.setAttribute("aria-label", ariaLabel);
  for (const optionValue of options) {
    const opt = el("option", "", optionValue);
    opt.value = optionValue;
    opt.selected = statusText === optionValue;
    select.append(opt);
  }
  if (statusText === "done") {
    const doneOpt = el("option", "", "done");
    doneOpt.value = "done";
    doneOpt.disabled = true;
    doneOpt.selected = true;
    select.append(doneOpt);
  }
  select.addEventListener("change", () => onChange(select).catch(report));
  wrap.append(select, icon("chevron-down", "meta-select-chevron"));
  return wrap;
}
function enhanceTaskChecklist(body, target) {
  const checks = target.task?.checks || [];
  if (!checks.length) return;
  const disabled = isClosedStatus(target.task.status) || !target.editable;
  const list = el("ul", "task-checklist");
  for (const item of checks) {
    const li = el("li", "task-check-item");
    const label = el("label", "task-check-label" + (item.checked ? " is-checked" : "") + (disabled ? " is-disabled" : ""));
    const input = el("input", "task-check-input");
    input.type = "checkbox";
    input.checked = !!item.checked;
    input.disabled = disabled;
    input.dataset.checkIndex = String(item.index);
    input.addEventListener("change", () => toggleTaskCheck(input, item).catch(report));
    const text = el("span", "task-check-text", item.text);
    label.append(input, text);
    li.append(label);
    list.append(li);
  }
  const heading = [...body.querySelectorAll("h2")].find(h => h.textContent.trim() === "완료 조건");
  if (heading) {
    let next = heading.nextElementSibling;
    if (next && next.tagName === "UL") {
      next.replaceWith(list);
      return;
    }
    heading.after(list);
    return;
  }
  body.append(list);
}
function renderDocView() {
  if (!doc) return;
  const isKnowledge = doc.layer === "knowledge", isSpec = doc.layer === "specs", isCanonicalSpec = isSpec && !!doc.spec, isTask = doc.layer === "tasks";
  const meta = el("dl", "meta");
  const addMeta = (label, value) => { if (value) meta.append(el("dt", "", label), el("dd", "", value)); };
  const addCopyMeta = (label, value) => {
    if (!value) return;
    meta.append(el("dt", "", label));
    const dd = el("dd");
    dd.append(copyChip(value, label));
    meta.append(dd);
  };
  if (isKnowledge || isCanonicalSpec) {
    if (isCanonicalSpec && doc.spec?.id) {
      addCopyMeta("ID", doc.spec.id);
    }
    addCopyMeta("경로", doc.path);
    addMeta("종류", doc.type);
    const latest = doc.verified?.length ? doc.verified[doc.verified.length - 1] : null;
    const trustParts = [trustStatusOf(doc)];
    if (doc.stale) trustParts.push("stale");
    if (!doc.demoted && latest) {
      const actor = latest.by && !["human", "agent", "process"].includes(latest.by.toLowerCase()) ? latest.by : "";
      const date = latest.at ? String(latest.at).slice(0, 10) : "";
      const detail = [actor, date].filter(Boolean).join(" · ");
      if (detail) trustParts.push(detail);
    }
    addMeta("확인", trustParts.join(" · "));
    addMeta("설명", doc.description);
    const statusText = docStatusOf(doc, isKnowledge ? "active" : "draft");
    if (statusText || doc.superseded_target) {
      meta.append(el("dt", "", "상태"));
      const dd = el("dd", "meta-inline");
      if (isKnowledge || isCanonicalSpec) {
        const options = ["draft", "active", "deprecated"];
        dd.append(renderDocStatusSelect(statusText, options, isCanonicalSpec ? "스펙 상태" : "지식 상태", isCanonicalSpec ? changeSpecStatus : changeKnowledgeStatus));
      } else if (statusText) {
        dd.append(el("span", "meta-status", statusText));
      }
      if (doc.superseded_target) {
        const link = el("button", "text-button meta-link", "대체 문서 보기"); link.type = "button";
        link.addEventListener("click", () => go({view: "doc", path: doc.superseded_target}).catch(report));
        dd.append(link);
      }
      meta.append(dd);
    }
    if (isCanonicalSpec && doc.spec?.tasks_total) addMeta("작업", doc.spec.tasks_done + "/" + doc.spec.tasks_total + " 완료");
    if (doc.tags?.length) addMeta("태그", doc.tags.join(", "));
    addMeta("리소스", doc.resource);
    addMeta("만료일", doc.stale_after);
    if (doc.generated) addMeta("작성", [doc.generated.by, doc.generated.at ? String(doc.generated.at).slice(0, 10) : ""].filter(Boolean).join(" · "));
    if (doc.sources?.length) addMeta("근거", doc.sources.map(s => s.resource || s.title || s.id).filter(Boolean).join("\n"));
  } else if (isSpec) {
    addCopyMeta("경로", doc.path);
    addMeta("종류", doc.type);
    addMeta("설명", doc.description);
    if (doc.generated) addMeta("작성", [doc.generated.by, doc.generated.at ? String(doc.generated.at).slice(0, 10) : ""].filter(Boolean).join(" · "));
    if (doc.sources?.length) addMeta("근거", doc.sources.map(s => s.resource || s.title || s.id).filter(Boolean).join("\n"));
  } else if (isTask) {
    const t = doc.task;
    if (t) {
      addCopyMeta("ID", t.id);
      addCopyMeta("경로", doc.path);
      meta.append(el("dt", "", "상태"));
      const statusDD = el("dd", "meta-inline");
      const storedStatus = t.status || "todo";
      statusDD.append(renderDocStatusSelect(storedStatus, ["todo", "doing", "waiting", "review", "deprecated"], "작업 상태", changeTaskStatus));
      if (t.blocked && !isClosedStatus(storedStatus)) {
        statusDD.append(statusPill("blocked"));
      }
      meta.append(statusDD);
      addMeta("우선순위", PRIORITIES[t.priority] || t.priority);
      addMeta("담당", t.owner);
      if (t.check_total) addMeta("완료 조건", t.check_done + "/" + t.check_total);
      if (t.spec) {
        meta.append(el("dt", "", "스펙"));
        const dd = el("dd");
        if (doc.spec_path) {
          const link = el("button", "text-button", t.spec); link.type = "button";
          link.addEventListener("click", () => go({view: "doc", path: doc.spec_path}).catch(report));
          dd.append(link);
        } else {
          dd.textContent = t.spec;
        }
        meta.append(dd);
      }
      if (t.covers?.length) addMeta("포함 항목", t.covers.join(", "));
      if (doc.dep_tasks?.length) {
        meta.append(el("dt", "", "선행 작업"));
        const dd = el("dd");
        doc.dep_tasks.forEach((dep, idx) => {
          if (idx) dd.append(", ");
          const label = dep.id + " (" + dep.status + ")";
          if (dep.path) {
            const link = el("button", "text-button", label); link.type = "button";
            link.addEventListener("click", () => go({view: "doc", path: dep.path}).catch(report));
            dd.append(link);
          } else {
            dd.append(label);
          }
        });
        meta.append(dd);
      }
      if (doc.generated) addMeta("작성", [doc.generated.by, doc.generated.at ? String(doc.generated.at).slice(0, 10) : ""].filter(Boolean).join(" · "));
    } else {
      addCopyMeta("경로", doc.path);
    }
  } else if (doc.path) {
    addCopyMeta("경로", doc.path);
  }
  const body = el("div", "markdown"); body.innerHTML = doc.html;
  if (isKnowledge || isSpec || doc.layer === "okf") linkKnowledgeDocs(body, doc.path);
  if (isTask && doc.task) enhanceTaskChecklist(body, doc);

  const nodes = [];
  if (meta.children.length) nodes.push(meta);
  nodes.push(body);
  if (isSpec && (doc.spec_tasks?.length || doc.spec?.uncovered?.length || doc.spec?.files?.length)) {
    const box = el("section", "graph-box");
    if (doc.spec?.uncovered?.length) {
      box.append(el("h2", "graph-heading", "미배정 요구사항"));
      box.append(el("p", "state-line", doc.spec.uncovered.join(", ")));
    }
    if (doc.spec_tasks?.length) {
      box.append(el("h2", "graph-heading", "연결된 작업"));
      const list = el("div", "entries"); list.setAttribute("role", "list");
      for (const t of doc.spec_tasks) {
        const sub = [taskStatusOf(t), t.check_total ? t.check_done + "/" + t.check_total : "", t.covers?.length ? t.covers.join(", ") : ""].filter(Boolean).join(" · ");
        list.append(row(t.title, {sub, trailing: t.id, onClick: () => go({view: "doc", path: t.path})}));
      }
      box.append(list);
    }
    if (doc.spec?.files?.length) {
      box.append(el("h2", "graph-heading", "보조 문서"));
      const list = el("div", "entries"); list.setAttribute("role", "list");
      for (const f of doc.spec.files) list.append(row(f.split("/").pop(), {sub: f, onClick: () => go({view: "doc", path: f})}));
      box.append(list);
    }
    nodes.push(box);
  }
  if (doc.outgoing?.length || doc.backlinks?.length) {
    const graph = el("section", "graph-box");
    if (doc.outgoing?.length) {
      graph.append(el("h2", "graph-heading", "연결된 지식"));
      const list = el("div", "entries"); list.setAttribute("role", "list");
      for (const n of doc.outgoing) list.append(row(n.title, {sub: n.description || n.path, trailing: n.type || "", onClick: () => go({view: "doc", path: n.path})}));
      graph.append(list);
    }
    if (doc.backlinks?.length) {
      graph.append(el("h2", "graph-heading", "역링크"));
      const list = el("div", "entries"); list.setAttribute("role", "list");
      for (const n of doc.backlinks) list.append(row(n.title, {sub: n.description || n.path, trailing: n.type || "", onClick: () => go({view: "doc", path: n.path})}));
      graph.append(list);
    }
    nodes.push(graph);
  }
  $("doc-content").replaceChildren(...nodes);
  renderMermaidBlocks($("doc-content"));
}
async function openDoc(p, current) {
  show("doc-view"); doc = null; editing = false; editSources = []; editInitial = "";
  $("doc-title").textContent = ""; $("doc-path").textContent = p.path || ""; $("doc-error").textContent = "";
  clearDocConflict();
  $("doc-content").replaceChildren(); $("doc-raw").textContent = "";
  $("doc-more-wrap").hidden = true;
  showDocTab(false);
  try {
    const loaded = await api("doc", {path: p.path});
    if (current !== epoch) return;
    doc = loaded;
    const isKnowledge = doc.layer === "knowledge", isSpec = doc.layer === "specs", isTask = doc.layer === "tasks", isOKF = doc.layer === "okf";
    $("doc-title").textContent = doc.title;
    $("doc-path").textContent = isKnowledge ? spaceLabel(doc.space) + " · " + (doc.type || "concept") : isSpec ? spaceLabel(doc.space) + " · 스펙" : isTask ? spaceLabel(doc.space) + " · 작업" : doc.path;
    $("doc-more-wrap").hidden = false;
    $("doc-edit").disabled = !doc.editable;
    const reason = !doc.editable && doc.edit_reason ? doc.edit_reason : "";
    $("doc-edit-reason").textContent = reason;
    $("doc-edit-reason").hidden = !reason;
    $("doc-menu-sep").hidden = isOKF;
    $("doc-delete").hidden = isOKF;
    renderDocView();
    $("doc-raw").textContent = doc.source;
    showDocTab(false);
    scrollDocHash();
  } catch (error) { if (current === epoch) $("doc-error").textContent = error.code === "not_found" ? "문서 없음" : error.message; }
}
function editField(id, labelText, control, wide = false) {
  const wrap = el("div", "edit-field" + (wide ? " edit-field-wide" : ""));
  const label = el("label", "", labelText);
  label.htmlFor = id;
  control.id = id;
  wrap.append(label, control);
  return wrap;
}
function textInput(value, {placeholder = "", list = ""} = {}) {
  const input = el("input");
  input.type = "text";
  input.value = value || "";
  input.autocomplete = "off";
  input.spellcheck = false;
  if (placeholder) input.placeholder = placeholder;
  if (list) input.setAttribute("list", list);
  return input;
}
function textareaInput(value, className = "edit-textarea") {
  const area = el("textarea", className);
  area.value = value || "";
  area.spellcheck = false;
  return area;
}
function sourceSummary(item) {
  const parts = [];
  if (item.title) parts.push(item.title);
  if (item.resource) parts.push(item.resource);
  if (item.author) parts.push(item.author);
  if (item.id) parts.push("#" + item.id);
  return parts.join(" · ") || "(빈 근거)";
}
function renderEditSources() {
  const list = $("edit-source-list");
  if (!list) return;
  list.replaceChildren();
  editSources.forEach((item, index) => {
    const rowNode = el("div", "source-row");
    rowNode.setAttribute("role", "listitem");
    rowNode.append(el("span", "source-label", sourceSummary(item)));
    const remove = el("button", "quiet-button source-remove", "삭제");
    remove.type = "button";
    remove.setAttribute("aria-label", "근거 삭제: " + sourceSummary(item));
    remove.addEventListener("click", () => {
      editSources.splice(index, 1);
      renderEditSources();
    });
    rowNode.append(remove);
    list.append(rowNode);
  });
}
function buildSourcesField() {
  const wrap = el("div", "edit-field edit-field-wide");
  const label = el("label", "", "근거");
  label.htmlFor = "edit-source-input";
  const list = el("div", "source-list");
  list.id = "edit-source-list";
  list.setAttribute("role", "list");
  const addRow = el("div", "source-add-row");
  const input = textInput("", {placeholder: "근거 경로 또는 출처"});
  input.id = "edit-source-input";
  const addBtn = el("button", "secondary-button", "추가");
  addBtn.type = "button";
  addBtn.id = "edit-source-add";
  const addSource = () => {
    const value = input.value.trim();
    if (!value) return;
    editSources.push({resource: value});
    input.value = "";
    renderEditSources();
    input.focus();
  };
  addBtn.addEventListener("click", addSource);
  input.addEventListener("keydown", event => {
    if (event.key === "Enter") {
      event.preventDefault();
      addSource();
    }
  });
  addRow.append(input, addBtn);
  wrap.append(label, list, addRow);
  return wrap;
}
function startEdit() {
  if (!doc || !doc.editable || editing) return;
  editing = true;
  $("doc-error").textContent = "";
  clearDocConflict();
  editSources = (doc.sources || []).map(s => ({...s}));
  const form = el("form", "edit-form");
  form.id = "doc-edit-form";
  form.noValidate = true;
  const grid = el("div", "edit-grid");
  const isKnowledge = doc.layer === "knowledge";
  const isSpec = doc.layer === "specs" && !!doc.spec;
  const isTask = doc.layer === "tasks" && !!doc.task;
  if (isKnowledge) {
    const typeList = el("datalist");
    typeList.id = "edit-type-list";
    for (const t of ["concept", "decision", "runbook", "policy", "design"]) {
      const opt = el("option"); opt.value = t; typeList.append(opt);
    }
    grid.append(
      editField("edit-title", "제목", textInput(doc.title), true),
      editField("edit-type", "종류", textInput(doc.type || "concept", {list: "edit-type-list"})),
      editField("edit-stale-after", "만료일", textInput(doc.stale_after || "", {placeholder: "YYYY-MM-DD"})),
      editField("edit-description", "설명", textInput(doc.description || ""), true),
      editField("edit-tags", "태그 (쉼표 구분)", textInput((doc.tags || []).join(", "))),
      editField("edit-resource", "리소스", textInput(doc.resource || "")),
      buildSourcesField(),
      editField("edit-body", "본문", textareaInput(doc.body || "", "edit-textarea edit-body"), true)
    );
    form.append(typeList, grid);
  } else if (isSpec) {
    grid.append(
      editField("edit-title", "제목", textInput(doc.title), true),
      editField("edit-description", "설명", textInput(doc.description || ""), true),
      buildSourcesField(),
      editField("edit-body", "본문", textareaInput(doc.body || "", "edit-textarea edit-body"), true)
    );
    form.append(grid);
  } else if (isTask) {
    const t = doc.task;
    const sections = doc.task_sections || {};
    const prioritySelect = el("select");
    for (const [val, label] of [["high", "high"], ["normal", "normal"], ["low", "low"]]) {
      const opt = el("option", "", label);
      opt.value = val;
      opt.selected = (t.priority || "normal") === val;
      prioritySelect.append(opt);
    }
    const doneWhenText = (t.checks || []).map(c => (c.checked ? "[x] " : "[ ] ") + c.text).join("\n");
    grid.append(
      editField("edit-title", "제목", textInput(doc.title), true),
      editField("edit-description", "설명", textInput(doc.description || ""), true),
      editField("edit-priority", "우선순위", prioritySelect),
      editField("edit-owner", "담당", textInput(t.owner || "")),
      editField("edit-spec", "스펙", textInput(t.spec || "")),
      editField("edit-covers", "포함 항목 (쉼표 구분)", textInput((t.covers || []).join(", "))),
      editField("edit-depends-on", "선행 작업 (쉼표 구분)", textInput((t.depends_on || []).join(", ")), true),
      editField("edit-goal", "목표", textareaInput(sections.goal || ""), true),
      editField("edit-done-when", "완료 조건 (줄바꿈 구분)", textareaInput(doneWhenText), true),
      editField("edit-current", "현재 상황", textareaInput(sections.current || ""), true),
      editField("edit-next", "다음 행동", textareaInput(sections.next || ""), true)
    );
    form.append(grid);
  }
  const footer = el("div", "edit-footer");
  if (isKnowledge || isSpec) {
    const checkLabel = el("label", "edit-verify-check");
    const checkbox = el("input");
    checkbox.type = "checkbox";
    checkbox.id = "edit-verify";
    checkbox.checked = doc.trust === "human-reviewed" && !doc.stale;
    checkLabel.append(checkbox, el("span", "", "확인 표시"));
    footer.append(checkLabel);
  }
  const buttons = el("div", "edit-buttons");
  const cancelBtn = el("button", "secondary-button", "취소");
  cancelBtn.type = "button";
  cancelBtn.id = "doc-cancel";
  cancelBtn.addEventListener("click", () => cancelEdit().catch(report));
  const saveBtn = el("button", "primary-button", "저장");
  saveBtn.type = "submit";
  saveBtn.id = "doc-save";
  buttons.append(cancelBtn, saveBtn);
  footer.append(buttons);
  form.append(footer);
  form.addEventListener("submit", event => {
    event.preventDefault();
    saveDoc().catch(report);
  });
  $("doc-content").replaceChildren(form);
  renderEditSources();
  editInitial = JSON.stringify(collectEditPayload());
  showDocTab(false);
  $("edit-title")?.focus();
}
function splitComma(value) {
  return value.split(",").map(s => s.trim()).filter(Boolean);
}
function splitLines(value) {
  return value.replace(/\r\n/g, "\n").split("\n").map(s => s.trim()).filter(Boolean);
}
function collectEditPayload() {
  if (!doc || !$("doc-edit-form")) return null;
  if (doc.layer === "knowledge") {
    return {
      path: doc.path,
      base: doc.base || "",
      title: $("edit-title").value.trim(),
      type: $("edit-type").value.trim(),
      description: $("edit-description").value.trim(),
      tags: splitComma($("edit-tags").value),
      resource: $("edit-resource").value.trim(),
      stale_after: $("edit-stale-after").value.trim(),
      sources: editSources.map(s => ({...s})),
      body: $("edit-body").value,
      verify: $("edit-verify").checked
    };
  }
  if (doc.layer === "specs" && doc.spec) {
    return {
      path: doc.path,
      base: doc.base || "",
      title: $("edit-title").value.trim(),
      description: $("edit-description").value.trim(),
      sources: editSources.map(s => ({...s})),
      body: $("edit-body").value,
      verify: $("edit-verify").checked
    };
  }
  if (doc.layer === "tasks" && doc.task) {
    return {
      path: doc.path,
      base: doc.base || "",
      title: $("edit-title").value.trim(),
      description: $("edit-description").value.trim(),
      priority: $("edit-priority").value,
      owner: $("edit-owner").value.trim(),
      spec: $("edit-spec").value.trim(),
      covers: splitComma($("edit-covers").value),
      depends_on: splitComma($("edit-depends-on").value),
      goal: $("edit-goal").value.trim(),
      done_when: splitLines($("edit-done-when").value),
      current: $("edit-current").value.trim(),
      next: $("edit-next").value.trim()
    };
  }
  return null;
}
function dirty() {
  if (!editing) return false;
  const payload = collectEditPayload();
  return payload !== null && JSON.stringify(payload) !== editInitial;
}
async function leaveEdit() {
  if (!dirty()) { editing = false; editInitial = ""; return true; }
  const leave = await confirmDialog({title: "편집을 버리고 나갈까요?", ok: "나가기", cancel: "계속 편집", danger: true});
  if (leave) { editing = false; editInitial = ""; }
  return leave;
}
async function cancelEdit() {
  if (!(await leaveEdit())) return;
  clearDocConflict();
  $("doc-error").textContent = "";
  renderDocView();
  showDocTab(false);
}
async function saveDoc() {
  if (!doc || !editing) return;
  const payload = collectEditPayload();
  if (!payload) return;
  const endpoint = doc.layer === "knowledge" ? "concept-update" : doc.layer === "specs" ? "spec-update" : "task-update";
  const saveBtn = $("doc-save"), cancelBtn = $("doc-cancel");
  if (saveBtn) busy(saveBtn, true);
  if (cancelBtn) cancelBtn.disabled = true;
  $("doc-error").textContent = "";
  clearDocConflict();
  try {
    await api(endpoint, {}, payload);
    editing = false;
    editInitial = "";
    await render();
    await refreshBadge();
  } catch (error) {
    if (error.code === "conflict") {
      showDocConflict(error.message, error.conflicts || []);
    } else {
      $("doc-error").textContent = error.message;
    }
  } finally {
    if (saveBtn?.isConnected) busy(saveBtn, false);
    if (cancelBtn?.isConnected) cancelBtn.disabled = false;
  }
}
async function verifyDoc() {
  if (!doc) return;
  const target = doc;
  if (isConfirmedDoc(target)) {
    const closed = isClosedStatus(target.status);
    const ok = await confirmDialog({
      title: "확인을 해제할까요?",
      target: target.title,
      description: closed ? "unverified 상태로 전환됨" : "unverified 상태로 전환되고 확인 목록에 표시됨",
      ok: "확인 해제",
      run: () => api("doc-unverify", {}, {path: target.path})
    });
    if (ok) {
      await render();
      $("doc-verify")?.focus();
      await refreshBadge();
    }
    return;
  }
  busy($("doc-verify"), true);
  try {
    $("doc-error").textContent = "";
    await api("doc-verify", {}, {path: target.path, by: "human"});
    await render();
    $("doc-verify")?.focus();
    await refreshBadge();
  } catch (error) { $("doc-error").textContent = error.message; }
  finally { busy($("doc-verify"), false); }
}
async function reloadDocInPlace() {
  if (!doc) return;
  const loaded = await api("doc", {path: doc.path});
  doc = loaded;
  $("doc-title").textContent = doc.title;
  $("doc-raw").textContent = doc.source;
  renderDocView();
  showDocTab(false);
}
async function changeSpecStatus(select) {
  if (!doc) return;
  const target = doc, nextStatus = select.value;
  if (nextStatus === docStatusOf(target, "draft")) return;
  busy(select, true);
  try {
    $("doc-error").textContent = "";
    await api("spec-status", {}, {path: target.path, status: nextStatus});
    await Promise.all([reloadDocInPlace(), refreshBadge()]);
    $("doc-status-select")?.focus();
  } catch (error) {
    select.value = docStatusOf(target, "draft");
    $("doc-error").textContent = error.message;
  } finally {
    if (select.isConnected) busy(select, false);
  }
}
async function changeKnowledgeStatus(select) {
  if (!doc) return;
  const target = doc, curStatus = docStatusOf(target, "active"), nextStatus = select.value;
  if (nextStatus === curStatus) return;
  if (nextStatus === "deprecated") {
    const ok = await fieldDialog({title: "이 문서를 deprecated로 전환할까요?", target: target.title, label: "대체 문서 경로 (선택)", ok: "deprecated로 전환",
      run: sup => api("doc-deprecate", {}, {path: target.path, superseded_by: sup})});
    if (!ok) {
      select.value = curStatus;
      return;
    }
    await Promise.all([reloadDocInPlace(), refreshBadge()]);
    $("doc-status-select")?.focus();
    return;
  }
  busy(select, true);
  try {
    $("doc-error").textContent = "";
    await api("concept-update", {}, {path: target.path, status: nextStatus});
    await Promise.all([reloadDocInPlace(), refreshBadge()]);
    $("doc-status-select")?.focus();
  } catch (error) {
    select.value = curStatus;
    $("doc-error").textContent = error.message;
  } finally {
    if (select.isConnected) busy(select, false);
  }
}
async function changeTaskStatus(select) {
  if (!doc?.task) return;
  const target = doc, curStatus = target.task.status || "todo", nextStatus = select.value;
  if (nextStatus === curStatus) return;
  busy(select, true);
  try {
    $("doc-error").textContent = "";
    await api("task-update", {}, {path: target.path, status: nextStatus});
    await Promise.all([reloadDocInPlace(), refreshBadge()]);
    $("doc-status-select")?.focus();
  } catch (error) {
    select.value = curStatus;
    $("doc-error").textContent = error.message;
  } finally {
    if (select.isConnected) busy(select, false);
  }
}
async function toggleTaskCheck(input, item) {
  if (!doc?.task) return;
  const target = doc, nextChecked = input.checked;
  busy(input, true);
  try {
    $("doc-error").textContent = "";
    clearDocConflict();
    await api("task-check", {}, {path: target.path, items: [{index: item.index, text: item.text}], checked: nextChecked});
    await reloadDocInPlace();
    const nextInput = document.querySelector('.task-check-input[data-check-index="' + item.index + '"]');
    nextInput?.focus();
  } catch (error) {
    input.checked = !nextChecked;
    if (error.code === "conflict") {
      showDocConflict(error.message, error.conflicts || []);
    } else {
      $("doc-error").textContent = error.message;
    }
    input.focus();
  } finally {
    if (input.isConnected) busy(input, false);
  }
}
async function completeDoc() {
  if (!doc) return;
  const target = doc;
  if (target.layer === "specs" && target.spec) {
    const ok = await confirmDialog({
      title: "이 스펙을 완료할까요?",
      target: target.title,
      description: "done 상태로 전환됨",
      ok: "완료",
      run: () => api("spec-done", {}, {path: target.path})
    });
    if (ok) {
      await reloadDocInPlace();
      await refreshBadge();
    }
    return;
  }
  if (target.layer === "tasks" && target.task) {
    const ok = await fieldDialog({
      title: "이 작업을 완료할까요?",
      target: target.title,
      label: "완료 요약 (선택)",
      ok: "완료",
      run: summary => api("task-done", {}, {path: target.path, summary})
    });
    if (ok) {
      await reloadDocInPlace();
      await refreshBadge();
    }
  }
}
async function deleteDoc() {
  closeMenu();
  if (!doc) return;
  const target = doc;
  const ok = await confirmDialog({title: "이 문서를 삭제할까요?", target: target.title, description: "삭제 전 내용은 이력에 남음", ok: "삭제하기", danger: true,
    run: () => api("doc-delete", {}, {path: target.path})});
  if (ok) {
    editing = false;
    editInitial = "";
    await go(docHome(target.path), true);
  }
}

async function openAttention(_, current) {
  show("attention-view"); $("attention-error").textContent = ""; $("attention-list").replaceChildren();
  $("validation-section").hidden = true; $("validation-list").replaceChildren();
  $("history-section").hidden = true; $("history-list").replaceChildren();
  $("attention-count").textContent = "";
  try {
    const data = await api("attention");
    if (current !== epoch) return;
    const total = data.items.length + data.skills.length;
    $("attention-count").textContent = total ? total + "건" : "";
    for (const item of data.items) {
      $("attention-list").append(row(item.title, {
        sub: [spaceLabel(item.space), item.type, item.description].filter(Boolean).join(" · "),
        marks: trustMarks(item),
        onClick: () => go({view: "doc", path: item.path})
      }));
    }
    for (const update of data.skills) {
      $("attention-list").append(row(update.source, {iconName: "layers", sub: update.kind === "modified" ? "직접 수정됨" : "새 버전 · 변경 " + update.behind + "개",
        excerpt: update.kind === "modified" ? "" : update.log.split("\n")[0], onClick: () => go({view: "change", skill: update.source})}));
    }
    if (!total) empty($("attention-list"), "확인할 항목 없음");
    for (const issue of data.issues || []) {
      $("validation-list").append(row(issue.path, {
        sub: issue.message,
        marks: [{label: issue.severity === "error" ? "오류" : "경고", warn: true}],
        onClick: () => go({view: "doc", path: issue.path})
      }));
    }
    $("validation-section").hidden = !$("validation-list").children.length;
    for (const entry of data.history || []) {
      $("history-list").append(row(entry.subject, {
        iconName: "check",
        sub: moment(entry.at) + " · " + entry.id.slice(0, 8),
        excerpt: entry.body || "",
        onClick: () => go({view: "change", commit: entry.id})
      }));
    }
    $("history-section").hidden = !$("history-list").children.length;
  } catch (error) { if (current === epoch) $("attention-error").textContent = error.message; }
}
function renderDiff(target, diff, everyFile = false) {
  target.replaceChildren();
  if (!diff.trim()) { target.textContent = "변경 없음"; return; }
  for (const line of diff.split("\n")) {
    if (/^(diff --git |index |--- |\+\+\+ |new file mode |deleted file mode |old mode |new mode |similarity index |rename )/.test(line)) {
      if (line.startsWith("diff --git ") && (everyFile || target.children.length)) target.append(el("span", "diff-line diff-header", line.replace(/^diff --git a\/(.*) b\/.*$/, "$1")));
      continue;
    }
    const span = el("span", "diff-line " + (line.startsWith("@@") ? "diff-header" : line.startsWith("+") ? "diff-added" : line.startsWith("-") ? "diff-removed" : ""));
    span.textContent = line; target.append(span);
  }
}
async function openChange(p, current) {
  show("change-view"); change = null;
  $("change-error").textContent = ""; $("change-diff").replaceChildren(); $("change-detail").textContent = "";
  $("change-title").textContent = ""; $("change-sub").textContent = "";
  $("change-approve").hidden = true; $("change-reject").hidden = true;
  try {
    if (p.commit) {
      const result = await api("history-diff", {id: p.commit});
      if (current !== epoch) return;
      const entry = result.entry;
      change = {commit: entry.id, title: entry.subject};
      $("change-title").textContent = entry.subject;
      $("change-sub").textContent = moment(entry.at) + " · " + entry.id.slice(0, 10);
      $("change-detail").textContent = entry.body || "";
      $("change-reject").textContent = "이 변경 되돌리기"; $("change-reject").hidden = false;
      renderDiff($("change-diff"), result.diff, (entry.paths?.length || 0) > 1);
      $("change-title").focus();
      return;
    }
    if (p.skill) {
      const [data, detail] = await Promise.all([api("attention"), api("history-diff", {skill: p.skill})]);
      if (current !== epoch) return;
      const update = data.skills.find(item => item.source === p.skill);
      if (!update) throw Object.assign(new Error(), {code: "not_found"});
      change = {skill: p.skill, kind: update.kind};
      $("change-title").textContent = p.skill;
      $("change-sub").textContent = update.kind === "modified" ? "직접 수정됨" : "받아 온 스킬의 새 버전 · 변경 " + update.behind + "개";
      $("change-approve").textContent = "새 버전 반영"; $("change-approve").hidden = update.kind === "modified";
      $("change-reject").textContent = update.kind === "modified" ? "수정 되돌리기" : "이번 버전 건너뛰기";
      $("change-reject").hidden = false;
      renderDiff($("change-diff"), detail.diff);
      $("change-title").focus();
      return;
    }
    throw Object.assign(new Error(), {code: "not_found"});
  } catch (error) {
    if (current === epoch) $("change-error").textContent = error.code !== "not_found" ? error.message : "대상 없음";
  }
}
async function decide(approve) {
  if (!change) return;
  const target = change;
  if (target.commit) {
    if (!(await confirmDialog({title: "이 변경을 되돌릴까요?", target: target.title, ok: "되돌리기", danger: true,
      run: () => api("history-revert", {}, {id: target.commit})}))) return;
    await go({view: "attention"}, true);
    return;
  }
  if (target.skill) {
    const action = approve ? "apply" : target.kind === "modified" ? "restore" : "dismiss";
    if (action === "restore" && !(await confirmDialog({title: "수정한 내용을 되돌릴까요?", target: target.skill, ok: "되돌리기", danger: true,
      run: () => api("skill-resolve", {}, {source: target.skill, action})}))) return;
    if (action !== "restore") {
      busy($("change-approve"), true); busy($("change-reject"), true);
      try { await api("skill-resolve", {}, {source: target.skill, action}); }
      finally { busy($("change-approve"), false); busy($("change-reject"), false); }
    }
    await go({view: "attention"}, true);
  }
}

const LIBRARY = "skills", OWN = "skills/own";
function sourceRootOf(path) { const parts = path.split("/"); return parts[1] === "own" ? OWN : parts.slice(0, 3).join("/"); }
function sourceLabel(name) { return name === "own" ? "내 스킬" : name; }
function skillCrumbs(path) {
  const root = sourceRootOf(path), parts = path.slice(root.length).split("/").filter(Boolean);
  return [sourceLabel(root === OWN ? "own" : root.split("/")[2]), ...parts];
}
function skillParent(path) { return !path || path === LIBRARY || path === sourceRootOf(path) ? "" : path.slice(0, path.lastIndexOf("/")); }
function goSkills(path, replace = false) { return go(path && path !== LIBRARY ? {view: "skills", path} : {view: "skills"}, replace); }
function size(bytes) { return bytes < 1024 ? bytes + "B" : bytes < 1048576 ? (bytes / 1024).toFixed(1) + "KB" : (bytes / 1048576).toFixed(1) + "MB"; }
function skillCount(total, enabled) { return total ? "스킬 " + total + "개 · 켜짐 " + enabled + "개" : ""; }
function menuItem(label, action, {danger = false, disabled = false} = {}) {
  const node = el("button", danger ? "danger-text" : "", label); node.type = "button";
  node.setAttribute("role", "menuitem"); node.disabled = disabled;
  node.addEventListener("click", () => { closeMenu(true); Promise.resolve().then(action).catch(report); });
  return node;
}

let library = null;
async function openSkills(p, current) {
  const fresh = show("skills-view");
  const path = p.path || LIBRARY, root = path === LIBRARY;
  if (fresh) {
    library = null;
    $("skills-list").replaceChildren(); $("skills-update-open").hidden = true; $("skill-use").hidden = true; $("skills-actions").hidden = true;
    $("skills-path").textContent = "";
  }
  $("skills-error").textContent = "";
  $("skills-location").hidden = root; $("skill-add").hidden = !root;
  $("skills-title").textContent = root ? "스킬" : skillCrumbs(path).pop();
  $("skills-list").setAttribute("aria-busy", "true");
  try {
    const folder = await api("skill-browse", {path});
    if (current !== epoch) return;
    library = folder;
    $("skills-update-open").hidden = true; $("skill-use").hidden = true;
    const sourceRoot = !root && path === sourceRootOf(path);
    $("skills-path").textContent = root ? "" : sourceRoot ? folder.url || "" : skillCrumbs(path).slice(0, -1).join(" / ");
    if (sourceRoot && folder.update) {
      const btn = $("skills-update-open");
      btn.textContent = folder.update.kind === "modified" ? "수정 보기" : "새 버전 보기";
      btn.hidden = false;
    }
    if (folder.skill) {
      const skill = folder.skill, toggle = $("skill-switch");
      $("skill-use").hidden = false;
      $("skill-use-sub").textContent = skill.problem ? "켤 수 없음: " + skill.problem : skill.description;
      toggle.setAttribute("aria-checked", String(skill.enabled)); toggle.setAttribute("aria-label", skill.name + " 사용");
      toggle.disabled = !!skill.problem && !skill.enabled;
      toggle.querySelector(".switch-state").textContent = skill.enabled ? "켜짐" : "꺼짐";
    }
    renderSkillMenu(folder, root, sourceRoot);
    const list = $("skills-list"), entries = folder.skill ? [...folder.entries].sort((a, b) => (b.name === "SKILL.md") - (a.name === "SKILL.md")) : folder.entries;
    list.replaceChildren(...entries.map(skillEntryRow));
    if (!list.children.length) empty(list, folder.missing ? "받지 않음" : path === OWN ? "스킬 없음" : "빈 폴더");
  } catch (error) {
    if (current !== epoch) return;
    $("skills-list").replaceChildren(); $("skills-actions").hidden = true; $("skill-use").hidden = true;
    $("skills-error").textContent = error.code === "not_found" ? "폴더 없음 · 옮겨졌거나 지워짐" : error.message;
  } finally { if (current === epoch) $("skills-list").setAttribute("aria-busy", "false"); }
}
function skillEntryRow(entry) {
  const open = () => entry.kind === "file" ? go({view: "skill-file", path: entry.path}) : goSkills(entry.path);
  if (entry.kind === "source") {
    const marks = entry.update === "modified" ? ["직접 수정됨"] : entry.update ? ["새 버전"] : [];
    return row(sourceLabel(entry.name), {iconName: "layers", marks, onClick: open,
      sub: entry.missing ? "받지 않음" : skillCount(entry.skills, entry.enabled) || "스킬 없음"});
  }
  if (entry.kind === "skill") {
    const skill = entry.skill;
    return row(entry.name, {iconName: "package", marks: skill.enabled ? ["켜짐"] : [], onClick: open,
      excerpt: skill.problem ? "켤 수 없음: " + skill.problem : skill.description});
  }
  if (entry.kind === "folder") return row(entry.name, {iconName: "folder", sub: skillCount(entry.skills, entry.enabled), onClick: open});
  return row(entry.name, {trailing: size(entry.size), onClick: open});
}
function renderSkillMenu(folder, root, sourceRoot) {
  const groups = [], path = folder.path, skill = folder.skill;
  if (root) return;
  if (folder.own && !skill) groups.push([menuItem("새 폴더", () => newSkillFolder(path))]);
  if (folder.own && path !== OWN) groups.push([menuItem(skill ? "옮기기" : "이 폴더 옮기기", () => moveSkillItem(path, skill ? skill.name : skillCrumbs(path).pop()))]);
  if (!folder.own && skill) groups.push([menuItem("내 스킬로 복사", () => forkSkill(skill))]);
  if (sourceRoot && !folder.own) groups.push([menuItem(folder.missing ? "받기" : "새 버전 확인", () => checkSource(folder.source))]);
  if (!skill && folder.skills.length) {
    const ready = folder.skills.filter(item => !item.problem && !item.enabled), on = folder.skills.filter(item => item.enabled);
    groups.push([menuItem("스킬 모두 켜기", () => setSkills(ready.map(item => item.id), true), {disabled: !ready.length}),
      menuItem("스킬 모두 끄기", () => setSkills(on.map(item => item.id), false), {disabled: !on.length})]);
  }
  if (folder.own && !skill && path !== OWN) groups.push([menuItem("폴더 삭제", () => removeSkillFolder(path), {danger: true, disabled: folder.entries.length > 0})]);
  if (sourceRoot && !folder.own) groups.push([menuItem("묶음 지우기", () => removeSource(folder.source), {danger: true})]);
  const menu = $("skills-menu"); menu.replaceChildren();
  groups.forEach((items, index) => { if (index) menu.append(el("hr")); menu.append(...items); });
  $("skills-actions").hidden = !groups.length;
}
async function setSkills(ids, on, replace = false) {
  if (!ids.length) return;
  try {
    await api("skill-set", {}, {ids, on, replace});
  } catch (error) {
    if (error.code !== "skill_conflict" || replace) throw error;
    if (!(await confirmDialog({title: "같은 이름의 폴더를 옮기고 켤까요?", target: [...new Set(error.message.split("\n").slice(1).map(line => line.trim().split(/[\\/]/).pop()).filter(Boolean))].join(", "), description: "기존 폴더는 지우지 않고 보관", ok: "옮기고 켜기",
      run: () => api("skill-set", {}, {ids, on, replace: true})}))) return;
  }
  await render();
}
async function toggleSkill() {
  const skill = library?.skill;
  if (!skill) return;
  busy($("skill-switch"), true);
  try { await setSkills([skill.id], !skill.enabled); } finally { busy($("skill-switch"), false); }
}
async function newSkillFolder(parent) {
  const created = await fieldDialog({title: "새 폴더", label: "폴더 이름", ok: "만들기",
    run: name => { if (!name) throw new Error("폴더 이름을 입력해 주세요."); return api("skill-mkdir", {}, {path: parent + "/" + name}); }});
  if (!created) return;
  await render();
}
async function moveSkillItem(path, name) {
  const {folders} = await api("skill-folders");
  const parent = path.slice(0, path.lastIndexOf("/"));
  const options = folders.filter(folder => folder !== parent && folder !== path && !folder.startsWith(path + "/"))
    .map(folder => ({value: folder, label: skillCrumbs(folder).join(" / ")}));
  if (!options.length) { message("옮길 폴더 없음"); return; }
  let moved = "";
  const ok = await fieldDialog({title: "어디로 옮길까요?", target: name, label: "옮길 폴더", options, ok: "옮기기",
    run: async to => { moved = (await api("skill-move", {}, {from: path, to})).path; }});
  if (!ok) return;
  await goSkills(moved, true);
}
async function removeSkillFolder(path) {
  if (!(await confirmDialog({title: "이 폴더를 지울까요?", target: skillCrumbs(path).pop(), ok: "지우기", danger: true,
    run: () => api("skill-rmdir", {}, {path})}))) return;
  await goSkills(skillParent(path), true);
}
async function forkSkill(skill) {
  let copied = "";
  if (!(await confirmDialog({title: "내 스킬로 복사할까요?", target: skill.name,
    description: skill.enabled ? "켜짐 상태는 복사본으로 이동" : "", ok: "복사하기",
    run: async () => { copied = (await api("skill-fork", {}, {id: skill.id})).path; }}))) return;
  await goSkills(copied);
}
async function checkSource(source) {
  message("새 버전 확인 중");
  const result = await api("skill-fetch", {}, {source});
  message(result.updates.some(item => item.source === source) ? "" : "새 버전 없음");
  await render();
}
async function removeSource(source) {
  if (!(await confirmDialog({title: "이 묶음을 지울까요?", target: source, description: "켜 둔 스킬도 꺼짐", ok: "지우기", danger: true,
    run: () => api("skill-remove", {}, {source})}))) return;
  await goSkills("", true);
}

function linkSkillFiles(body, base) {
  for (const link of body.querySelectorAll("a[href]")) {
    const href = link.getAttribute("href");
    if (/^([a-z][a-z0-9+.-]*:|#|\/)/i.test(href)) continue;
    let target;
    try { target = decodeURIComponent(new URL(href, "http://library/" + base).pathname.slice(1)); } catch (_) { continue; }
    if (!target.startsWith(sourceRootOf(base) + "/")) continue;
    const next = target.endsWith("/") ? {view: "skills", path: target.slice(0, -1)} : {view: "skill-file", path: target};
    link.href = "/?" + new URLSearchParams(next);
    link.addEventListener("click", event => { if (event.ctrlKey || event.metaKey || event.shiftKey) return; event.preventDefault(); go(next).catch(report); });
  }
}
function showSkillFileTab(source) {
  $("skill-file-tab-content").classList.toggle("selected", !source); $("skill-file-tab-content").setAttribute("aria-selected", String(!source));
  $("skill-file-tab-source").classList.toggle("selected", source); $("skill-file-tab-source").setAttribute("aria-selected", String(source));
  $("skill-file-content").hidden = source; $("skill-file-source").hidden = !source;
}
async function openSkillFile(p, current) {
  show("skill-file-view");
  const crumbs = skillCrumbs(p.path || OWN);
  $("skill-file-title").textContent = crumbs.at(-1); $("skill-file-path").textContent = crumbs.slice(0, -1).join(" / ");
  $("skill-file-error").textContent = ""; $("skill-file-content").replaceChildren(); $("skill-file-raw").textContent = "";
  $("skill-file-tabs").hidden = true; showSkillFileTab(false);
  try {
    const file = await api("skill-file", {path: p.path});
    if (current !== epoch) return;
    if (file.binary) { empty($("skill-file-content"), "미리 보기 없음"); return; }
    $("skill-file-raw").textContent = file.content;
    if (file.html === undefined) { showSkillFileTab(true); return; }
    const meta = el("dl", "meta");
    for (const field of file.meta) meta.append(el("dt", "", field.key), el("dd", "", field.value));
    const body = el("div", "markdown"); body.innerHTML = file.html;
    linkSkillFiles(body, file.path);
    $("skill-file-content").replaceChildren(...(meta.children.length ? [meta] : []), body);
    $("skill-file-tabs").hidden = false;
    renderMermaidBlocks($("skill-file-content"));
  } catch (error) { if (current === epoch) $("skill-file-error").textContent = error.code === "not_found" ? "파일 없음 · 옮겨졌거나 지워짐" : error.message; }
}

let helpParent = "";
const HELP_GROUPS = ["지식", "작업", "스킬", "점검 · 이력", "실행 · 설정"];
async function openHelp(p, current) {
  show("help-view");
  helpParent = "";
  $("help-error").textContent = "";
  $("help-command").textContent = "";
  $("help-subcommands").hidden = true;
  $("help-subcommands").replaceChildren();
  try {
    if (p.command === "start-preview") {
      $("help-list").hidden = true;
      $("help-content").hidden = false;
      $("help-title").textContent = "ctm start";
      const preview = await api("start-preview", p.scope ? {scope: p.scope} : {});
      if (current !== epoch) return;
      $("help-command").textContent = preview.command || "";
      $("help-text").textContent = preview.content || "";
      return;
    }
    const result = await api("help");
    if (current !== epoch) return;
    const pages = result.pages || [];
    if (p.command === "setup" || p.command === "start-guide" || p.command === "spec-guide" || p.command === "task-guide") {
      const guides = {
        setup: {title: "진입 방법", command: "ctm setup", text: result.setup},
        "start-guide": {title: "시작 사용법", command: "ctm start", text: result.start_guide},
        "spec-guide": {title: "스펙 작성 기준", command: "ctm spec guide", text: result.spec_guide},
        "task-guide": {title: "작업 작성 기준", command: "ctm task guide", text: result.task_guide}
      };
      const item = guides[p.command];
      $("help-list").hidden = true;
      $("help-content").hidden = false;
      $("help-title").textContent = item.title;
      $("help-command").textContent = item.command;
      $("help-text").textContent = item.text || "";
      return;
    }
    const page = pages.find(item => item.command === p.command);
    if (page) {
      helpParent = page.parent || "";
      $("help-list").hidden = true;
      $("help-content").hidden = false;
      $("help-title").textContent = page.command;
      $("help-text").textContent = page.content;
      const children = pages.filter(item => item.parent === page.command);
      if (children.length) {
        const sub = $("help-subcommands");
        sub.append(el("h2", "graph-heading", "하위 명령"));
        const list = el("div", "entries"); list.setAttribute("role", "list");
        for (const child of children) {
          list.append(row(child.command, {sub: child.title, iconName: "book", onClick: () => go({view: "help", command: child.command})}));
        }
        sub.append(list);
        sub.hidden = false;
      }
      return;
    }
    $("help-list").hidden = false;
    $("help-content").hidden = true;
    $("help-title").textContent = "도움말";
    const sections = [];
    const addSection = (heading, rows) => {
      if (!rows.length) return;
      const sec = el("section", "history-group");
      const head = el("div", "group-head");
      head.append(el("div", "group-title", "").appendChild(el("h2", "", heading)).parentElement);
      const list = el("div", "entries"); list.setAttribute("role", "list");
      list.append(...rows);
      sec.append(head, list);
      sections.push(sec);
    };
    addSection("진입", [
      row("진입 방법", {sub: "AGENTS.md · CLAUDE.md에 CTM 연결", iconName: "book", onClick: () => go({view: "help", command: "setup"})}),
      row("시작 사용법", {sub: "ctm start 출력에 포함되는 에이전트 안내", iconName: "book", onClick: () => go({view: "help", command: "start-guide"})})
    ]);
    addSection("작성 기준", [
      row("스펙 작성 기준", {sub: "요구사항·설계 결정·검증 기준 작성 밀도와 예시", iconName: "book", onClick: () => go({view: "help", command: "spec-guide"})}),
      row("작업 작성 기준", {sub: "수직 슬라이스 분할 점검, 목표·완료 조건·다음 행동 기준", iconName: "book", onClick: () => go({view: "help", command: "task-guide"})})
    ]);
    const topPages = pages.filter(item => !item.parent);
    const childCount = cmd => pages.filter(item => item.parent === cmd).length;
    for (const group of HELP_GROUPS) {
      const items = topPages.filter(item => item.group === group);
      addSection(group, items.map(item => {
        const n = childCount(item.command);
        return row(item.command, {sub: item.title, trailing: n ? "하위 " + n : "", iconName: "book", onClick: () => go({view: "help", command: item.command})});
      }));
    }
    $("help-list").replaceChildren(...sections);
  } catch (error) {
    if (current === epoch) $("help-error").textContent = error.message;
  }
}

function formatBlockingItem(item) {
  if (item.kind === "open_question") return [item.id, item.text].filter(Boolean).join(": ");
  if (item.kind === "open_task") return [item.id, item.status ? "[" + item.status + "]" : "", item.text].filter(Boolean).join(" ");
  return item.text || item.id || "";
}
function renderDialogItems(node, items) {
  node.replaceChildren();
  if (!items || !items.length) {
    node.hidden = true;
    return;
  }
  for (const item of items) {
    node.append(el("li", "", formatBlockingItem(item)));
  }
  node.hidden = false;
}
function confirmDialog({title, target = "", description = "", ok, cancel = "취소", danger = false, run = null}) {
  const dialog = $("confirm-dialog"), focus = document.activeElement;
  $("confirm-title").textContent = title; $("confirm-target").textContent = target; $("confirm-target").hidden = !target;
  $("confirm-description").textContent = description; $("confirm-error").textContent = "";
  renderDialogItems($("confirm-items"), []);
  $("confirm-ok").textContent = ok; $("confirm-cancel").textContent = cancel;
  $("confirm-ok").classList.toggle("danger-button", danger);
  return new Promise(resolve => {
    let working = false;
    const done = value => { cleanup(); dialog.close(); if (focus?.isConnected) focus.focus(); resolve(value); };
    const submit = async event => {
      event.preventDefault();
      if (working) return;
      if (!run) return done(true);
      working = true; busy($("confirm-ok"), true); $("confirm-cancel").disabled = true;
      $("confirm-error").textContent = ""; renderDialogItems($("confirm-items"), []);
      try { await run(); working = false; release(); done(true); }
      catch (error) {
        working = false; release();
        if (error.code === "done_blocked" && error.items?.length) {
          $("confirm-error").textContent = error.doneMessage || "완료할 수 없음";
          renderDialogItems($("confirm-items"), error.items);
        } else {
          $("confirm-error").textContent = error.message;
        }
      }
    };
    const release = () => { busy($("confirm-ok"), false); $("confirm-cancel").disabled = false; };
    const close = () => { if (!working) done(false); };
    const escape = event => { event.preventDefault(); close(); };
    const cleanup = () => {
      $("confirm-form").removeEventListener("submit", submit); $("confirm-cancel").removeEventListener("click", close); dialog.removeEventListener("cancel", escape);
    };
    $("confirm-form").addEventListener("submit", submit); $("confirm-cancel").addEventListener("click", close); dialog.addEventListener("cancel", escape);
    dialog.showModal(); $("confirm-cancel").focus();
  });
}

function fieldDialog({title, target = "", label, value = "", options = null, ok, run}) {
  const dialog = $("field-dialog"), focus = document.activeElement, input = options ? $("field-select") : $("field-input");
  $("field-title").textContent = title; $("field-target").textContent = target; $("field-target").hidden = !target;
  $("field-label").textContent = label; $("field-label").htmlFor = input.id; $("field-error").textContent = "";
  renderDialogItems($("field-items"), []);
  $("field-input").hidden = !!options; $("field-select").hidden = !options; $("field-ok").textContent = ok;
  if (options) $("field-select").replaceChildren(...options.map(option => { const node = el("option", "", option.label); node.value = option.value; return node; }));
  else $("field-input").value = value;
  return new Promise(resolve => {
    let working = false;
    const done = result => { cleanup(); dialog.close(); if (focus?.isConnected) focus.focus(); resolve(result); };
    const submit = async event => {
      event.preventDefault();
      if (working) return;
      working = true; busy($("field-ok"), true); $("field-cancel").disabled = true; $("field-error").textContent = "";
      renderDialogItems($("field-items"), []);
      try { await run(input.value.trim()); working = false; release(); done(true); }
      catch (error) {
        working = false; release();
        if (error.code === "done_blocked" && error.items?.length) {
          $("field-error").textContent = error.doneMessage || "완료할 수 없음";
          renderDialogItems($("field-items"), error.items);
        } else {
          $("field-error").textContent = error.message;
        }
        input.focus();
      }
    };
    const release = () => { busy($("field-ok"), false); $("field-cancel").disabled = false; };
    const close = () => { if (!working) done(false); };
    const escape = event => { event.preventDefault(); close(); };
    const cleanup = () => { $("field-form").removeEventListener("submit", submit); $("field-cancel").removeEventListener("click", close); dialog.removeEventListener("cancel", escape); };
    $("field-form").addEventListener("submit", submit); $("field-cancel").addEventListener("click", close); dialog.addEventListener("cancel", escape);
    dialog.showModal(); input.focus();
  });
}

let openMenu = null;
function closeMenu(focus = false) {
  if (!openMenu) return;
  const {menu, trigger} = openMenu;
  openMenu = null; menu.hidden = true; trigger.setAttribute("aria-expanded", "false");
  if (focus && trigger.isConnected && !trigger.closest("[hidden]")) trigger.focus();
}
function toggleMenu(trigger, menu) {
  const open = menu.hidden;
  closeMenu(); closeThemeMenu();
  if (!open) return;
  menu.hidden = false; trigger.setAttribute("aria-expanded", "true"); openMenu = {menu, trigger};
  menu.querySelector("button:not(:disabled):not([hidden])")?.focus();
}
function closeThemeMenu() { $("theme-menu").hidden = true; $("theme-toggle").setAttribute("aria-expanded", "false"); }
function setTheme(value) {
  const mode = ["system", "light", "dark"].includes(value) ? value : "system";
  document.documentElement.dataset.theme = mode;
  try { localStorage.setItem("ctm-theme", mode); } catch (_) {}
  $("theme-toggle").replaceChildren(icon(mode === "system" ? "monitor" : mode === "light" ? "sun" : "moon"));
  for (const node of document.querySelectorAll("[data-theme-choice]")) { const active = node.dataset.themeChoice === mode; node.classList.toggle("active", active); node.setAttribute("aria-pressed", String(active)); }
  closeThemeMenu();
  rerenderMermaid();
}
let searchState = null, searchReqSeq = 0;
function defaultSearchState(baseScope = "") {
  return {
    baseScope,
    text: "",
    scope: baseScope,
    types: [],
    trust: "",
    tags: [],
    status: "",
    include_deprecated: false,
    include_specs: false,
    include_tasks: false,
    all_terms: false,
    lastQuery: ""
  };
}
function activeFilterCount(st) {
  if (!st) return 0;
  let n = 0;
  if (st.scope) n++;
  if (st.types.length) n++;
  if (st.trust) n++;
  if (st.status) n++;
  if (st.tags.length) n++;
  if (st.include_specs) n++;
  if (st.include_tasks) n++;
  if (st.include_deprecated) n++;
  if (st.all_terms) n++;
  return n;
}
function buildSearchQuery(st) {
  const parts = [];
  if (st.scope) parts.push("scope:" + st.scope);
  for (const t of st.types) parts.push("type:" + t);
  if (st.trust) parts.push("trust:" + st.trust);
  if (st.status) parts.push("status:" + st.status);
  for (const tag of st.tags) parts.push("#" + tag);
  const inc = [];
  if (st.include_specs) inc.push("specs");
  if (st.include_tasks) inc.push("tasks");
  if (st.include_deprecated) inc.push("deprecated");
  if (inc.length) parts.push("include:" + inc.join(","));
  if (st.all_terms) parts.push("match:all");
  if (st.text) parts.push(st.text);
  return parts.join(" ");
}
function clearDynamicOptions(select) {
  for (const opt of [...select.querySelectorAll('option[data-dynamic="1"]')]) opt.remove();
}
function ensureSelectOption(select, value, label = value) {
  if (!value) return;
  for (const opt of select.options) if (opt.value === value) return;
  const opt = el("option", "", label);
  opt.value = value;
  opt.dataset.dynamic = "1";
  select.append(opt);
}
async function ensureSpaces() {
  if (cachedSpaces) return cachedSpaces;
  try {
    const overview = await api("overview");
    cachedSpaces = overview.spaces.map(s => s.id);
  } catch (_) {
    cachedSpaces = [];
  }
  return cachedSpaces;
}
function populateScopeOptions(spaces = cachedSpaces || []) {
  const list = $("sf-scope-list");
  list.replaceChildren();
  const add = value => { const opt = el("option"); opt.value = value; list.append(opt); };
  add("shared");
  for (const id of spaces) {
    if (id && id !== "shared") add(id);
  }
}
function renderSearchSummary() {
  const st = searchState || defaultSearchState();
  const scopeText = st.scope || "전체";
  const layers = ["지식"];
  if (st.include_specs) layers.push("스펙");
  if (st.include_tasks) layers.push("작업");
  const extras = [];
  if (st.types.length) extras.push("종류 " + st.types.join(","));
  if (st.trust) extras.push(st.trust);
  if (st.status) extras.push(st.status);
  else if (st.include_deprecated) extras.push("all");
  if (st.tags.length) extras.push(st.tags.map(t => "#" + t).join(" "));
  if (st.all_terms) extras.push("모든 단어");
  $("search-target").textContent = [scopeText, layers.join(" · "), ...extras].join(" · ");
  const count = activeFilterCount(st);
  $("search-filter-toggle").classList.toggle("active", count > 0);
  $("search-filter-dot").hidden = count === 0;
  $("search-filter-toggle").setAttribute("aria-label", count > 0 ? "검색 필터 (" + count + "개 적용)" : "검색 필터");
}
function syncFilterUI() {
  const st = searchState || defaultSearchState();
  populateScopeOptions();
  $("sf-scope").value = st.scope;
  $("sf-type").value = st.types.join(", ");
  clearDynamicOptions($("sf-trust"));
  ensureSelectOption($("sf-trust"), st.trust);
  $("sf-trust").value = st.trust;
  const statusVal = st.status || (st.include_deprecated ? "all" : "");
  clearDynamicOptions($("sf-status"));
  ensureSelectOption($("sf-status"), statusVal);
  $("sf-status").value = statusVal;
  $("sf-tag").value = st.tags.join(", ");
  $("sf-specs").checked = st.include_specs;
  $("sf-tasks").checked = st.include_tasks;
  $("sf-all-terms").checked = st.all_terms;
  renderSearchSummary();
}
function syncSearchStateFromParsed(parsed, raw) {
  if (!searchState) searchState = defaultSearchState();
  searchState.text = parsed?.text || "";
  searchState.scope = parsed?.scope || "";
  searchState.types = parsed?.types ? [...parsed.types] : [];
  searchState.trust = parsed?.trust || "";
  searchState.tags = parsed?.tags ? [...parsed.tags] : [];
  searchState.status = parsed?.status || "";
  searchState.include_deprecated = !!parsed?.include_deprecated;
  searchState.include_specs = !!parsed?.include_specs;
  searchState.include_tasks = !!parsed?.include_tasks;
  searchState.all_terms = !!parsed?.all_terms;
  searchState.lastQuery = raw;
  syncFilterUI();
}
function closeSearchFilter(restoreFocus = false) {
  const pop = $("search-filter-popover");
  if (pop.hidden) return;
  if (restoreFocus && searchState) {
    if (document.activeElement === $("sf-scope")) $("sf-scope").value = searchState.scope;
    else if (document.activeElement === $("sf-type")) $("sf-type").value = searchState.types.join(", ");
    else if (document.activeElement === $("sf-tag")) $("sf-tag").value = searchState.tags.join(", ");
  }
  pop.hidden = true;
  $("search-filter-toggle").setAttribute("aria-expanded", "false");
  if (restoreFocus && $("search-filter-toggle").isConnected) $("search-filter-toggle").focus();
}
async function toggleSearchFilter() {
  const pop = $("search-filter-popover");
  if (!pop.hidden) { closeSearchFilter(false); return; }
  const raw = $("query").value.trim();
  if (searchState && raw && raw !== searchState.lastQuery) {
    clearTimeout(searchTimer);
    await runSearch(true);
  }
  await ensureSpaces();
  syncFilterUI();
  pop.hidden = false;
  $("search-filter-toggle").setAttribute("aria-expanded", "true");
  $("sf-scope").focus();
}
function applyFilterFromUI() {
  if (!searchState) searchState = defaultSearchState();
  const rawScope = $("sf-scope").value.trim();
  const scopeVal = rawScope === "all" ? "" : rawScope;
  const typeVal = $("sf-type").value.trim();
  const statusVal = $("sf-status").value;
  const tagVal = $("sf-tag").value.trim();
  searchState.scope = scopeVal;
  searchState.types = typeVal ? typeVal.split(/[,\s]+/).map(v => v.trim()).filter(Boolean) : [];
  searchState.trust = $("sf-trust").value;
  if (statusVal === "all") {
    searchState.status = "";
    searchState.include_deprecated = true;
  } else {
    searchState.status = statusVal;
    searchState.include_deprecated = false;
  }
  searchState.tags = tagVal ? tagVal.split(/[,\s]+/).map(v => v.replace(/^#+/, "").trim()).filter(Boolean) : [];
  searchState.include_specs = $("sf-specs").checked;
  searchState.include_tasks = $("sf-tasks").checked;
  searchState.all_terms = $("sf-all-terms").checked;
  const nextQuery = buildSearchQuery(searchState);
  searchState.baseScope = "";
  $("query").value = nextQuery;
  renderSearchSummary();
  clearTimeout(searchTimer);
  if (!nextQuery && !searchState.baseScope) {
    searchState.lastQuery = "";
    $("search-error").textContent = "";
    $("search-results").replaceChildren();
    $("search-count").textContent = "";
    return;
  }
  runSearch(true).catch(report);
}
function resetSearchFilters() {
  const text = searchState?.text || "";
  searchState = defaultSearchState("");
  searchState.text = text;
  $("query").value = text;
  syncFilterUI();
  clearTimeout(searchTimer);
  if (text) {
    runSearch(true).catch(report);
  } else {
    $("search-error").textContent = "";
    $("search-results").replaceChildren();
    $("search-count").textContent = "";
  }
}
function closeSearch(restoreFocus = true) {
  if ($("search-panel").hidden) return;
  clearTimeout(searchTimer); closeSearchFilter(false);
  $("search-panel").hidden = true; document.body.classList.remove("search-open");
  if (restoreFocus && searchFocus?.isConnected) searchFocus.focus();
}
function openSearch() {
  searchFocus = document.activeElement;
  const p = params();
  const baseScope = p.view === "space" && p.id ? p.id : "";
  searchState = defaultSearchState(baseScope);
  closeSearchFilter(false);
  $("search-panel").hidden = false; document.body.classList.add("search-open");
  $("query").value = ""; $("search-error").textContent = ""; $("search-results").replaceChildren(); $("search-count").textContent = "";
  syncFilterUI();
  ensureSpaces().then(() => { if (!$("search-panel").hidden) populateScopeOptions(); });
  $("query").focus();
}
async function runSearch(explicit = false) {
  if (!searchState) searchState = defaultSearchState();
  const raw = $("query").value.trim();
  if (!raw) {
    if (!explicit || !searchState.baseScope) {
      searchState = defaultSearchState(searchState.baseScope);
      syncFilterUI();
      $("search-error").textContent = "";
      $("search-results").replaceChildren();
      $("search-count").textContent = "";
      return;
    }
  }
  const req = ++searchReqSeq;
  const reqParams = {};
  if (raw) reqParams.q = raw;
  if (searchState.baseScope) reqParams.scope = searchState.baseScope;
  $("search-error").textContent = "";
  try {
    const result = await api("search", reqParams);
    if (req !== searchReqSeq || $("query").value.trim() !== raw || $("search-panel").hidden) return;
    syncSearchStateFromParsed(result.parsed, raw);
    const items = result.items || [];
    const total = typeof result.total === "number" ? result.total : items.length;
    $("search-count").textContent = total > items.length ? "총 " + total + "건 중 " + items.length + "건" : total + "건";
    $("search-results").replaceChildren();
    for (const hit of items) {
      const sub = hit.layer === "tasks" ? spaceLabel(hit.space) + " · 작업" : hit.layer === "specs" ? spaceLabel(hit.space) + " · 스펙" : [spaceLabel(hit.space || "shared"), hit.type].filter(Boolean).join(" · ");
      $("search-results").append(row(hit.title, {sub, marks: hit.layer === "knowledge" ? trustMarks(hit, {draftQuiet: true}) : hit.layer === "specs" ? trustMarks(hit) : [], excerpt: hit.snippet === hit.title ? "" : hit.snippet,
        onClick: () => go({view: "doc", path: hit.path})}));
    }
    if (!items.length) {
      const box = el("div", "empty-state");
      box.append(el("p", "", "결과 없음"));
      if (!searchState.include_specs || !searchState.include_tasks) {
        const actions = el("div", "search-empty-actions");
        const label = !searchState.include_specs && !searchState.include_tasks ? "스펙·작업 포함" : !searchState.include_specs ? "스펙 포함" : "작업 포함";
        const expand = el("button", "secondary-button", label);
        expand.type = "button";
        expand.id = "search-expand-layers";
        expand.addEventListener("click", () => {
          searchState.include_specs = true;
          searchState.include_tasks = true;
          $("query").value = buildSearchQuery(searchState);
          searchState.baseScope = "";
          syncFilterUI();
          runSearch(true).catch(report);
        });
        actions.append(expand);
        box.append(actions);
      }
      $("search-results").replaceChildren(box);
    }
  } catch (error) {
    if (req !== searchReqSeq || $("search-panel").hidden) return;
    searchState = defaultSearchState(searchState.baseScope);
    searchState.lastQuery = raw;
    syncFilterUI();
    $("search-error").textContent = error.message;
    $("search-results").replaceChildren();
    $("search-count").textContent = "";
  }
}

button("attention-open", () => go({view: "attention"}));
button("skills-update-open", () => { if (library?.source) go({view: "change", skill: library.source}); });
button("open-index", () => go({view: "doc", path: "knowledge/index.md"}));
button("open-log", () => go({view: "doc", path: "knowledge/log.md"}));
button("skills-open", () => go({view: "skills"})); button("help-open", () => go({view: "help"}));
button("space-back", () => {
  const p = params();
  const tab = TABS[p.tab] ? p.tab : "concepts";
  const cleanDir = (p.dir || "").replace(/\/+$/, "");
  if (tab === "concepts" && cleanDir) {
    const idx = cleanDir.lastIndexOf("/");
    const parent = idx >= 0 ? cleanDir.slice(0, idx) : "";
    const next = {view: "space", id: p.id, tab: "concepts"};
    if (parent) next.dir = parent;
    if (p.status) next.status = p.status;
    return go(next);
  }
  return go({});
});
button("doc-back", () => go(doc ? docHome(doc.path) : docHome(params().path || "")));
button("space-more", () => toggleMenu($("space-more"), $("space-menu")));
button("space-start-open", () => { closeMenu(); const id = params().id; if (id && id !== "shared") go({view: "help", command: "start-preview", scope: id, from: id}); });
button("change-back", () => go({view: "attention"}));
button("help-back", () => { const p = params(); return go(p.from ? {view: "space", id: p.from} : helpParent ? {view: "help", command: helpParent} : p.command ? {view: "help"} : {}); });
for (const node of $("space-tabs").children) node.addEventListener("click", () => go({view: "space", id: params().id, tab: node.dataset.tab}, true).catch(report));
button("doc-tab-content", () => showDocTab(false));
button("doc-tab-source", async () => { if (editing) { if (!(await leaveEdit())) return; clearDocConflict(); $("doc-error").textContent = ""; renderDocView(); } showDocTab(true); });
button("doc-edit", () => { closeMenu(); startEdit(); });
button("doc-verify", verifyDoc); button("doc-done", completeDoc); button("doc-delete", deleteDoc);
button("doc-more", () => toggleMenu($("doc-more"), $("doc-menu"))); button("skills-more", () => toggleMenu($("skills-more"), $("skills-menu")));
button("skills-back", () => goSkills(skillParent(params().path))); button("skill-switch", toggleSkill);
button("skill-file-back", () => goSkills(skillParent(params().path)));
button("skill-file-tab-content", () => showSkillFileTab(false)); button("skill-file-tab-source", () => showSkillFileTab(true));
button("change-approve", () => decide(true)); button("change-reject", () => decide(false));
button("skill-add", () => { $("add-url").value = ""; $("add-error").textContent = ""; $("add-dialog").showModal(); $("add-url").focus(); });
button("add-cancel", () => { if (!$("add-submit").disabled) { $("add-dialog").close(); $("skill-add").focus(); } });
$("add-dialog").addEventListener("cancel", event => { if ($("add-submit").disabled) event.preventDefault(); });
$("add-form").addEventListener("submit", async event => {
  event.preventDefault();
  const url = $("add-url").value.trim();
  if (!url) { $("add-error").textContent = "저장소 주소를 입력해 주세요."; return; }
  busy($("add-submit"), true); $("add-error").textContent = "";
  try {
    await api("skill-add", {}, {url});
    $("add-dialog").close();
    await render();
  } catch (error) { $("add-error").textContent = error.message; }
  finally { busy($("add-submit"), false); }
});
button("search-open", openSearch); button("search-close", () => closeSearch()); button("search-backdrop", () => closeSearch());
button("search-filter-toggle", toggleSearchFilter);
button("sf-reset", resetSearchFilters);
button("sf-close", () => closeSearchFilter(true));
for (const id of ["sf-scope", "sf-type", "sf-trust", "sf-status", "sf-tag", "sf-specs", "sf-tasks", "sf-all-terms"]) {
  $(id).addEventListener("change", applyFilterFromUI);
}
for (const id of ["sf-scope", "sf-type", "sf-tag"]) {
  $(id).addEventListener("keydown", event => { if (event.key === "Enter") { event.preventDefault(); applyFilterFromUI(); } });
}
$("search-form").addEventListener("submit", event => { event.preventDefault(); clearTimeout(searchTimer); runSearch(true).catch(report); });
$("query").addEventListener("input", () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => runSearch(false).catch(report), 220); });
button("theme-toggle", () => { $("theme-menu").hidden = !$("theme-menu").hidden; $("theme-toggle").setAttribute("aria-expanded", String(!$("theme-menu").hidden)); });
for (const node of document.querySelectorAll("[data-theme-choice]")) node.addEventListener("click", () => setTheme(node.dataset.themeChoice));
$("home").addEventListener("click", event => { if (event.ctrlKey || event.metaKey) return; event.preventDefault(); go({}).catch(report); });
document.addEventListener("pointerdown", event => {
  if (!event.target.closest(".actions-menu")) closeMenu();
  if (!$("theme-menu").hidden && !$("theme-menu").contains(event.target) && !$("theme-toggle").contains(event.target)) closeThemeMenu();
  if (!$("search-filter-popover").hidden && !$("search-filter-popover").contains(event.target) && !$("search-filter-toggle").contains(event.target)) closeSearchFilter(false);
});
document.addEventListener("keydown", event => {
  const key = event.key, typing = ["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement?.tagName);
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "s" && editing) { event.preventDefault(); saveDoc().catch(report); return; }
  if ($("confirm-dialog").open || $("add-dialog").open || $("field-dialog").open) return;
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "k") { event.preventDefault(); openSearch(); return; }
  if (key === "Escape") {
    if (!$("search-filter-popover").hidden) { closeSearchFilter(true); event.preventDefault(); }
    else if (!$("search-panel").hidden) { closeSearch(); event.preventDefault(); }
    else if (openMenu) { closeMenu(true); event.preventDefault(); }
    else if (!$("theme-menu").hidden) { closeThemeMenu(); $("theme-toggle").focus(); }
    return;
  }
  if (!typing && key === "/" && $("search-panel").hidden) { event.preventDefault(); openSearch(); }
});
addEventListener("popstate", async () => {
  if (!(await leaveEdit())) { history.pushState({}, "", lastUrl); return; }
  lastUrl = location.href; render().catch(report);
});
addEventListener("beforeunload", event => { if (dirty()) event.preventDefault(); });
try { setTheme(localStorage.getItem("ctm-theme") || "system"); } catch (_) { setTheme("system"); }
if (window.matchMedia) {
  const schemeQuery = window.matchMedia("(prefers-color-scheme: dark)");
  const onSchemeChange = () => { if ((document.documentElement.dataset.theme || "system") === "system") rerenderMermaid(); };
  if (schemeQuery.addEventListener) schemeQuery.addEventListener("change", onSchemeChange);
  else if (schemeQuery.addListener) schemeQuery.addListener(onSchemeChange);
}
render().catch(report);
