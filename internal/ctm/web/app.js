"use strict";
const $ = id => document.getElementById(id);
const SVG_NS = "http://www.w3.org/2000/svg";
const ICONS = {
  plus: ["M12 5v14", "M5 12h14"],
  more: ["M5 12h.01", "M12 12h.01", "M19 12h.01"],
  book: ["M4 3h6a3 3 0 0 1 3 3v15a4 4 0 0 0-4-2H4z", "M13 6a3 3 0 0 1 3-3h5v16h-4a4 4 0 0 0-4 2"],
  edit: ["m16 3 5 5-12 12-6 1 1-6z", "m14 5 5 5"],
  search: ["m21 21-4.35-4.35", "M19 11a8 8 0 1 1-16 0 8 8 0 0 1 16 0"],
  filter: ["M4 6h16l-6 7v5l-4 2v-7z"],
  board: ["M4 5h16v14H4z", "M9 5v14", "M15 5v14"],
  refresh: ["M20 11a8 8 0 0 0-14.9-4", "M4 4v5h5", "M4 13a8 8 0 0 0 14.9 4", "M20 20v-5h-5"],
  "arrow-left": ["m12 19-7-7 7-7", "M5 12h14"],
  "chevron-right": ["m9 18 6-6-6-6"],
  "chevron-down": ["m6 9 6 6 6-6"],
  folder: ["M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v10H3z"],
  file: ["M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z", "M14 2v6h6"],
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
  for (const shape of ICONS[name] || ICONS.file) {
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute("d", shape);
    svg.append(path);
  }
  return svg;
}
document.querySelectorAll("[data-icon]").forEach(node => node.replaceWith(icon(node.dataset.icon)));


let directory = "", file = null, tab = "content";
let cursor = null, searchCursor = null, listCount = 0, searchCount = 0;
let listEpoch = 0, readEpoch = 0, searchEpoch = 0, helpEpoch = 0;
let editing = false, saving = false, browserScroll = 0;
let searchTimer, statusTimer, searchReturnFocus, helpCatalog;
let lastUrl = location.href;
let newKind = "document", newParent = "", creating = false, deleting = false, deleteTarget = null, deleteFocus = null;
let deletedMode = false, historyEntries = [], historyCursor = null;
let taskWorkspace = "";
let historyEpoch = 0, historyDetailEpoch = 0, historySource = false, historyExists = true;
let historySelected = null, historyPage = null, historyDoc = null, restoring = false, restoreDraft = null, restoreFocus = null;
const titles = {shared: "공용", workspaces: "워크스페이스"};

