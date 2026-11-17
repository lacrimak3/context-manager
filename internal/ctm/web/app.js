"use strict";
const $ = id => document.getElementById(id);
const SVG_NS = "http://www.w3.org/2000/svg";
const ICONS = {
  more: ["M5 12h.01", "M12 12h.01", "M19 12h.01"],
  book: ["M4 3h6a3 3 0 0 1 3 3v15a4 4 0 0 0-4-2H4z", "M13 6a3 3 0 0 1 3-3h5v16h-4a4 4 0 0 0-4 2"],
  edit: ["m16 3 5 5-12 12-6 1 1-6z", "m14 5 5 5"],
  search: ["m21 21-4.35-4.35", "M19 11a8 8 0 1 1-16 0 8 8 0 0 1 16 0"],
  check: ["M9 11l3 3 8-8", "M20 12v6a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h9"],
  layers: ["m12 3 9 5-9 5-9-5z", "m3 13 9 5 9-5", "m3 17.5 9 5 9-5"],
  package: ["m21 8-9-5-9 5v8l9 5 9-5z", "m3 8 9 5 9-5", "M12 13v8"],
  "arrow-left": ["m12 19-7-7 7-7", "M5 12h14"],
  "chevron-right": ["m9 18 6-6-6-6"],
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

const LAYERS = {tasks: "작업", notes: "노트", memos: "메모"};
const KINDS = {added: "추가", modified: "수정", deleted: "삭제"};
const TYPES = {note: "노트", memo: "메모", skill: "내 스킬"};
const STATUSES = {doing: "진행 중", review: "확인 대기", blocked: "막힘", todo: "할 일"};
const PRIORITIES = {high: "높음", normal: "보통", low: "낮음"};
const DECISIONS = {approved: "승인", rejected: "되돌림", undone: "번복"};

let epoch = 0, doc = null, editing = false, review = null, change = null;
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
function report(error) { message(error?.message || "요청 실패"); }
async function api(operation, params = {}, body = null) {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) if (value !== null && value !== undefined && value !== "") query.set(key, value);
  const response = await fetch("/api/" + operation + "?" + query, body === null ? {} : {
    method: "POST", headers: {"Content-Type": "application/json", "X-CTM": "1"}, body: JSON.stringify(body)
  });
  const result = await response.json().catch(() => ({error: "응답 오류"}));
  if (!response.ok) { const error = new Error(result.error || "요청 실패"); error.code = result.code; throw error; }
  return result;
}
function spaceLabel(id) { return id === "shared" ? "공용" : id; }
function day(value) { return value ? String(value).slice(0, 10) : ""; }
function moment(unix) {
  const d = new Date(unix * 1000), two = n => String(n).padStart(2, "0");
  return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()) + " " + two(d.getHours()) + ":" + two(d.getMinutes());
}
// Memo files are named by time, so a decision is titled by its note or skill.
function pathsLabel(paths) {
  const memo = path => /(^|\/)memos\//.test(path), named = paths.filter(path => !memo(path));
  if (!named.length) return paths.length ? "메모 " + paths.length + "개" : "변경 없음";
  const first = named[0].startsWith("skills/own/") ? named[0].split("/")[2] : named[0].split("/").pop().replace(/\.(md|markdown)$/, "");
  return first + (paths.length > 1 ? " 외 " + (paths.length - 1) + "건" : "");
}
function decisionSub(decision) { return DECISIONS[decision.kind] + " · " + moment(decision.at); }
function button(id, action) { $(id).addEventListener("click", () => Promise.resolve().then(action).catch(report)); }
function busy(node, on) { node.setAttribute("aria-busy", String(on)); node.disabled = on; }
function empty(node, label) { node.replaceChildren(el("p", "empty-state", label)); }

