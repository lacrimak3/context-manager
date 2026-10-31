"use strict";
const $ = id => document.getElementById(id);
const SVG_NS = "http://www.w3.org/2000/svg";
const ICONS = {
  plus: ["M12 5v14", "M5 12h14"],
  book: ["M4 3h6a3 3 0 0 1 3 3v15a4 4 0 0 0-4-2H4z", "M13 6a3 3 0 0 1 3-3h5v16h-4a4 4 0 0 0-4 2"],
  edit: ["m16 3 5 5-12 12-6 1 1-6z", "m14 5 5 5"],
  search: ["m21 21-4.35-4.35", "M19 11a8 8 0 1 1-16 0 8 8 0 0 1 16 0"],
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
  if (!response.ok) throw new Error(result.error?.message || "요청 실패");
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
  address({path: directory, file: path, anchor, view: null, topic: null, command: null}, replace);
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
  if (!search && !folder) { const size = document.createElement("span"); size.className = "item-trailing"; size.textContent = formatSize(item.size_bytes); button.append(size); }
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
  $("up").disabled = !directory; $("folder-title").textContent = displayName(directory);
  requestAnimationFrame(() => { nav.scrollLeft = nav.scrollWidth; });
}
async function loadList(append = false) {
  const epoch = ++listEpoch, path = directory;
  $("entries").setAttribute("aria-busy", "true");
  try {
    const result = await api("list", {path, limit: 40, cursor: append ? cursor : null});
    if (epoch !== listEpoch || directory !== path) return;
    if (!append) { $("entries").replaceChildren(); listCount = 0; }
    result.items.forEach(item => $("entries").append(entryRow(item)));
    listCount += result.items.length; cursor = result.next_cursor;
    $("list-count").textContent = listCount + (cursor !== null ? "+" : "") + "개";
    $("more").hidden = cursor === null;
    if (!listCount) empty($("entries"), "문서 없음");
  } finally { if (epoch === listEpoch) $("entries").setAttribute("aria-busy", "false"); }
}
async function navigate(path, {fromPop = false, restoreScroll = false} = {}) {
  if (!(await allowLeave())) return;
  ++readEpoch; ++helpEpoch; directory = path; cursor = null;
  closeSearch(false); showView("browser-view"); breadcrumbs();
  if (!fromPop) memoryAddress();
  await loadList();
  if (restoreScroll) requestAnimationFrame(() => window.scrollTo(0, browserScroll));
}
function renderDocument(result) {
  file = result; editing = false;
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
  const result = await api("read", {path});
  if (epoch !== readEpoch) return;
  if (!$("browser-view").hidden) browserScroll = window.scrollY;
  const parent = pathParent(result.path);
  if (directory !== parent) { directory = parent; breadcrumbs(); loadList().catch(report); }
  closeSearch(false); renderDocument(result); showView("file-view");
  if (!fromPop) memoryAddress(file.path, anchor);
  if (anchor) requestAnimationFrame(() => document.getElementById(anchor)?.scrollIntoView({block: "start"}));
}
function showTab(value) {
  tab = value;
  for (const name of ["content", "raw", "links"]) {
    const button = $(name + "-tab"), selected = value === name;
    button.classList.toggle("selected", selected); button.setAttribute("aria-selected", String(selected)); button.tabIndex = selected ? 0 : -1;
  }
  $("content").hidden = value !== "content"; $("raw-content").hidden = value !== "raw"; $("relations").hidden = value !== "links";
  $("raw-actions").hidden = value !== "raw";
  $("raw-text").hidden = editing; $("editor").hidden = !editing; $("edit").hidden = editing;
  $("cancel-edit").hidden = !editing; $("save").hidden = !editing;
  $("draft-state").textContent = dirty() ? "수정 중" : "";
}
async function selectTab(value) { if (editing && !(await allowLeave())) return; showTab(value); }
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
async function newDocument() {
  if (!(await allowLeave())) return;
  const parent = directory === "shared" || directory.startsWith("shared/") || /^workspaces\/[^/]+/.test(directory) ? directory : "shared";
  $("new-path").value = parent + "/새 문서.md"; $("new-error").textContent = ""; $("new-dialog").showModal();
  $("new-path").focus(); $("new-path").setSelectionRange(parent.length + 1, $("new-path").value.length - 3);
}
async function createDocument(event) {
  event.preventDefault();
  let path = $("new-path").value.trim();
  if (!path || path.endsWith("/")) { $("new-error").textContent = "이름 필요"; return; }
  if (!/\.(md|markdown)$/.test(path)) path += ".md";
  $("new-submit").disabled = true;
  try {
    const result = await api("write", {}, {path, content: "", create: true});
    $("new-dialog").close(); directory = pathParent(result.path); breadcrumbs(); loadList().catch(report);
    renderDocument(result); showView("file-view"); memoryAddress(result.path); startEdit();
  } catch (error) { $("new-error").textContent = error.message; }
  finally { $("new-submit").disabled = false; }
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
  if (view === "guide") return openGuide(url.searchParams.get("topic") || "usage", {fromPop: true});
  if (view === "command") return openCommand(url.searchParams.get("command") || "ctm", {fromPop: true});
  const path = url.searchParams.get("file");
  await navigate(url.searchParams.get("path") || (path ? pathParent(path) : ""), {fromPop: true});
  if (path) await openFile(path, url.searchParams.get("anchor"), {fromPop: true});
  lastUrl = location.href;
}
function bind(id, action) { $(id).addEventListener("click", () => Promise.resolve().then(action).catch(report)); }
bind("up", () => navigate(pathParent(directory)));
bind("more", () => loadList(true)); bind("new-document", newDocument);
bind("back-file", () => navigate(directory, {restoreScroll: true}));
bind("content-tab", () => selectTab("content")); bind("raw-tab", () => selectTab("raw")); bind("links-tab", () => selectTab("links"));
bind("edit", startEdit); bind("save", save); bind("cancel-edit", async () => { if (await allowLeave()) showTab("raw"); });
bind("search-open", openSearch); bind("search-close", () => closeSearch()); bind("search-backdrop", () => closeSearch()); bind("search-more", () => runSearch(true));
bind("help-open", () => openHelp()); bind("help-back", leaveHelp); bind("guide-back", () => openHelp({replace: true}));
bind("new-cancel", () => $("new-dialog").close());
bind("refresh", async () => {
  if (!(await allowLeave())) return;
  if (!$("guide-view").hidden || !$("help-view").hidden) return restoreFromUrl();
  await api("refresh", {}, {});
  if (!$("file-view").hidden && file) await openFile(file.path, null, {fromPop: true});
  else await loadList();
});
bind("theme-toggle", () => { $("theme-menu").hidden = !$("theme-menu").hidden; $("theme-toggle").setAttribute("aria-expanded", String(!$("theme-menu").hidden)); });
for (const button of document.querySelectorAll("[data-theme-choice]")) button.addEventListener("click", () => setTheme(button.dataset.themeChoice));
$("home").addEventListener("click", event => { if (event.ctrlKey || event.metaKey) return; event.preventDefault(); navigate("").catch(report); });
$("new-form").addEventListener("submit", createDocument);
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
document.addEventListener("pointerdown", event => { if (!$("theme-menu").hidden && !$("theme-menu").contains(event.target) && !$("theme-toggle").contains(event.target)) closeThemeMenu(); });
document.addEventListener("keydown", event => {
  const key = event.key, input = ["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement?.tagName);
  if ((event.ctrlKey || event.metaKey) && key.toLowerCase() === "s" && editing) { event.preventDefault(); save().catch(report); return; }
  if ($("new-dialog").open || $("discard-dialog").open) return;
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
    event.preventDefault(); const names = ["content", "raw", "links"], index = names.indexOf(tab);
    const next = names[(index + (key === "ArrowRight" ? 1 : 2)) % 3];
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