function message(label) {
  clearTimeout(statusTimer);
  $("status").textContent = label;
  if (label) statusTimer = setTimeout(() => { $("status").textContent = ""; }, 3000);
}
function report(error) { message(error?.message || "요청 실패"); }
async function api(operation, params = {}, body = null) {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) if (value !== null && value !== undefined) query.set(key, value);
  const response = await fetch("/api/viewer/" + operation + "?" + query, body === null ? {} : {
    method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)
  });
  if (!(response.headers.get("content-type") || "").includes("application/json")) throw new Error("응답 오류");
  const result = await response.json();
  if (!response.ok) { const error = new Error(result.error?.message || "요청 실패"); error.code = result.error?.code; throw error; }
  return result;
}
function pathParent(path) { return path.split("/").slice(0, -1).join("/"); }
function pathName(path) { return path.split("/").pop() || "기억"; }
function displayName(path) { return titles[path] || pathName(path); }
function formatSize(bytes) {
  if (bytes == null) return "";
  if (bytes < 1024) return bytes + " B";
  if (bytes < 1048576) return (bytes / 1024).toFixed(bytes < 10240 ? 1 : 0) + " KB";
  return (bytes / 1048576).toFixed(1) + " MB";
}
function actionButton(label, action, className = "") {
  const button = document.createElement("button");
  button.type = "button"; button.className = className; button.textContent = label;
  button.addEventListener("click", () => Promise.resolve().then(action).catch(report));
  return button;
}
function empty(element, label) {
  const node = document.createElement("p");
  node.className = "empty-state"; node.textContent = label; element.replaceChildren(node);
}
function showView(id) {
  closeMenus();
  for (const view of document.querySelectorAll("main > .view")) view.hidden = view.id !== id;
  window.scrollTo(0, 0);
}
function address(changes, replace = false) {
  const url = new URL(location.href);
  for (const [name, value] of Object.entries(changes)) {
    if (value === null || value === "") url.searchParams.delete(name);
    else url.searchParams.set(name, value);
  }
  history[replace ? "replaceState" : "pushState"]({}, "", url);
  lastUrl = url.href;
}
function memoryAddress(path = null, anchor = null, replace = false) {
  address({path: directory, file: path, anchor, view: null, topic: null, command: null, board: taskWorkspace || null}, replace);
}
function dirty() { return editing && $("editor").value !== file?.content; }
async function allowLeave() {
  if (!dirty()) { editing = false; return true; }
  const dialog = $("discard-dialog");
  const discard = await new Promise(resolve => {
    const done = value => { dialog.close(); cleanup(); resolve(value); };
    const keep = () => done(false), remove = () => done(true), cancel = event => { event.preventDefault(); done(false); };
    const cleanup = () => {
      $("keep-editing").removeEventListener("click", keep);
      $("discard-edit").removeEventListener("click", remove);
      dialog.removeEventListener("cancel", cancel);
    };
    $("keep-editing").addEventListener("click", keep);
    $("discard-edit").addEventListener("click", remove);
    dialog.addEventListener("cancel", cancel);
    dialog.showModal(); $("keep-editing").focus();
  });
  if (discard) editing = false;
  return discard;
}
function entryRow(item, search = false) {
  const folder = item.type === "directory";
  const wrapper = document.createElement("div"); wrapper.className = "entry-wrap"; wrapper.setAttribute("role", "listitem");
  const button = document.createElement("button");
  button.type = "button"; button.className = "file-row entry" + (folder ? " directory" : ""); button.dataset.path = item.path;
  button.append(icon(folder ? "folder" : "file-text", "item-icon"));
  const main = document.createElement("span"); main.className = "item-main";
  const title = document.createElement("span"); title.className = "item-title"; title.textContent = displayName(item.path); main.append(title);
  if (search) {
    const path = document.createElement("span"); path.className = "item-sub"; path.textContent = item.path; main.append(path);
    if (item.snippet) { const excerpt = document.createElement("span"); excerpt.className = "item-excerpt"; excerpt.textContent = item.snippet; main.append(excerpt); }
  }
  button.append(main);
  if (!search && !folder) { const size = document.createElement("span"); size.className = "item-trailing"; size.textContent = item.deleted ? "삭제됨" : formatSize(item.size_bytes); button.append(size); }
  if (folder) button.append(icon("chevron-right"));
  button.addEventListener("click", () => (folder ? navigate(item.path) : openFile(item.path)).catch(report));
  wrapper.append(button); return wrapper;
}
function breadcrumbs() {
  const nav = $("breadcrumbs"); nav.replaceChildren(actionButton("기억", () => navigate("")));
  let current = "";
  for (const part of directory.split("/").filter(Boolean)) {
    current = current ? current + "/" + part : part;
    const target = current, separator = document.createElement("span");
    separator.className = "crumb-separator"; separator.append(icon("chevron-right"));
    nav.append(separator, actionButton(displayName(target), () => navigate(target)));
  }
  updateActions();
  $("up").disabled = !directory; $("folder-title").textContent = displayName(directory);
  requestAnimationFrame(() => { nav.scrollLeft = nav.scrollWidth; });
}
async function loadList(append = false) {
  const epoch = ++listEpoch, path = directory;
  $("entries").setAttribute("aria-busy", "true");
  try {
    const result = await api(deletedMode ? "history-deleted" : "list", {path, limit: 40, cursor: append ? cursor : null});
    if (epoch !== listEpoch || directory !== path) return;
    if (!append) { $("entries").replaceChildren(); listCount = 0; }
    result.items.forEach(item => $("entries").append(entryRow(item)));
    listCount += result.items.length; cursor = result.next_cursor;
    $("list-count").textContent = listCount + (cursor !== null ? "+" : "") + "개";
    $("more").hidden = cursor === null;
    if (!listCount) empty($("entries"), deletedMode ? "삭제된 문서 이력 없음" : "문서 없음");
    updateActions();
    $("folder-title").textContent = displayName(directory) + (deletedMode ? " · 삭제된 문서" : "");
  } finally { if (epoch === listEpoch) $("entries").setAttribute("aria-busy", "false"); }
}
async function navigate(path, {fromPop = false, restoreScroll = false} = {}) {
  if (!(await allowLeave())) return;
  taskWorkspace = "";
  ++readEpoch; ++helpEpoch; ++historyEpoch; ++historyDetailEpoch; directory = path; cursor = null;
  if (!path) deletedMode = false;
  $("browser-error").textContent = "";
  closeSearch(false); showView("browser-view"); breadcrumbs();
  if (!fromPop) memoryAddress();
  await loadList();
  if (restoreScroll) requestAnimationFrame(() => window.scrollTo(0, browserScroll));
}
function renderDocument(result) {
  file = result; editing = false; updateActions(); ++historyEpoch; ++historyDetailEpoch;
  historyEntries = []; historyCursor = null; $("history-list").replaceChildren(); $("history-detail").hidden = true;
  for (const name of ["content", "raw", "links"]) $(name + "-tab").disabled = Boolean(file.deleted);
  $("file-name").textContent = pathName(file.path); $("file-path").textContent = file.path;
  $("content").replaceChildren();
  if (file.metadata && Object.keys(file.metadata).length) {
    const details = document.createElement("details"); details.className = "frontmatter";
    const summary = document.createElement("summary"); summary.textContent = "속성";
    const pre = document.createElement("pre"); pre.textContent = JSON.stringify(file.metadata, null, 2);
    details.append(summary, pre); $("content").append(details);
  }
  const body = document.createElement("div"); body.className = "markdown"; body.innerHTML = file.content_html;
  $("content").append(body); $("raw-text").textContent = file.content; $("editor").value = file.content;
  renderRelations(file.links || [], "links-list", "links-count", false);
  renderRelations(file.backlinks || [], "backlinks-list", "backlinks-count", true);
  showTab("content");
}
async function openFile(path, anchor = null, {fromPop = false} = {}) {
  if (!(await allowLeave())) return;
  const epoch = ++readEpoch; ++helpEpoch;
  let result;
  try { result = await api("read", {path}); }
  catch (error) {
    if (error.code !== "not_found") throw error;
    const page = await api("history", {path, limit: 1});
    if (!page.items.length) throw error;
    result = {path, content: "", metadata: {}, links: [], backlinks: [], content_html: "", deleted: true};
  }
  if (epoch !== readEpoch) return;
  if (!$("browser-view").hidden) browserScroll = window.scrollY;
  const parent = pathParent(result.path);
  if (directory !== parent) { directory = parent; breadcrumbs(); loadList().catch(report); }
  closeSearch(false); renderDocument(result); showView("file-view");
  if (!fromPop) memoryAddress(file.path, anchor);
  if (result.deleted) { showTab("history"); await loadHistory(); }
  if (anchor) requestAnimationFrame(() => document.getElementById(anchor)?.scrollIntoView({block: "start"}));
}
function showTab(value) {
  tab = value;
  for (const name of ["content", "raw", "links", "history"]) {
    const button = $(name + "-tab"), selected = value === name;
    button.classList.toggle("selected", selected); button.setAttribute("aria-selected", String(selected)); button.tabIndex = selected ? 0 : -1;
  }
  $("content").hidden = value !== "content"; $("raw-content").hidden = value !== "raw"; $("relations").hidden = value !== "links";
  $("history-content").hidden = value !== "history";
  $("raw-actions").hidden = value !== "raw" || Boolean(file?.deleted);
  $("raw-text").hidden = editing; $("editor").hidden = !editing; $("edit").hidden = editing;
  $("cancel-edit").hidden = !editing; $("save").hidden = !editing;
  $("draft-state").textContent = dirty() ? "수정 중" : "";
}
async function selectTab(value) { if (editing && !(await allowLeave())) return; showTab(value); if (value === "history") await loadHistory(); }
function historyDate(item) {
  return new Date(item.recorded_at * 1000).toLocaleString("ko-KR");
}
function historyChange(item) { return {A: "추가", M: "수정", D: "삭제"}[item.change] || "변경"; }
function historyLabel(item) { return historyDate(item) + " · " + historyChange(item); }
function historyView(source) {
  historySource = source;
  $("history-diff-view").checked = !source; $("history-source-view").checked = source;
  $("history-diff").hidden = source; $("history-source").hidden = !source;
  $("history-compare").hidden = source;
  $("history-absent").hidden = !source || historyExists;
}
function historyOverview(focus = true) {
  ++historyDetailEpoch;
  $("history-detail").hidden = true; $("history-overview").hidden = false;
  if (focus) {
    const row = [...$("history-list").children].find(node => node.dataset.revision === historySelected);
    row?.focus();
  }
}
async function loadHistory(append = false) {
  if (!file) return;
  const epoch = ++historyEpoch, path = file.path;
  if (!append) { ++historyDetailEpoch; historySelected = null; historyPage = null; historyOverview(false); }
  $("history-error").textContent = ""; $("history-retry").hidden = true;
  $("history-list").setAttribute("aria-busy", "true");
  try {
    const result = await api("history", {path, limit: 20, cursor: append ? historyCursor : null});
    if (epoch !== historyEpoch || file?.path !== path) return;
    if (!append) { historyEntries = []; $("history-list").replaceChildren(); historyPage = result; }
    const previousCount = historyEntries.length;
    historyEntries.push(...result.items); historyCursor = result.next_cursor;
    const states = [];
    if (result.deleted) states.push("삭제된 문서");
    if (result.pending) states.push("아직 기록되지 않은 변경이 있어요.");
    if (result.status.last_error) states.push("자동 기록을 남기지 못했어요. 다음 기록 때 다시 시도해요.");
    $("history-state").textContent = states.join(" ");
    for (const [index, item] of result.items.entries()) {
      const row = actionButton("", () => selectHistory(item.revision), "history-row");
      const main = document.createElement("span"); main.className = "history-main";
      const date = document.createElement("strong"); date.textContent = historyDate(item);
      const detail = document.createElement("small"); detail.textContent = historyChange(item) + (previousCount + index === 0 ? " · 가장 최근 기록" : "");
      main.append(date, detail); row.append(main, icon("chevron-right"));
      row.dataset.revision = item.revision; row.setAttribute("aria-label", historyLabel(item) + " 기록 보기");
      $("history-list").append(row);
    }
    $("history-more").hidden = historyCursor === null;
    if (!historyEntries.length) empty($("history-list"), "기록 없음");
  } catch (error) {
    if (epoch === historyEpoch) { $("history-error").textContent = "이력을 불러오지 못했어요. 다시 불러와 주세요."; $("history-retry").hidden = false; }
  } finally { if (epoch === historyEpoch) $("history-list").setAttribute("aria-busy", "false"); }
}
async function selectHistory(revision) {
  historySelected = revision; historyDoc = null;
  const item = historyEntries.find(entry => entry.revision === revision);
  if (!item) return;
  $("history-overview").hidden = true; $("history-detail").hidden = false;
  $("history-title").textContent = historyDate(item);
  $("history-meta").textContent = historyChange(item) + " · 버전 " + revision.slice(0, 10);
  $("history-before").replaceChildren(new Option("직전 기록", ""));
  for (const entry of historyEntries) if (entry.revision !== revision) $("history-before").add(new Option(historyLabel(entry), entry.revision));
  $("history-compare").open = false;
  historyView(false);
  for (const row of $("history-list").children) {
    const selected = row.dataset.revision === revision;
    row.classList.toggle("selected", selected);
    if (selected) row.setAttribute("aria-current", "true"); else row.removeAttribute("aria-current");
  }
  $("history-title").focus();
  await loadHistoryDetail();
}
async function loadHistoryDetail() {
  if (!file || !historySelected) return;
  const epoch = ++historyDetailEpoch, path = file.path, after = historySelected, before = $("history-before").value;
  $("history-detail").setAttribute("aria-busy", "true");
  $("history-restore").disabled = true;
  $("history-error").textContent = ""; historyExists = true; historyDoc = null;
  $("history-source").textContent = ""; $("history-diff").replaceChildren(); $("history-absent").hidden = true;
  try {
    const [doc, difference] = await Promise.all([api("history-show", {path, revision: after}), api("history-diff", {path, before, after})]);
    if (epoch !== historyDetailEpoch || file?.path !== path) return;
    historyDoc = doc; historyExists = doc.exists; $("history-source").textContent = doc.content;
    const lines = difference.diff.split("\n").filter(line => !/^(diff --git |index |--- |\+\+\+ |new file mode |deleted file mode |old mode |new mode )/.test(line));
    if (!difference.diff) $("history-diff").textContent = "변경 내용이 없어요.";
    else for (const line of lines) {
      const span = document.createElement("span"); span.textContent = line;
      span.className = "diff-line " + (line.startsWith("@@") ? "diff-header" : line.startsWith("+") ? "diff-added" : line.startsWith("-") ? "diff-removed" : "");
      $("history-diff").append(span);
    }
    $("history-restore").disabled = !doc.exists;
    historyView(historySource);
  } catch (error) {
    if (epoch === historyDetailEpoch) { $("history-error").textContent = "기록을 불러오지 못했어요. 기록 목록에서 다시 선택해 주세요."; }
  } finally { if (epoch === historyDetailEpoch) $("history-detail").setAttribute("aria-busy", "false"); }
}
function closeRestore() {
  if (restoring) return;
  $("restore-dialog").close();
  restoreDraft = null;
  restoreFocus?.focus();
}
function confirmRestore() {
  if (!file || !historyDoc?.exists || !historyPage) return;
  const item = historyEntries.find(entry => entry.revision === historySelected);
  restoreDraft = {path: file.path, revision: historySelected};
  restoreFocus = document.activeElement;
  $("restore-file").textContent = file.path;
  $("restore-date").textContent = historyDate(item) + " 기록";
  $("restore-description").textContent = historyPage.deleted ? "같은 경로에 문서를 다시 만들어요." : "파일 내용을 이 기록으로 바꿔요. 현재 내용은 이력에 먼저 남겨요.";
  $("restore-error").textContent = ""; $("restore-confirm").hidden = false; $("restore-confirm").disabled = false;
  $("restore-dialog").showModal(); $("restore-cancel").focus();
}
async function restoreHistory(event) {
  event.preventDefault();
  if (restoring || !restoreDraft) return;
  restoring = true;
  $("restore-confirm").disabled = true; $("restore-cancel").disabled = true;
  $("restore-confirm").textContent = "복원 중"; $("restore-form").setAttribute("aria-busy", "true"); $("restore-error").textContent = "";
  try {
    const result = await api("history-restore", {}, restoreDraft);
    const path = restoreDraft.path;
    restoring = false; closeRestore();
    if (result.warning) {
      await loadHistory(); $("history-error").textContent = result.warning;
    } else {
      deletedMode = false;
      await openFile(path, null, {fromPop: true}); $("content-tab").focus();
      message("복원했어요.");
    }
  } catch (error) {
    $("restore-error").textContent = error.message;
  } finally {
    restoring = false; $("restore-confirm").disabled = false; $("restore-cancel").disabled = false;
    $("restore-confirm").textContent = "복원하기"; $("restore-form").setAttribute("aria-busy", "false");
  }
}
function startEdit() {
  if (!file) return;
  editing = true; $("editor").value = file.content; showTab("raw"); $("editor").focus();
}
async function save() {
  if (!file || !editing || saving) return;
  saving = true; $("save").disabled = true;
  try {
    const result = await api("write", {}, {path: file.path, content: $("editor").value, version: file.version});
    renderDocument(result); showTab("raw"); message("저장 완료");
  } finally { saving = false; $("save").disabled = false; }
}
let ignoreEpoch = 0, ignoreSaving = false, ignoreWorkspace = "", ignoreVersion = "", ignoreOriginal = "";
async function loadIgnore(workspace) {
  const epoch = ++ignoreEpoch, form = $("ignore-form"), scope = $("ignore-scope"), editor = $("ignore-text");
  form.setAttribute("aria-busy", "true");
  scope.disabled = true; editor.disabled = true; $("ignore-save").disabled = true;
  $("ignore-error").textContent = "";
  try {
    const result = await api("ignore", {workspace});
    if (epoch !== ignoreEpoch) return;
    scope.replaceChildren(new Option("전역", ""), ...result.workspaces.map(name => new Option(name, name)));
    scope.value = ignoreWorkspace = workspace;
    editor.value = result.text;
    ignoreOriginal = editor.value;
    ignoreVersion = result.version;
    editor.disabled = false; $("ignore-save").disabled = false;
  } catch (error) {
    if (epoch === ignoreEpoch) {
      scope.value = ignoreWorkspace;
      $("ignore-error").textContent = error.message;
    }
  } finally {
    if (epoch === ignoreEpoch) {
      scope.disabled = false; form.setAttribute("aria-busy", "false");
    }
  }
}
async function openIgnore() {
  closeMenus(); closeSearch(false); closeThemeMenu();
  ignoreWorkspace = ""; ignoreVersion = ""; ignoreOriginal = "";
  $("ignore-text").value = "";
  $("ignore-dialog").showModal();
  await loadIgnore(workspaceAt(directory));
  if ($("ignore-dialog").open) $("ignore-scope").focus();
}
function closeIgnore() {
  if (ignoreSaving) return;
  ++ignoreEpoch;
  $("ignore-dialog").close();
  $("ignore-open").focus();
}
async function saveIgnore(event) {
  event.preventDefault();
  if (ignoreSaving || !ignoreVersion) return;
  const form = $("ignore-form"), scope = $("ignore-scope"), editor = $("ignore-text"), save = $("ignore-save");
  ignoreSaving = true;
  form.setAttribute("aria-busy", "true");
  scope.disabled = editor.disabled = save.disabled = $("ignore-cancel").disabled = true;
  $("ignore-error").textContent = "";
  try {
    const result = await api("ignore", {}, {workspace: ignoreWorkspace, text: editor.value, version: ignoreVersion});
    ignoreVersion = result.version;
    ignoreOriginal = editor.value;
  } catch (error) {
    $("ignore-error").textContent = error.message;
    return;
  } finally {
    ignoreSaving = false;
    scope.disabled = editor.disabled = save.disabled = $("ignore-cancel").disabled = false;
    form.setAttribute("aria-busy", "false");
  }
  closeIgnore();
  message("변경 이력 제외 설정을 저장했어요.");
}
function renderRelations(edges, listId, countId, incoming) {
  const list = $(listId); list.replaceChildren(); $(countId).textContent = edges.length + "개";
  for (const edge of edges) {
    const path = incoming ? edge.source : edge.resolution.path;
    const row = actionButton(pathName(path || edge.target), () => openFile(path, incoming ? null : edge.resolution.anchor), "system-row relation-row");
    row.prepend(icon("file-text"));
    if (!path || (!incoming && edge.resolution.status !== "resolved")) { row.disabled = true; const state = document.createElement("small"); state.className = "link-state"; state.textContent = "미연결"; row.append(state); }
    else row.append(icon("chevron-right"));
    const wrapper = document.createElement("div"); wrapper.className = "relation-entry"; wrapper.append(row);
    if (edge.context) { const context = document.createElement("pre"); context.className = "relation-context"; context.textContent = edge.context; wrapper.append(context); }
    list.append(wrapper);
  }
  if (!edges.length) empty(list, incoming ? "역링크 없음" : "연결 없음");
}
async function openHelp({fromPop = false, replace = false} = {}) {
  if (!(await allowLeave())) return;
  const epoch = ++helpEpoch; ++readEpoch; closeSearch(false); closeThemeMenu();
  if (!helpCatalog) {
    const [guides, help] = await Promise.all([api("guide"), api("help")]); helpCatalog = {guides: guides.topics, commands: help.commands};
  }
  if (epoch !== helpEpoch) return;
  const row = (label, action) => {
    const node = actionButton(label, action, "system-row"); node.prepend(icon("file-text")); node.append(icon("chevron-right"));
    const wrapper = document.createElement("div"); wrapper.setAttribute("role", "listitem"); wrapper.append(node); return wrapper;
  };
  $("guide-list").replaceChildren(...helpCatalog.guides.map(guide => row(guide.title, () => openGuide(guide.topic))));
  $("command-list").replaceChildren(...helpCatalog.commands.map(command => row(command + " -h", () => openCommand(command))));
  showView("help-view");
  if (!fromPop) address({view: "help", topic: null, command: null}, replace);
}
async function openGuide(topic, {fromPop = false} = {}) {
  if (!(await allowLeave())) return;
  const epoch = ++helpEpoch;
  const result = await api("guide", {topic}); if (epoch !== helpEpoch) return;
  closeSearch(false); $("guide-title").textContent = result.title; $("guide-category").textContent = "가이드";
  $("guide-content").classList.add("markdown"); $("guide-content").innerHTML = result.content_html;
  showView("guide-view");
  if (!fromPop) address({view: "guide", topic, command: null});
}
async function openCommand(command, {fromPop = false} = {}) {
  if (!(await allowLeave())) return;
  const epoch = ++helpEpoch;
  const result = await api("help", {command}); if (epoch !== helpEpoch) return;
  closeSearch(false); $("guide-title").textContent = result.command + " -h"; $("guide-category").textContent = "명령어";
  $("guide-content").classList.remove("markdown");
  const pre = document.createElement("pre"); pre.textContent = result.content; $("guide-content").replaceChildren(pre);
  showView("guide-view");
  if (!fromPop) address({view: "command", command, topic: null});
}
async function leaveHelp() {
  const url = new URL(location.href);
  if (url.searchParams.get("file")) await openFile(url.searchParams.get("file"), url.searchParams.get("anchor"));
  else if (taskWorkspace) await openTaskBoard(taskWorkspace);
  else await navigate(directory, {restoreScroll: true});
}
function closeSearch(restoreFocus = true) {
  if ($("search-panel").hidden) return;
  ++searchEpoch; clearTimeout(searchTimer); $("search-panel").hidden = true; document.body.classList.remove("search-open");
  if (restoreFocus && searchReturnFocus?.isConnected) searchReturnFocus.focus();
}
function openSearch() {
  searchReturnFocus = document.activeElement; $("search-panel").hidden = false; document.body.classList.add("search-open");
  $("query").value = ""; $("scope").value = directory ? "folder" : "all";
  $("search-results").replaceChildren(); $("search-count").textContent = ""; $("search-more").hidden = true;
  searchCursor = null; ++searchEpoch; $("query").focus();
}
async function runSearch(append = false) {
  const query = $("query").value.trim(), epoch = ++searchEpoch;
  if (!query) { $("search-results").replaceChildren(); $("search-count").textContent = ""; $("search-more").hidden = true; return; }
  $("search-results").setAttribute("aria-busy", "true");
  try {
    const result = await api("search", {query, path: $("scope").value === "folder" ? directory : "", limit: 20, cursor: append ? searchCursor : null});
    if (epoch !== searchEpoch || $("search-panel").hidden) return;
    if (!append) { $("search-results").replaceChildren(); searchCount = 0; }
    result.items.forEach(item => $("search-results").append(entryRow(item, true)));
    searchCount += result.items.length; searchCursor = result.next_cursor;
    $("search-more").hidden = searchCursor === null; $("search-count").textContent = searchCount + (searchCursor !== null ? "+" : "") + "개";
    if (!searchCount) empty($("search-results"), "검색 결과 없음");
  } finally { if (epoch === searchEpoch) $("search-results").setAttribute("aria-busy", "false"); }
}
function canCreateDocument(path) { return path === "shared" || path.startsWith("shared/") || /^workspaces\/[^/]+/.test(path); }
function workspaceAt(path) { return /^workspaces\/([^/]+)(?:\/|$)/.exec(path)?.[1] || ""; }
function taskRow(task, selected = false) {
  const row = actionButton("", () => openFile(task.path), "task-row" + (selected ? " task-selected" : ""));
  row.dataset.path = task.path;
  const title = document.createElement("span"); title.className = "task-title"; title.textContent = task.title;
  const meta = document.createElement("span"); meta.className = "task-meta";
  const priority = {high: "높음", normal: "보통", low: "낮음"}[task.priority];
  meta.textContent = priority + " · " + (task.execution === "auto" ? "자동 이어가기" : "직접 지정");
  row.append(title, meta); return row;
}
async function openTaskBoard(workspace, {fromPop = false} = {}) {
  if (!(await allowLeave())) return;
  const epoch = ++readEpoch; ++helpEpoch; ++listEpoch; ++historyEpoch;
  taskWorkspace = workspace; directory = "workspaces/" + workspace; deletedMode = false;
  closeSearch(false); showView("tasks-view");
  $("tasks-workspace").textContent = workspace; $("tasks-count").textContent = "";
  $("tasks-error").textContent = ""; $("tasks-board").replaceChildren(); $("tasks-next").replaceChildren(); $("tasks-diagnostics").replaceChildren();
  $("tasks-view").setAttribute("aria-busy", "true");
  if (!fromPop) address({path: directory, view: "tasks", file: null, anchor: null, topic: null, command: null, board: workspace});
  try {
    const board = await api("tasks", {workspace});
    if (epoch !== readEpoch) return;
    $("tasks-count").textContent = board.items.length + "개";
    for (const diagnostic of board.diagnostics) {
      const row = actionButton(diagnostic.message, () => openFile(diagnostic.path), "text-button task-diagnostic");
      $("tasks-diagnostics").append(row);
    }
    const heading = document.createElement("h2"); heading.textContent = "다음 작업";
    $("tasks-next").append(heading);
    if (board.next.task) $("tasks-next").append(taskRow(board.next.task, true));
    const reason = document.createElement("p"); reason.className = "task-reason"; reason.textContent = board.next.reason;
    $("tasks-next").append(reason);
    for (const [status, label] of Object.entries({doing: "진행 중", todo: "할 일", blocked: "막힘", review: "검토", done: "완료"})) {
      const items = board.items.filter(task => task.status === status);
      if (!items.length) continue;
      const section = document.createElement("section"); section.className = "task-group"; section.dataset.status = status;
      const title = document.createElement("h2"); title.textContent = label;
      const count = document.createElement("span"); count.className = "count"; count.textContent = items.length;
      title.append(count); section.append(title);
      for (const task of items) section.append(taskRow(task));
      $("tasks-board").append(section);
    }
    if (!board.items.length && !board.diagnostics.length) empty($("tasks-board"), "기록된 작업 없음");
  } catch (error) { if (epoch === readEpoch) $("tasks-error").textContent = error.message; }
  finally { if (epoch === readEpoch) $("tasks-view").setAttribute("aria-busy", "false"); }
}
function mutableFolder(path) { return path.startsWith("shared/") || /^workspaces\/[^/]+/.test(path); }
function updateActions() {
  $("browser-more").disabled = !directory;
  $("tasks-open").hidden = !workspaceAt(directory);
  $("tasks-open").disabled = deletedMode || !workspaceAt(directory);
  $("new-document").disabled = deletedMode || !canCreateDocument(directory);
  $("new-folder").disabled = deletedMode || !directory;
  $("delete-folder").disabled = deletedMode || !mutableFolder(directory);
  $("deleted-toggle").textContent = deletedMode ? "현재 문서 보기" : "삭제된 문서 보기";
  $("file-more").disabled = !file || Boolean(file.deleted);
}
function closeMenus(focus = false) {
  for (const name of ["browser", "file"]) {
    if (focus && !$(name + "-menu").hidden) $(name + "-more").focus();
    $(name + "-menu").hidden = true; $(name + "-more").setAttribute("aria-expanded", "false");
  }
}
function toggleMenu(name) {
  const menu = $(name + "-menu"), open = menu.hidden;
  closeMenus(); closeThemeMenu();
  if (!open) return;
  updateActions(); menu.hidden = false; $(name + "-more").setAttribute("aria-expanded", "true");
  menu.querySelector('[role="menuitem"]:not(:disabled)')?.focus();
}
function menuKeys(event) {
  const name = ["browser", "file"].find(name => !$(name + "-menu").hidden);
  if (!name) return false;
  const items = [...$(name + "-menu").querySelectorAll('[role="menuitem"]:not(:disabled)')];
  if (event.key === "Escape" || event.key === "Tab") {
    closeMenus(true); if (event.key === "Escape") event.preventDefault(); return event.key === "Escape";
  }
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return false;
  event.preventDefault();
  const current = items.indexOf(document.activeElement);
  const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1 : (current + (event.key === "ArrowDown" ? 1 : items.length - 1)) % items.length;
  items[next]?.focus(); return true;
}
async function newEntry(kind) {
  closeMenus();
  if (!directory || deletedMode || kind === "document" && !canCreateDocument(directory)) return;
  if (!(await allowLeave())) return;
  newKind = kind; newParent = kind === "task" ? "workspaces/" + taskWorkspace : directory;
  const folder = kind === "directory";
  $("new-title").textContent = kind === "task" ? "새 작업" : folder ? "새 폴더" : "새 문서";
  $("new-label").textContent = kind === "task" ? "작업 제목" : folder ? "폴더 이름" : "문서 이름";
  $("new-parent").textContent = newParent;
  $("new-path").value = kind === "task" ? "" : folder ? (directory === "workspaces" ? "새-워크스페이스" : "새 폴더") : "새 문서.md";
  $("new-error").textContent = ""; $("new-dialog").showModal(); $("new-path").focus();
  if (kind !== "task") $("new-path").setSelectionRange(0, $("new-path").value.length - (folder ? 0 : 3));
}
async function createEntry(event) {
  event.preventDefault();
  if (creating) return;
  let name = $("new-path").value.trim();
  if (!name || newKind !== "task" && (/[\/\\]/.test(name) || name.startsWith("."))) { $("new-error").textContent = newKind === "task" ? "작업 제목을 입력해 주세요." : "이름만 입력해 주세요."; return; }
  if (newKind === "document" && !/\.(md|markdown)$/.test(name)) name += ".md";
  const path = newParent + "/" + name;
  creating = true; $("new-submit").disabled = true; $("new-cancel").disabled = true; $("new-form").setAttribute("aria-busy", "true");
  try {
    const result = await api(newKind === "task" ? "task-create" : newKind === "directory" ? "mkdir" : "write", {}, newKind === "task" ? {workspace: workspaceAt(newParent), title: name} : newKind === "directory" ? {path} : {path, content: "", create: true});
    $("new-dialog").close(); deletedMode = false;
    if (newKind === "directory") {
      await navigate(result.path); $("browser-more").focus(); message("폴더를 만들었어요.");
      if (result.warning) $("browser-error").textContent = result.warning;
    } else {
      directory = pathParent(result.path); breadcrumbs(); loadList().catch(report);
      renderDocument(result); showView("file-view"); memoryAddress(result.path); startEdit();
    }
  } catch (error) { $("new-error").textContent = error.message; }
  finally { creating = false; $("new-submit").disabled = false; $("new-cancel").disabled = false; $("new-form").setAttribute("aria-busy", "false"); }
}
async function confirmDelete(path, kind) {
  closeMenus();
  if (!path || kind === "directory" && !mutableFolder(path)) return;
  if (!(await allowLeave())) return;
  deleteTarget = {path, kind}; deleteFocus = kind === "directory" ? $("browser-more") : $("file-more");
  $("delete-title").textContent = kind === "directory" ? "이 폴더를 삭제할까요?" : "이 문서를 삭제할까요?";
  $("delete-path").textContent = path;
  $("delete-description").textContent = kind === "directory" ? "폴더와 안의 모든 항목을 삭제해요. 문서는 이력에서 복원할 수 있어요." : "삭제 전 내용은 이력에 남아요.";
  $("delete-error").textContent = ""; $("delete-dialog").showModal(); $("delete-cancel").focus();
}
function closeDelete() {
  if (deleting) return;
  $("delete-dialog").close(); deleteTarget = null; deleteFocus?.focus();
}
async function deleteEntry(event) {
  event.preventDefault();
  if (deleting || !deleteTarget) return;
  const target = deleteTarget;
  deleting = true; $("delete-confirm").disabled = true; $("delete-cancel").disabled = true;
  $("delete-confirm").textContent = "삭제 중"; $("delete-form").setAttribute("aria-busy", "true"); $("delete-error").textContent = "";
  try {
    const result = await api("delete", {}, {path: target.path});
    deleting = false; closeDelete(); deletedMode = false;
    await navigate(pathParent(target.path)); $("browser-more").focus();
    if (result.warning) $("browser-error").textContent = result.warning;
    else message(target.kind === "directory" ? "폴더를 삭제했어요." : "문서를 삭제했어요.");
  } catch (error) { $("delete-error").textContent = error.message; }
  finally { deleting = false; $("delete-confirm").disabled = false; $("delete-cancel").disabled = false; $("delete-confirm").textContent = "삭제하기"; $("delete-form").setAttribute("aria-busy", "false"); }
}
function closeThemeMenu() { $("theme-menu").hidden = true; $("theme-toggle").setAttribute("aria-expanded", "false"); }
function setTheme(value) {
  const mode = ["system", "light", "dark"].includes(value) ? value : "system";
  document.documentElement.dataset.theme = mode;
  try { localStorage.setItem("ctm-theme", mode); } catch (_) {}
  $("theme-toggle").replaceChildren(icon(mode === "system" ? "monitor" : mode === "light" ? "sun" : "moon"));
  for (const button of document.querySelectorAll("[data-theme-choice]")) { const active = button.dataset.themeChoice === mode; button.classList.toggle("active", active); button.setAttribute("aria-pressed", String(active)); }
  closeThemeMenu();
}
async function restoreFromUrl() {
  if (!(await allowLeave())) { history.pushState({}, "", lastUrl); return; }
  closeSearch(false); closeThemeMenu();
  const url = new URL(location.href), view = url.searchParams.get("view");
  if (view === "help") return openHelp({fromPop: true});
  if (view === "guide") return url.searchParams.get("topic") ? openGuide(url.searchParams.get("topic"), {fromPop: true}) : openHelp({fromPop: true});
  if (view === "command") return openCommand(url.searchParams.get("command") || "ctm", {fromPop: true});
  if (view === "tasks") { await openTaskBoard(url.searchParams.get("board") || workspaceAt(url.searchParams.get("path") || ""), {fromPop: true}); lastUrl = location.href; return; }
  const path = url.searchParams.get("file");
  const parent = url.searchParams.get("path") || (path ? pathParent(path) : "");
  try { await navigate(parent, {fromPop: true}); }
  catch (error) {
    if (!path || error.code !== "not_found") throw error;
    deletedMode = true; await navigate(parent, {fromPop: true});
  }
  taskWorkspace = url.searchParams.get("board") || "";
  if (path) await openFile(path, url.searchParams.get("anchor"), {fromPop: true});
  lastUrl = location.href;
}
function bind(id, action) { $(id).addEventListener("click", () => Promise.resolve().then(action).catch(report)); }
bind("up", () => navigate(pathParent(directory)));
bind("more", () => loadList(true)); bind("new-document", () => newEntry("document")); bind("new-folder", () => newEntry("directory"));
bind("browser-more", () => toggleMenu("browser")); bind("file-more", () => toggleMenu("file"));
bind("tasks-open", async () => {
  await openTaskBoard(workspaceAt(directory));
  if (!$("tasks-view").hidden) $("tasks-back").focus();
});
bind("tasks-back", async () => {
  await navigate("workspaces/" + taskWorkspace);
  if (!$("browser-view").hidden) $("tasks-open").focus();
});
bind("tasks-new", () => newEntry("task"));
bind("deleted-toggle", async () => { closeMenus(); deletedMode = !deletedMode; await loadList(); $("browser-more").focus(); });
bind("delete-folder", () => confirmDelete(directory, "directory")); bind("delete-document", () => confirmDelete(file?.path, "file"));
bind("delete-cancel", closeDelete);
$("delete-form").addEventListener("submit", event => deleteEntry(event).catch(report));
$("delete-dialog").addEventListener("cancel", event => { event.preventDefault(); if (!deleting) closeDelete(); });
$("new-dialog").addEventListener("cancel", event => { if (creating) event.preventDefault(); });
bind("history-tab", () => selectTab("history")); bind("history-more", () => loadHistory(true));
bind("history-back", () => historyOverview()); bind("history-retry", () => loadHistory()); bind("history-restore", confirmRestore);
bind("restore-cancel", closeRestore);
$("restore-form").addEventListener("submit", event => restoreHistory(event).catch(report));
$("restore-dialog").addEventListener("cancel", event => { event.preventDefault(); if (!restoring) closeRestore(); });
$("history-diff-view").addEventListener("change", () => historyView(false)); $("history-source-view").addEventListener("change", () => historyView(true));
$("history-before").addEventListener("change", () => loadHistoryDetail().catch(report));
bind("back-file", () => taskWorkspace ? openTaskBoard(taskWorkspace) : navigate(directory, {restoreScroll: true}));
bind("content-tab", () => selectTab("content")); bind("raw-tab", () => selectTab("raw")); bind("links-tab", () => selectTab("links"));
bind("edit", startEdit); bind("save", save); bind("cancel-edit", async () => { if (await allowLeave()) showTab("raw"); });
bind("search-open", openSearch); bind("search-close", () => closeSearch()); bind("search-backdrop", () => closeSearch()); bind("search-more", () => runSearch(true));
bind("help-open", () => openHelp()); bind("help-back", leaveHelp); bind("guide-back", () => openHelp({replace: true}));
bind("ignore-open", openIgnore); bind("ignore-cancel", closeIgnore);
$("ignore-dialog").addEventListener("cancel", event => { event.preventDefault(); closeIgnore(); });
$("ignore-form").addEventListener("submit", event => saveIgnore(event).catch(report));
$("ignore-scope").addEventListener("change", () => {
  const scope = $("ignore-scope");
  if ($("ignore-text").value !== ignoreOriginal) {
    scope.value = ignoreWorkspace;
    $("ignore-error").textContent = "범위를 바꾸려면 편집한 규칙을 저장하거나 닫아 주세요.";
    return;
  }
  loadIgnore(scope.value).catch(report);
});
bind("new-cancel", () => { if (!creating) { $("new-dialog").close(); $(newKind === "task" ? "tasks-new" : "browser-more").focus(); } });
bind("refresh", async () => {
  if (!(await allowLeave())) return;
  if (!$("guide-view").hidden || !$("help-view").hidden) return restoreFromUrl();
  await api("refresh", {}, {});
  if (!$("tasks-view").hidden) return openTaskBoard(taskWorkspace, {fromPop: true});
  if (!$("file-view").hidden && file) {
    const previousTab = tab;
    await openFile(file.path, null, {fromPop: true});
    if (previousTab === "history" && !file.deleted) await selectTab("history");
  }
  else await loadList();
});
bind("theme-toggle", () => { $("theme-menu").hidden = !$("theme-menu").hidden; $("theme-toggle").setAttribute("aria-expanded", String(!$("theme-menu").hidden)); });
for (const button of document.querySelectorAll("[data-theme-choice]")) button.addEventListener("click", () => setTheme(button.dataset.themeChoice));
$("home").addEventListener("click", event => { if (event.ctrlKey || event.metaKey) return; event.preventDefault(); navigate("").catch(report); });
$("new-form").addEventListener("submit", createEntry);
$("editor").addEventListener("input", () => { $("draft-state").textContent = dirty() ? "수정 중" : ""; });
$("search-form").addEventListener("submit", event => { event.preventDefault(); clearTimeout(searchTimer); runSearch().catch(report); });
$("query").addEventListener("input", () => { clearTimeout(searchTimer); searchTimer = setTimeout(() => runSearch().catch(report), 220); });
$("scope").addEventListener("change", () => runSearch().catch(report));
$("content").addEventListener("click", event => {
  const link = event.target.closest("a[href]");
  if (!link || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  const url = new URL(link.href, location.href);
  if (url.origin !== location.origin || url.pathname !== "/") return;
  if (url.searchParams.has("file")) { event.preventDefault(); openFile(url.searchParams.get("file"), url.searchParams.get("anchor")).catch(report); }
  else if (url.searchParams.has("target")) {
    event.preventDefault();
    api("resolve", {path: url.searchParams.get("target"), from: url.searchParams.get("from")}).then(result => {
      if (result.status !== "resolved") throw new Error(result.status === "ambiguous" ? "이름 중복" : "문서 없음");
      return openFile(result.path, result.anchor);
    }).catch(report);
  }
});
document.addEventListener("pointerdown", event => { if (!event.target.closest(".actions-menu")) closeMenus(); if (!$("theme-menu").hidden && !$("theme-menu").contains(event.target) && !$("theme-toggle").contains(event.target)) closeThemeMenu(); });
document.addEventListener("keydown", event => {
  const key = event.key, input = ["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement?.tagName);
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "s" && editing) { event.preventDefault(); save().catch(report); return; }
  if ($("new-dialog").open || $("discard-dialog").open || $("restore-dialog").open || $("delete-dialog").open || $("ignore-dialog").open) return;
  if (menuKeys(event)) return;
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "k") { event.preventDefault(); openSearch(); return; }
  if (key === "Escape") {
    if (!$("search-panel").hidden) { closeSearch(); event.preventDefault(); }
    else if (!$("theme-menu").hidden) { closeThemeMenu(); $("theme-toggle").focus(); }
    return;
  }
  if (!$("search-panel").hidden) {
    if (key === "Tab") {
      const items = [...$("search-panel").querySelectorAll("button, input, select")].filter(node => !node.closest("[hidden]"));
      const first = items[0], last = items[items.length - 1];
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
    }
    return;
  }
  if (!input && key === "/") { event.preventDefault(); openSearch(); return; }
  if (!input && key === "Backspace") {
    event.preventDefault();
    if (!$("guide-view").hidden) $("guide-back").click();
    else if (!$("help-view").hidden) $("help-back").click();
    else if (!$("file-view").hidden) $("back-file").click();
    else if (directory) $("up").click();
  }
  if (document.activeElement?.closest("#file-tabs") && ["ArrowLeft", "ArrowRight"].includes(key)) {
    event.preventDefault(); const names = ["content", "raw", "history", "links"].filter(name => !$(name + "-tab").disabled), index = names.indexOf(tab);
    const next = names[(index + (key === "ArrowRight" ? 1 : names.length - 1)) % names.length];
    $(next + "-tab").click(); $(next + "-tab").focus();
  }
  if (!input && !$("browser-view").hidden && ["ArrowDown", "ArrowUp"].includes(key)) {
    const items = [...$("entries").querySelectorAll(".file-row")]; if (!items.length) return;
    const index = items.indexOf(document.activeElement), next = index < 0 ? 0 : Math.max(0, Math.min(items.length - 1, index + (key === "ArrowDown" ? 1 : -1)));
    event.preventDefault(); items[next].focus();
  }
});
window.addEventListener("beforeunload", event => { if (dirty()) { event.preventDefault(); event.returnValue = ""; } });
window.addEventListener("popstate", () => restoreFromUrl().catch(report));
setTheme(document.documentElement.dataset.theme || "system");
restoreFromUrl().catch(report);