function row(title, {sub = "", excerpt = "", trailing = "", iconName = "file-text", marks = [], onClick}) {
  const wrap = el("div", "entry-wrap"); wrap.setAttribute("role", "listitem");
  const node = el("button", "file-row"); node.type = "button";
  node.append(icon(iconName, "item-icon"));
  const main = el("span", "item-main"), head = el("span", "item-title", title);
  for (const mark of marks) head.append(" ", el("span", "mark", mark));
  main.append(head);
  if (sub) main.append(el("span", "item-sub", sub));
  if (excerpt) main.append(el("span", "item-excerpt", excerpt));
  node.append(main);
  if (trailing) node.append(el("span", "item-trailing", trailing));
  node.append(icon("chevron-right"));
  node.addEventListener("click", () => Promise.resolve().then(onClick).catch(report));
  wrap.append(node);
  return wrap;
}

// Navigation keeps the whole state in the address, so reload and back work.
function params() { return Object.fromEntries(new URL(location.href).searchParams); }
async function go(next, replace = false) {
  if (!(await leaveEdit())) return;
  const url = new URL(location.origin + "/");
  for (const [key, value] of Object.entries(next)) if (value) url.searchParams.set(key, value);
  history[replace ? "replaceState" : "pushState"]({}, "", url);
  lastUrl = url.href;
  await render();
}
// Showing the same address again refreshes it in place: the scroll position
// stays, so turning a skill on does not jump to the top.
let shownUrl = "";
function show(id) {
  const fresh = shownUrl !== location.href;
  shownUrl = location.href;
  for (const view of document.querySelectorAll("main > .view")) view.hidden = view.id !== id;
  closeMenu();
  if (fresh) window.scrollTo(0, 0);
  return fresh;
}
async function render() {
  const p = params(), current = ++epoch;
  closeSearch(false);
  refreshBadge();
  const views = {space: openSpace, doc: openDoc, review: openReview, change: openChange, "skill-file": openSkillFile, skills: openSkills, help: openHelp};
  await (views[p.view] || openOverview)(p, current);
}
async function refreshBadge() {
  try {
    const overview = await api("overview");
    const badge = $("review-badge");
    badge.hidden = !overview.review; badge.textContent = overview.review;
    $("review-open").setAttribute("aria-label", overview.review ? "검토 " + overview.review + "건" : "검토");
    return overview;
  } catch (_) { return null; }
}

async function openOverview(_, current) {
  show("overview-view"); $("overview-error").textContent = "";
  try {
    const overview = await api("overview");
    if (current !== epoch) return;
    const banner = $("review-banner");
    banner.hidden = !overview.review;
    banner.replaceChildren(el("span", "", "검토를 기다리는 변경 " + overview.review + "건"), icon("chevron-right"));
    $("spaces").replaceChildren();
    for (const space of overview.spaces) {
      const counts = ["노트 " + space.notes, space.tasks ? "작업 " + space.tasks : "", "메모 " + space.memos].filter(Boolean).join(" · ");
      $("spaces").append(row(spaceLabel(space.id), {sub: counts, iconName: "folder", trailing: space.pending ? "검토 " + space.pending : "",
        onClick: () => go({view: "space", id: space.id})}));
    }
  } catch (error) { if (current === epoch) $("overview-error").textContent = error.message; }
}

async function openSpace(p, current) {
  // Notes come first. The tasks tab appears only while there are tasks.
  show("space-view");
  let tab = LAYERS[p.tab] ? p.tab : "notes";
  const selectTab = () => {
    for (const node of $("space-tabs").children) {
      const selected = node.dataset.tab === tab;
      node.classList.toggle("selected", selected); node.setAttribute("aria-selected", String(selected));
    }
  };
  $("space-title").textContent = spaceLabel(p.id);
  if (p.id === "shared") $("tab-tasks").hidden = true;
  selectTab();
  $("space-error").textContent = ""; $("space-state").textContent = ""; $("space-list").replaceChildren();
  $("space-list").setAttribute("aria-busy", "true");
  try {
    const space = await api("space", {id: p.id});
    if (current !== epoch) return;
    $("tab-tasks").hidden = !space.tasks.length;
    if (tab === "tasks" && !space.tasks.length) tab = "notes";
    selectTab();
    if (space.tidy === "awaiting_review") $("space-state").textContent = "정리 결과 검토 대기";
    if (space.tidy === "in_progress") $("space-state").textContent = "정리 중";
    const list = $("space-list"), open = path => go({view: "doc", path});
    if (tab === "tasks") for (const task of space.tasks) {
      const meta = [STATUSES[task.status] || task.status, PRIORITIES[task.priority], task.owner && "@" + task.owner].filter(Boolean).join(" · ");
      list.append(row(task.title, {sub: meta, excerpt: task.problem ? "확인 필요: " + task.problem : task.next ? "다음: " + task.next : "", onClick: () => open(task.path)}));
    }
    if (tab === "notes") for (const note of space.notes) {
      list.append(row(note.title, {sub: note.description, marks: note.pending ? ["변경 대기"] : [],
        trailing: "읽힘 " + note.reads, excerpt: note.verified ? "확인 " + note.verified : "", onClick: () => open(note.path)}));
    }
    if (tab === "memos") for (const memo of space.memos) {
      list.append(row(memo.title, {sub: [day(memo.created), memo.source && "근거: " + memo.source].filter(Boolean).join(" · "),
        marks: memo.pending ? ["변경 대기"] : [], trailing: "다시 읽힘 " + memo.reads, onClick: () => open(memo.path)}));
    }
    if (!list.children.length) empty(list, {notes: "노트 없음", memos: "메모 없음"}[tab]);
  } catch (error) { if (current === epoch) $("space-error").textContent = error.message; }
  finally { if (current === epoch) $("space-list").setAttribute("aria-busy", "false"); }
}

function docHome(path) {
  const parts = path.split("/");
  return parts[0] === "shared" ? {view: "space", id: "shared", tab: parts[1]} : {view: "space", id: parts[1], tab: parts[2]};
}
function showDocTab(source) {
  $("doc-tab-content").classList.toggle("selected", !source); $("doc-tab-content").setAttribute("aria-selected", String(!source));
  $("doc-tab-source").classList.toggle("selected", source); $("doc-tab-source").setAttribute("aria-selected", String(source));
  $("doc-content").hidden = source; $("doc-source").hidden = !source;
  $("doc-actions").hidden = !source || !!doc?.pending;
  $("doc-raw").hidden = editing; $("doc-editor").hidden = !editing;
  $("doc-edit").hidden = editing; $("doc-cancel").hidden = !editing; $("doc-save").hidden = !editing;
}
async function openDoc(p, current) {
  show("doc-view"); doc = null; editing = false;
  $("doc-title").textContent = ""; $("doc-path").textContent = p.path || ""; $("doc-error").textContent = "";
  $("doc-content").replaceChildren(); $("doc-raw").textContent = ""; $("doc-pending").hidden = true;
  showDocTab(false);
  try {
    const loaded = await api("doc", {path: p.path});
    if (current !== epoch) return;
    doc = loaded;
    $("doc-title").textContent = doc.title; $("doc-path").textContent = spaceLabel(doc.space) + " · " + LAYERS[doc.layer];
    const meta = el("dl", "meta");
    for (const key of ["description", "source", "verified", "created", "status", "priority", "owner", "updated"]) {
      if (doc.meta[key] === undefined || doc.meta[key] === "") continue;
      meta.append(el("dt", "", {description: "언제 필요한지", source: "근거", verified: "확인한 날", created: "남긴 때", status: "상태", priority: "우선순위", owner: "담당", updated: "갱신"}[key]), el("dd", "", String(doc.meta[key])));
    }
    const body = el("div", "markdown"); body.innerHTML = doc.html;
    $("doc-content").replaceChildren(...(meta.children.length ? [meta] : []), body);
    $("doc-raw").textContent = doc.source;
    $("doc-pending").hidden = !doc.pending;
    showDocTab(false);
  } catch (error) { if (current === epoch) $("doc-error").textContent = error.code === "not_found" ? "문서 없음 · 지워졌거나 승인 전" : error.message; }
}
function dirty() { return editing && $("doc-editor").value !== doc?.source; }
async function leaveEdit() {
  if (!dirty()) { editing = false; return true; }
  const leave = await confirmDialog({title: "편집을 버리고 나갈까요?", ok: "나가기", cancel: "계속 편집", danger: true});
  if (leave) editing = false;
  return leave;
}
async function saveDoc() {
  if (!doc || !editing) return;
  busy($("doc-save"), true);
  try {
    await api("doc", {}, {path: doc.path, content: $("doc-editor").value, base: doc.source});
    editing = false;
    await render();
  } catch (error) { $("doc-error").textContent = error.message; }
  finally { busy($("doc-save"), false); }
}
async function deleteDoc() {
  closeMenu();
  if (!doc) return;
  const target = doc;
  const ok = await confirmDialog({title: "이 문서를 삭제할까요?", target: target.title, description: "삭제 전 내용은 이력에 남음", ok: "삭제하기", danger: true,
    run: () => api("doc-delete", {}, {path: target.path})});
  if (ok) await go(docHome(target.path), true);
}

function decisionText(decision) {
  if (!decision) return "";
  if (decision.as === "promoted") return "노트로 올림: " + decision.note;
  if (decision.as === "dropped") return "버림: " + decision.reason;
  return "";
}
function tidyText(tidy) {
  const s = tidy.summary;
  if (!tidy.finished || !s) return spaceLabel(tidy.space) + " 정리 중";
  return spaceLabel(tidy.space) + " 정리 결과 · 노트로 올림 " + s.promoted + " · 버림 " + s.dropped + " · 본문 " + s.lines_before + "줄 → " + s.lines_after + "줄";
}
async function openReview(_, current) {
  show("review-view"); $("review-error").textContent = ""; $("review-list").replaceChildren(); $("review-tidy").replaceChildren();
  $("review-history").hidden = true; $("history-list").replaceChildren();
  $("approve-all").hidden = true; $("review-count").textContent = "";
  try {
    review = await api("review");
    if (current !== epoch) return;
    const total = review.items.length + review.skills.length;
    $("review-count").textContent = total ? total + "건" : "";
    $("approve-all").hidden = !review.items.length;
    for (const tidy of review.tidy) $("review-tidy").append(el("p", "notice", tidyText(tidy)));
    for (const item of review.items) {
      $("review-list").append(row(item.title || item.path, {sub: [TYPES[item.type], KINDS[item.kind], item.type === "skill" ? "" : spaceLabel(item.space)].filter(Boolean).join(" · "),
        excerpt: decisionText(item.decision), onClick: () => go({view: "change", path: item.path})}));
    }
    for (const update of review.skills) {
      $("review-list").append(row(update.source, {iconName: "layers", sub: update.kind === "modified" ? "직접 수정됨" : "새 버전 · 변경 " + update.behind + "개",
        excerpt: update.kind === "modified" ? "" : update.log.split("\n")[0], onClick: () => go({view: "change", skill: update.source})}));
    }
    if (!total) empty($("review-list"), "검토할 변경 없음");
    for (const decision of review.history || []) {
      $("history-list").append(row(pathsLabel(decision.paths), {iconName: "check", sub: decisionSub(decision), marks: decision.undone ? ["번복됨"] : [],
        excerpt: decision.reason ? "이유: " + decision.reason : "", onClick: () => go({view: "change", decision: decision.id})}));
    }
    $("review-history").hidden = !$("history-list").children.length;
  } catch (error) { if (current === epoch) $("review-error").textContent = error.message; }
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
  $("change-error").textContent = ""; $("change-diff").replaceChildren(); $("change-decision").textContent = "";
  $("change-title").textContent = ""; $("change-sub").textContent = "";
  $("change-approve").hidden = true; $("change-reject").hidden = true;
  try {
    if (p.decision) {
      const result = await api("review-decision", {id: p.decision});
      if (current !== epoch) return;
      const decision = result.decision, open = decision.kind !== "undone" && !decision.undone;
      change = {decision: decision.id, kind: decision.kind, title: pathsLabel(decision.paths)};
      $("change-title").textContent = change.title;
      $("change-sub").textContent = decisionSub(decision) + " · " + decision.paths.length + "건";
      $("change-decision").textContent = [decision.reason && "이유: " + decision.reason, decision.undone && "번복된 결정"].filter(Boolean).join(" ");
      $("change-reject").textContent = decision.kind === "approved" ? "이 변경 되돌리기" : "이 변경 반영하기"; $("change-reject").hidden = !open;
      renderDiff($("change-diff"), result.diff, decision.paths.length > 1);
      $("change-title").focus();
      return;
    }
    const [list, detail] = await Promise.all([api("review"), api("review-diff", p.skill ? {skill: p.skill} : {path: p.path})]);
    if (current !== epoch) return;
    if (p.skill) {
      const update = list.skills.find(item => item.source === p.skill);
      if (!update) throw Object.assign(new Error(), {code: "not_found"});
      change = {skill: p.skill, kind: update.kind};
      $("change-title").textContent = p.skill;
      $("change-sub").textContent = update.kind === "modified" ? "직접 수정됨" : "받아 온 스킬의 새 버전 · 변경 " + update.behind + "개";
      $("change-approve").textContent = "새 버전 반영"; $("change-approve").hidden = update.kind === "modified";
      $("change-reject").textContent = update.kind === "modified" ? "수정 되돌리기" : "이번 버전 건너뛰기";
    } else {
      const item = list.items.find(item => item.path === p.path);
      if (!item) throw Object.assign(new Error(), {code: "not_found"});
      change = {path: item.path, title: item.title || item.path};
      $("change-title").textContent = change.title;
      $("change-sub").textContent = [TYPES[item.type], KINDS[item.kind], item.path].join(" · ");
      $("change-decision").textContent = decisionText(item.decision);
      $("change-approve").textContent = "승인"; $("change-approve").hidden = false;
      $("change-reject").textContent = "되돌리기";
    }
    $("change-reject").hidden = false;
    renderDiff($("change-diff"), detail.diff);
    $("change-title").focus();
  } catch (error) {
    if (current === epoch) $("change-error").textContent = error.code !== "not_found" ? error.message : p.decision ? "결정 없음" : "이미 처리된 변경";
  }
}
async function decide(approve) {
  if (!change) return;
  const target = change;
  if (target.decision) {
    const approved = target.kind === "approved";
    if (!(await confirmDialog({title: approved ? "승인된 변경을 되돌릴까요?" : "되돌렸던 변경을 반영할까요?", target: target.title,
      ok: approved ? "되돌리기" : "반영하기", danger: approved, run: () => api("review-undo", {}, {id: target.decision})}))) return;
    await go({view: "review"}, true);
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
  } else if (approve) {
    busy($("change-approve"), true);
    try { await api("review-approve", {}, {paths: [target.path]}); } finally { busy($("change-approve"), false); }
  } else {
    if (!(await confirmDialog({title: "이 변경을 되돌릴까요?", target: target.title, ok: "되돌리기", danger: true,
      run: () => api("review-reject", {}, {paths: [target.path]})}))) return;
  }
  await go({view: "review"}, true);
}
async function approveAll() {
  const count = review?.items.length || 0;
  if (!count) return;
  if (!(await confirmDialog({title: "변경 " + count + "건을 모두 승인할까요?", ok: "모두 승인",
    run: () => api("review-approve", {}, {paths: []})}))) return;
  await render();
}

// The library is browsed like folders. Received sources stay as received;
// own skills can be grouped into folders and moved.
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
    $("skills-list").replaceChildren(); $("skills-notice").hidden = true; $("skill-use").hidden = true; $("skills-actions").hidden = true;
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
    $("skills-notice").hidden = true; $("skill-use").hidden = true;
    const sourceRoot = !root && path === sourceRootOf(path);
    $("skills-path").textContent = root ? "" : sourceRoot ? folder.url || "" : skillCrumbs(path).slice(0, -1).join(" / ");
    if (sourceRoot && folder.update) {
      const notice = $("skills-notice");
      notice.replaceChildren(folder.update.kind === "modified" ? "직접 수정됨 " : "새 버전 있음 ");
      const open = el("button", "text-button", "변경 보기"); open.type = "button";
      open.addEventListener("click", () => go({view: "change", skill: folder.source}).catch(report));
      notice.append(open); notice.hidden = false;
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

// Skill documents link to their other files by relative paths.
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
  } catch (error) { if (current === epoch) $("skill-file-error").textContent = error.code === "not_found" ? "파일 없음 · 옮겨졌거나 지워짐" : error.message; }
}

async function openHelp(p, current) {
  show("help-view");
  const result = await api("help");
  if (current !== epoch) return;
  const page = p.command === "setup" ? {command: "설정 안내", content: result.setup} : result.pages.find(item => item.command === p.command);
  $("help-list").hidden = !!page; $("help-content").hidden = !page;
  $("help-title").textContent = page ? page.command : "도움말";
  if (page) { $("help-text").textContent = page.content; return; }
  const item = (label, command) => {
    const node = el("button", "system-row"); node.type = "button";
    node.append(icon("book"), el("span", "", label), icon("chevron-right"));
    node.addEventListener("click", () => go({view: "help", command}).catch(report));
    return node;
  };
  $("help-list").replaceChildren(item("설정 안내", "setup"), ...result.pages.map(page => item(page.command + " -h", page.command)));
}

// One dialog serves every confirmation. With run, the action happens while
// the dialog is open so a failure can be shown next to the choice.
function confirmDialog({title, target = "", description = "", ok, cancel = "취소", danger = false, run = null}) {
  const dialog = $("confirm-dialog"), focus = document.activeElement;
  $("confirm-title").textContent = title; $("confirm-target").textContent = target; $("confirm-target").hidden = !target;
  $("confirm-description").textContent = description; $("confirm-error").textContent = "";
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
      try { await run(); working = false; release(); done(true); }
      catch (error) { working = false; release(); $("confirm-error").textContent = error.message; }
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

// A form dialog asks for one value: a name typed in, or one of the options.
// run receives the value while the dialog stays open to show a failure.
function fieldDialog({title, target = "", label, value = "", options = null, ok, run}) {
  const dialog = $("field-dialog"), focus = document.activeElement, input = options ? $("field-select") : $("field-input");
  $("field-title").textContent = title; $("field-target").textContent = target; $("field-target").hidden = !target;
  $("field-label").textContent = label; $("field-label").htmlFor = input.id; $("field-error").textContent = "";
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
      try { await run(input.value.trim()); working = false; release(); done(true); }
      catch (error) { working = false; release(); $("field-error").textContent = error.message; input.focus(); }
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
  menu.querySelector("button:not(:disabled)")?.focus();
}
function closeThemeMenu() { $("theme-menu").hidden = true; $("theme-toggle").setAttribute("aria-expanded", "false"); }
function setTheme(value) {
  const mode = ["system", "light", "dark"].includes(value) ? value : "system";
  document.documentElement.dataset.theme = mode;
  try { localStorage.setItem("ctm-theme", mode); } catch (_) {}
  $("theme-toggle").replaceChildren(icon(mode === "system" ? "monitor" : mode === "light" ? "sun" : "moon"));
  for (const node of document.querySelectorAll("[data-theme-choice]")) { const active = node.dataset.themeChoice === mode; node.classList.toggle("active", active); node.setAttribute("aria-pressed", String(active)); }
  closeThemeMenu();
}
function closeSearch(restoreFocus = true) {
  if ($("search-panel").hidden) return;
  clearTimeout(searchTimer); $("search-panel").hidden = true; document.body.classList.remove("search-open");
  if (restoreFocus && searchFocus?.isConnected) searchFocus.focus();
}
function openSearch() {
  searchFocus = document.activeElement; $("search-panel").hidden = false; document.body.classList.add("search-open");
  $("query").value = ""; $("search-results").replaceChildren(); $("search-count").textContent = ""; $("query").focus();
}
async function runSearch() {
  const query = $("query").value.trim();
  if (!query) { $("search-results").replaceChildren(); $("search-count").textContent = ""; return; }
  const result = await api("search", {q: query});
  if ($("query").value.trim() !== query || $("search-panel").hidden) return;
  $("search-results").replaceChildren(); $("search-count").textContent = result.items.length + "개";
  for (const hit of result.items) {
    $("search-results").append(row(hit.title, {sub: spaceLabel(hit.space || "shared") + " · " + LAYERS[hit.layer], excerpt: hit.snippet === hit.title ? "" : hit.snippet,
      onClick: () => go({view: "doc", path: hit.path})}));
  }
  if (!result.items.length) empty($("search-results"), "결과 없음");
}

button("review-open", () => go({view: "review"})); button("review-banner", () => go({view: "review"}));
button("skills-open", () => go({view: "skills"})); button("help-open", () => go({view: "help"}));
button("space-back", () => go({})); button("doc-back", () => go(doc ? docHome(doc.path) : docHome(params().path || "shared/notes/x")));
button("change-back", () => go({view: "review"})); button("help-back", () => go(params().command ? {view: "help"} : {}));
for (const node of $("space-tabs").children) node.addEventListener("click", () => go({view: "space", id: params().id, tab: node.dataset.tab}, true).catch(report));
button("doc-tab-content", async () => { if (await leaveEdit()) showDocTab(false); });
button("doc-tab-source", () => showDocTab(true));
button("doc-edit", () => { if (!doc) return; editing = true; $("doc-editor").value = doc.source; showDocTab(true); $("doc-editor").focus(); });
button("doc-cancel", async () => { if (await leaveEdit()) showDocTab(true); });
button("doc-save", saveDoc); button("doc-delete", deleteDoc);
button("doc-review", () => go({view: "change", path: doc.path}));
button("doc-more", () => toggleMenu($("doc-more"), $("doc-menu"))); button("skills-more", () => toggleMenu($("skills-more"), $("skills-menu")));
button("skills-back", () => goSkills(skillParent(params().path))); button("skill-switch", toggleSkill);
button("skill-file-back", () => goSkills(skillParent(params().path)));
button("skill-file-tab-content", () => showSkillFileTab(false)); button("skill-file-tab-source", () => showSkillFileTab(true));
button("change-approve", () => decide(true)); button("change-reject", () => decide(false)); button("approve-all", approveAll);
button("skill-add", () => { $("add-url").value = ""; $("add-error").textContent = ""; $("add-dialog").showModal(); $("add-url").focus(); });
button("add-cancel", () => { if (!$("add-submit").disabled) { $("add-dialog").close(); $("skill-add").focus(); } });
$("add-dialog").addEventListener("cancel", event => { if ($("add-submit").disabled) event.preventDefault(); });
$("add-form").addEventListener("submit", async event => {
  event.preventDefault();
  const url = $("add-url").value.trim();
  if (!url) { $("add-error").textContent = "저장소 주소를 입력해 주세요."; return; }
  busy($("add-submit"), true); $("add-error").textContent = "";
  try {
    const source = await api("skill-add", {}, {url});
    $("add-dialog").close();
    await render();
  } catch (error) { $("add-error").textContent = error.message; }
  finally { busy($("add-submit"), false); }
});
button("search-open", openSearch); button("search-close", () => closeSearch()); button("search-backdrop", () => closeSearch());
$("search-form").addEventListener("submit", event => { event.preventDefault(); clearTimeout(searchTimer); runSearch().catch(report); });
$("query").addEventListener("input", () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => runSearch().catch(report), 220); });
button("theme-toggle", () => { $("theme-menu").hidden = !$("theme-menu").hidden; $("theme-toggle").setAttribute("aria-expanded", String(!$("theme-menu").hidden)); });
for (const node of document.querySelectorAll("[data-theme-choice]")) node.addEventListener("click", () => setTheme(node.dataset.themeChoice));
$("home").addEventListener("click", event => { if (event.ctrlKey || event.metaKey) return; event.preventDefault(); go({}).catch(report); });
document.addEventListener("pointerdown", event => {
  if (!event.target.closest(".actions-menu")) closeMenu();
  if (!$("theme-menu").hidden && !$("theme-menu").contains(event.target) && !$("theme-toggle").contains(event.target)) closeThemeMenu();
});
document.addEventListener("keydown", event => {
  const key = event.key, typing = ["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement?.tagName);
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "s" && editing) { event.preventDefault(); saveDoc().catch(report); return; }
  if ($("confirm-dialog").open || $("add-dialog").open || $("field-dialog").open) return;
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "k") { event.preventDefault(); openSearch(); return; }
  if (key === "Escape") {
    if (!$("search-panel").hidden) { closeSearch(); event.preventDefault(); }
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
render().catch(report);
