const {chromium} = require("playwright");
const {execFileSync, spawn} = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const assert = require("node:assert/strict");

const bin = path.resolve(process.env.CTM_BIN || "./ctm");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "ctm-web-check-"));
const home = path.join(root, "home"), agents = path.join(root, "agents"), claude = path.join(root, "claude");
const env = {...process.env, CTM_HOME: home, CTM_SCOPE: "demo", CTM_SKILL_TARGETS: agents + path.delimiter + claude};
const ctm = (...args) => execFileSync(bin, args, {env, encoding: "utf8"}).trim();
const git = (dir, ...args) => execFileSync("git", ["-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", ...args], {encoding: "utf8"});
const file = rel => path.join(home, rel);
const skill = (name, description) => `---\nname: ${name}\ndescription: ${description}\n---\n\n본문\n`;
const shots = process.env.CTM_SHOTS;

function seed() {
  ctm("start");
  ctm("write", "--scope", "demo", "deploy.md", "--type", "runbook", "--title", "배포 절차", "--description", "배포 절차의 예외. 배포가 시작되지 않을 때 읽는다.", "--source", "docs/deploy.md", "--tag", "ops", "--body", "# 배포\n\n태그를 달면 배포가 시작된다. [공용 규칙](../../shared/rules.md)");
  ctm("verify", "--scope", "demo", "deploy.md", "--by", "human:tester", "--reason", "직접 확인");
  ctm("write", "--scope", "demo", "staging.md", "--type", "concept", "--title", "Staging DB 초기화", "--description", "staging DB 초기화 시각. 데이터가 사라졌을 때 읽는다.", "--source", "사용자 발언", "--body", "staging DB는 매일 03:00에 초기화된다. 관련: [배포 절차](./deploy.md)");
  ctm("write", "--scope", "demo", "draft-guide.md", "--type", "concept", "--title", "초안 운영 문서", "--description", "작성 중인 초안 문서", "--status", "draft", "--body", "초안 본문");
  ctm("write", "--scope", "demo", "legacy.md", "--type", "concept", "--title", "구버전 배포 문서", "--description", "폐기된 배포 가이드", "--body", "구버전 본문");
  ctm("deprecate", "--scope", "demo", "legacy.md", "--superseded-by", "deploy.md", "--reason", "신규 문서로 대체");
  ctm("write", "--scope", "shared", "rules.md", "--type", "policy", "--title", "저장소 공통 규칙", "--description", "저장소 공통 배포 규칙", "--body", "모든 저장소는 main에서 배포한다.");
  ctm("write", "--scope", "emptyws", "note.md", "--type", "concept", "--title", "빈 워크스페이스 문서", "--description", "스펙과 작업이 없는 워크스페이스", "--body", "본문");
  ctm("task", "add", "--scope", "solo", "단독 전용 작업", "--id", "solo-only", "--done-when", "단독 검증");
  ctm("spec", "add", "search-sort", "검색 정렬 개선", "--description", "동점 정렬 안정화 스펙", "--req", "동점 순서가 일정하다", "--req", "후속 정렬 검증", "--decision", "경로 오름차순으로 동점 해소", "--question", "대소문자 구분 여부");
  ctm("spec", "add", "legacy-spec", "폐기된 스펙", "--description", "더 이상 쓰지 않는 스펙", "--req", "구버전 요구");
  ctm("spec", "update", "legacy-spec", "--status", "deprecated");
  ctm("spec", "add", "done-spec", "완료된 스펙", "--description", "완료 상태 조회 테스트");
  ctm("verify", "--scope", "demo", "specs/demo/done-spec/spec.md", "--by", "human:tester", "--reason", "완료 테스트 승인");
  ctm("task", "add", "완료 스펙 하위 작업", "--id", "done-spec-task", "--spec", "done-spec", "--done-when", "하위 검증 완료");
  ctm("task", "check", "done-spec-task", "1");
  ctm("task", "done", "done-spec-task", "--summary", "하위 완료");
  ctm("spec", "done", "done-spec");
  ctm("task", "add", "검색 결과 정렬 수정", "--id", "sort-fix", "--spec", "search-sort", "--covers", "R1", "--goal", "동점 순서가 일정해야 한다", "--done-when", "동점 테스트 통과", "--next", "internal/ctm/search.go 확인");
  ctm("task", "add", "정렬 후속 검증", "--id", "sort-verify", "--spec", "search-sort", "--covers", "R2", "--depends-on", "sort-fix", "--done-when", "회귀 테스트 통과");
  ctm("task", "add", "사전 준비 완료 작업", "--id", "sort-prep", "--spec", "search-sort", "--done-when", "준비 완료");
  ctm("task", "check", "sort-prep", "1");
  ctm("task", "done", "sort-prep", "--summary", "준비 마침");
  ctm("task", "add", "폐기 스펙 연결 작업", "--id", "legacy-task", "--spec", "legacy-spec", "--covers", "R1");
  fs.writeFileSync(file("tasks/demo/ghost-task.md"), "---\ntype: task\ntitle: 누락 스펙 작업\nstatus: todo\nx-id: ghost-task\nx-priority: normal\nx-spec: ghost-spec\n---\n\n# 누락 스펙 작업\n");
  fs.writeFileSync(file("specs/demo/search-sort/aux.md"), "---\ntype: design\ntitle: 보조 설계\n---\n\n보조 본문\n");
  ctm("task", "add", "아주 긴 제목의 작업으로 좁은 화면에서도 줄바꿈이 되는지 확인하기 위한 작업 문서", "--id", "long-standalone", "--status", "doing", "--owner", "claude", "--done-when", "줄바꿈 확인", "--done-when", "두 번째 조건");
  ctm("task", "check", "long-standalone", "1");
  const origin = path.join(root, "origin");
  fs.mkdirSync(path.join(origin, "skills/engineering/tdd/references"), {recursive: true});
  fs.writeFileSync(path.join(origin, "skills/engineering/tdd/SKILL.md"), skill("tdd", "테스트를 먼저 작성한다. 기능을 구현하거나 버그를 고칠 때 사용한다."));
  fs.writeFileSync(path.join(origin, "skills/engineering/tdd/references/아주-긴-이름의-참고-문서로-좁은-화면에서-줄바꿈을-확인한다.md"), "# 참고\n\nreferencesentinel\n");
  git(origin, "init", "-q", "-b", "main"); git(origin, "add", "-A"); git(origin, "commit", "-q", "-m", "first");
  fs.mkdirSync(path.join(agents, "tdd"), {recursive: true});
  fs.writeFileSync(path.join(agents, "tdd/SKILL.md"), "예전에 복사해 둔 스킬\n");
  return {origin};
}

(async () => {
  const {origin} = seed();
  const port = 17000 + Math.floor(Math.random() * 2000), base = "http://127.0.0.1:" + port;
  const server = spawn(bin, ["web", "--port", String(port)], {env, stdio: ["ignore", "pipe", "inherit"]});
  await new Promise((resolve, reject) => { server.stdout.once("data", resolve); server.once("exit", () => reject(new Error("server stopped"))); });
  const browser = await chromium.launch({headless: true, executablePath: process.env.CTM_CHROMIUM || undefined});
  const page = await browser.newPage({viewport: {width: 1280, height: 900}});
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  const fits = async label => assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, label + " overflows");
  const shot = async name => { if (shots) { fs.mkdirSync(shots, {recursive: true}); await page.screenshot({path: path.join(shots, name + ".png")}); } };
  const button = name => page.getByRole("button", {name, exact: true});
  try {
    await page.goto(base);
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("#spaces .file-row").count(), 4);
    assert.equal(await page.locator("#attention-badge").innerText(), "4");
    const spacesTopBefore = await page.locator("#spaces").evaluate(el => el.getBoundingClientRect().top);
    assert.match(await page.locator("#spaces").innerText(), /지식 3 · 스펙 1 · 작업 5/);
    await shot("overview");
    ctm("write", "--scope", "demo", "expired.md", "--type", "concept", "--title", "만료 문서", "--description", "만료 알림 테스트", "--stale-after", "2020-01-01", "--body", "만료됨");
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("#attention-badge").innerText(), "5");
    assert.equal(await page.locator("#spaces").evaluate(el => el.getBoundingClientRect().top), spacesTopBefore);
    await page.locator("#attention-open").click();
    await page.locator("#attention-list").getByText("만료 문서", {exact: false}).waitFor();
    assert.match(await page.locator("#attention-list").innerText(), /unverified/);
    assert.match(await page.locator("#attention-list").innerText(), /stale/);
    await page.locator("#home").click();
    await page.locator("#spaces .file-row").first().waitFor();
    ctm("rm", "--scope", "demo", "expired.md");
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("#attention-badge").innerText(), "4");
    assert.equal(await page.locator("#spaces").evaluate(el => el.getBoundingClientRect().top), spacesTopBefore);

    await page.locator("#spaces").getByRole("button", {name: /공용/}).click();
    await page.locator("#space-list").getByText("저장소 공통 규칙", {exact: true}).waitFor();
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["지식"]);
    await page.locator("#space-back").click();
    await page.locator("#spaces .file-row").first().waitFor();

    await page.locator("#spaces").getByRole("button", {name: /emptyws/}).click();
    await page.locator("#space-list").getByText("빈 워크스페이스 문서", {exact: true}).waitFor();
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["지식", "스펙", "작업"]);
    await page.locator("#space-filters").getByRole("button", {name: "deprecated", exact: true}).click();
    await page.locator("#space-list").getByText("deprecated 지식 없음", {exact: true}).waitFor();
    await page.getByRole("tab", {name: "스펙", exact: true}).click();
    await page.locator("#space-list").getByText("스펙 없음", {exact: true}).waitFor();
    await page.getByRole("tab", {name: "작업", exact: true}).click();
    await page.locator("#space-list").getByText("작업 없음", {exact: true}).waitFor();
    await page.locator("#space-back").click();
    await page.locator("#spaces .file-row").first().waitFor();

    await page.locator("#spaces").getByRole("button", {name: /solo/}).click();
    await page.getByRole("tab", {name: "작업", exact: true}).click();
    await page.locator("#space-list").getByText("단독 전용 작업", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .task-group-head").count(), 0);
    await page.locator("#space-back").click();
    await page.locator("#spaces .file-row").first().waitFor();

    await page.locator("#spaces").getByRole("button", {name: /demo/}).click();
    await page.locator("#space-list").getByText("배포 절차", {exact: true}).waitFor();
    assert.deepEqual(await page.locator("#space-filters .filter-chip").allInnerTexts(), ["open", "active", "draft", "deprecated", "all"]);
    assert.deepEqual(await page.locator("#space-list .mark").allInnerTexts(), ["draft", "unverified"]);
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["지식", "스펙", "작업"]);
    assert.equal(await page.locator("#space-list .file-row").count(), 4);
    await page.locator("#space-filters").getByRole("button", {name: "draft", exact: true}).click();
    await page.locator("#space-list").getByText("초안 운영 문서", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .file-row").count(), 1);
    assert.match(page.url(), /status=draft/);
    await page.locator("#space-list").getByRole("button", {name: /초안 운영 문서/}).click();
    await page.waitForFunction(() => document.querySelector("#doc-status-select")?.value === "draft");
    assert.deepEqual(await page.locator("#doc-status-select option").allInnerTexts(), ["draft", "active", "deprecated"]);
    await page.locator("#doc-status-select").selectOption("active");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "active" && !document.activeElement.disabled);
    assert.equal(await page.locator("#attention-badge").innerText(), "5");
    await page.locator("#doc-status-select").selectOption("draft");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "draft" && !document.activeElement.disabled);
    assert.equal(await page.locator("#attention-badge").innerText(), "4");
    await page.goBack();
    await page.locator("#space-list").getByText("초안 운영 문서", {exact: true}).waitFor();
    assert.match(page.url(), /status=draft/);
    await page.locator("#space-filters").getByRole("button", {name: "active", exact: true}).click();
    await page.locator("#space-list").getByText("배포 절차", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .file-row").count(), 3);
    assert.match(page.url(), /status=active/);
    await page.locator("#space-filters").getByRole("button", {name: "all", exact: true}).click();
    await page.locator("#space-list").getByText("구버전 배포 문서", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .file-row").count(), 5);
    await page.locator("#space-filters").getByRole("button", {name: "deprecated", exact: true}).click();
    await page.locator("#space-list").getByText("구버전 배포 문서", {exact: true}).waitFor();
    assert.match(page.url(), /status=deprecated/);
    await page.locator("#space-list").getByRole("button", {name: /구버전 배포 문서/}).click();
    await page.waitForFunction(() => document.querySelector("#doc-status-select")?.value === "deprecated");
    await page.goBack();
    await page.locator("#space-list").getByText("구버전 배포 문서", {exact: true}).waitFor();
    assert.match(page.url(), /status=deprecated/);
    await page.locator("#space-filters").getByRole("button", {name: "open", exact: true}).click();
    await page.locator("#space-list").getByText("배포 절차", {exact: true}).waitFor();

    await page.getByRole("tab", {name: "스펙", exact: true}).click();
    await page.locator("#space-list").getByText("검색 정렬 개선", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .slug-id").first().innerText(), "search-sort");
    assert.equal(await page.locator("#space-list .file-row").count(), 1);
    await page.locator("#space-filters").getByRole("button", {name: "deprecated", exact: true}).click();
    await page.locator("#space-list").getByText("폐기된 스펙", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .slug-id").first().innerText(), "legacy-spec");
    await page.locator("#space-list").getByRole("button", {name: /폐기된 스펙/}).click();
    await page.locator("#doc-content .slug-id").getByText("legacy-spec", {exact: true}).waitFor();
    await page.locator("#doc-back").click();
    await page.locator("#space-list").getByText("폐기된 스펙", {exact: true}).waitFor();
    assert.match(page.url(), /status=deprecated/);
    await page.locator("#space-filters").getByRole("button", {name: "done", exact: true}).click();
    await page.locator("#space-list").getByText("완료된 스펙", {exact: true}).waitFor();
    await page.locator("#space-filters").getByRole("button", {name: "open", exact: true}).click();
    await page.locator("#space-list").getByText("검색 정렬 개선", {exact: true}).waitFor();
    await page.locator("#space-list").getByRole("button", {name: /검색 정렬 개선/}).click();
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-content .slug-id").innerText(), "search-sort");
    assert.match(await page.locator("#doc-content .meta").innerText(), /unverified/);
    const specBodyTop = await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top);
    await button("확인 표시").click();
    await page.locator("#doc-content .meta").getByText("human-reviewed", {exact: false}).waitFor();
    assert.equal(await page.locator("#doc-verify").innerText(), "확인 해제");
    assert.equal(await page.locator("#attention-badge").innerText(), "3");
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), specBodyTop);
    await page.locator("#doc-status-select").selectOption("active");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "active" && !document.activeElement.disabled);
    assert.match(await page.locator("#doc-content .meta").innerText(), /human-reviewed/);
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), specBodyTop);
    await page.locator("#doc-status-select").selectOption("deprecated");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "deprecated" && !document.activeElement.disabled);
    assert.match(await page.locator("#doc-content .meta").innerText(), /human-reviewed/);
    await button("확인 해제").click();
    assert.equal(await page.locator("#confirm-description").innerText(), "unverified 상태로 전환됨");
    await page.locator("#confirm-dialog").getByRole("button", {name: "취소", exact: true}).click();
    await page.locator("#doc-status-select").selectOption("active");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "active" && !document.activeElement.disabled);
    await button("확인 해제").click();
    assert.equal(await page.locator("#confirm-description").innerText(), "unverified 상태로 전환되고 확인 목록에 표시됨");
    await page.locator("#confirm-dialog").getByRole("button", {name: "취소", exact: true}).click();
    assert.match(await page.locator("#doc-content .meta").innerText(), /human-reviewed/);
    await button("확인 해제").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "확인 해제", exact: true}).click();
    await page.locator("#doc-content .meta").getByText("unverified", {exact: false}).waitFor();
    assert.equal(await page.locator("#attention-badge").innerText(), "4");
    await button("확인 표시").click();
    await page.locator("#doc-content .meta").getByText("human-reviewed", {exact: false}).waitFor();
    assert.equal(await page.locator("#attention-badge").innerText(), "3");
    await page.locator("#doc-content .graph-box").getByRole("button", {name: /검색 결과 정렬 수정/}).click();
    await page.locator("#doc-content .meta").getByText("search-sort", {exact: false}).waitFor();
    await page.locator("#doc-back").click();
    await page.locator("#space-list .task-group-head").first().waitFor();
    const taskListText = await page.locator("#space-list").innerText();
    assert.match(taskListText, /검색 정렬 개선/);
    assert.match(taskListText, /search-sort/);
    assert.match(taskListText, /1\/3/);
    assert.match(taskListText, /폐기된 스펙/);
    assert.match(taskListText, /ghost-spec/);
    assert.match(taskListText, /단독 작업/);
    assert.match(taskListText, /선행 대기: sort-fix/);
    assert.match(taskListText, /@claude/);
    assert.match(taskListText, /R2/);
    await page.locator("#space-list .task-group-link").first().click();
    await page.locator("#doc-title").getByText("검색 정렬 개선", {exact: true}).waitFor();
    await page.goBack();
    await page.locator("#space-list .task-group-head").first().waitFor();
    await page.locator("#space-filters").getByRole("button", {name: "blocked", exact: true}).click();
    await page.locator("#space-list").getByText("정렬 후속 검증", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .task-row").count(), 1);
    await page.locator("#space-filters").getByRole("button", {name: "done", exact: true}).click();
    await page.locator("#space-list").getByText("사전 준비 완료 작업", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .task-row").count(), 2);
    await page.locator("#space-filters").getByRole("button", {name: "waiting", exact: true}).click();
    await page.locator("#space-list").getByText("waiting 작업 없음", {exact: true}).waitFor();
    await page.locator("#space-filters").getByRole("button", {name: "open", exact: true}).click();
    await page.locator("#space-list .task-group-head").first().waitFor();
    await page.getByRole("tab", {name: "지식", exact: true}).click();
    await page.locator("#space-list").getByRole("button", {name: /Staging DB 초기화/}).click();
    await page.locator("#doc-content .markdown").waitFor();
    assert.match(await page.locator("#doc-content .meta").innerText(), /unverified/);
    const bodyTopBefore = await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top);
    await button("확인 표시").click();
    await page.locator("#doc-content .meta").getByText("human-reviewed", {exact: false}).waitFor();
    assert.equal(await page.locator("#attention-badge").innerText(), "2");
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), bodyTopBefore);
    await page.locator("#doc-status-select").selectOption("deprecated");
    await page.locator("#field-dialog").getByRole("button", {name: "취소", exact: true}).click();
    assert.equal(await page.locator("#doc-status-select").inputValue(), "active");
    await page.locator("#doc-status-select").selectOption("deprecated");
    await page.locator("#field-dialog").getByRole("button", {name: "deprecated로 전환", exact: true}).click();
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "deprecated" && !document.activeElement.disabled);
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), bodyTopBefore);
    await page.locator("#doc-status-select").selectOption("active");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "active" && !document.activeElement.disabled);
    assert.match(await page.locator("#doc-content .meta").innerText(), /human-reviewed/);
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), bodyTopBefore);
    await shot("doc-verified");

    await page.locator("#doc-content .graph-box").getByRole("button", {name: /배포 절차/}).click();
    await page.locator("#doc-title").getByText("배포 절차", {exact: true}).waitFor();
    await page.locator("#doc-content .graph-box").getByText("역링크", {exact: true}).waitFor();

    await page.getByRole("tab", {name: "원문", exact: true}).click();
    await page.locator("#doc-raw").waitFor({state: "visible"});
    assert.equal(await page.locator("#doc-editor").count(), 0);
    await page.locator("#doc-more").click();
    await page.locator("#doc-menu").getByRole("menuitem", {name: "편집", exact: true}).click();
    await page.locator("#doc-edit-form").waitFor({state: "visible"});
    assert.equal(await page.locator("#doc-verify-actions").isVisible(), false);
    assert.equal(await page.locator("#edit-verify").isChecked(), true);
    assert.equal(await page.locator("#edit-source-list .source-row").count(), 1);
    await page.locator("#edit-source-input").fill("docs/extra.md");
    await page.locator("#edit-source-add").click();
    assert.equal(await page.locator("#edit-source-list .source-row").count(), 2);
    const origBody = await page.locator("#edit-body").inputValue();
    await page.locator("#edit-body").fill(origBody + "\n\neditsentinel");
    await page.getByRole("tab", {name: "원문", exact: true}).click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "계속 편집", exact: true}).click();
    assert.equal(await page.locator("#doc-edit-form").isVisible(), true);
    ctm("write", "--scope", "demo", "deploy.md", "--description", "동시 수정된 배포 설명");
    await page.locator("#edit-verify").uncheck();
    await button("저장").click();
    await page.locator("#doc-edit-form").waitFor({state: "hidden"});
    await page.locator("#doc-content").getByText("editsentinel", {exact: false}).waitFor();
    assert.match(await page.locator("#doc-content .meta").innerText(), /동시 수정된 배포 설명/);
    assert.match(await page.locator("#doc-content .meta").innerText(), /docs\/extra\.md/);
    assert.match(await page.locator("#doc-content .meta").innerText(), /demoted/);

    await page.locator("#doc-more").click();
    await page.locator("#doc-menu").getByRole("menuitem", {name: "편집", exact: true}).click();
    await page.locator("#doc-edit-form").waitFor({state: "visible"});
    assert.equal(await page.locator("#edit-verify").isChecked(), false);
    await page.locator("#edit-body").fill("# 배포\n\n웹 충돌 본문\n\neditsentinel");
    ctm("write", "--scope", "demo", "deploy.md", "--body", "# 배포\n\nCLI 충돌 본문\n\neditsentinel");
    await button("저장").click();
    await page.locator("#doc-conflict").waitFor({state: "visible"});
    assert.match(await page.locator("#doc-conflict").innerText(), /충돌 항목/);
    await page.locator("#doc-reload-latest").click();
    await page.locator("#doc-edit-form").waitFor({state: "hidden"});
    assert.equal(await page.locator("#confirm-dialog").isVisible(), false);
    await page.locator("#doc-content").getByText("CLI 충돌 본문", {exact: false}).waitFor();

    await page.goto(base + "/?view=doc&path=knowledge/log.md");
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-more-wrap").isVisible(), true);
    await page.locator("#doc-more").click();
    assert.equal(await page.locator("#doc-edit").isDisabled(), true);
    assert.equal(await page.locator("#doc-edit-reason").isVisible(), true);
    assert.equal(await page.locator("#doc-delete").isVisible(), false);
    await page.keyboard.press("Escape");

    await page.goto(base + "/?view=doc&path=specs/demo/search-sort/aux.md");
    await page.locator("#doc-content .markdown").waitFor();
    await page.locator("#doc-more").click();
    assert.equal(await page.locator("#doc-edit").isDisabled(), true);
    assert.equal(await page.locator("#doc-edit-reason").isVisible(), true);
    assert.equal(await page.locator("#doc-delete").isVisible(), true);
    await page.keyboard.press("Escape");

    await page.goto(base + "/?view=doc&path=specs/demo/search-sort/spec.md");
    await page.locator("#doc-content .markdown").waitFor();
    await page.locator("#doc-more").click();
    await page.locator("#doc-menu").getByRole("menuitem", {name: "편집", exact: true}).click();
    await page.locator("#doc-edit-form").waitFor({state: "visible"});
    assert.equal(await page.locator("#edit-verify").isChecked(), true);
    await page.locator("#edit-description").fill("구조화 편집된 스펙 설명");
    await button("저장").click();
    await page.locator("#doc-edit-form").waitFor({state: "hidden"});
    assert.match(await page.locator("#doc-content .meta").innerText(), /구조화 편집된 스펙 설명/);
    assert.match(await page.locator("#doc-content .meta").innerText(), /human-reviewed/);

    await page.goto(base + "/?view=doc&path=tasks/demo/long-standalone.md");
    await page.locator("#doc-content .markdown").waitFor();
    await page.locator("#doc-more").click();
    await page.locator("#doc-menu").getByRole("menuitem", {name: "편집", exact: true}).click();
    await page.locator("#doc-edit-form").waitFor({state: "visible"});
    const doneWhenVal = await page.locator("#edit-done-when").inputValue();
    assert.match(doneWhenVal, /\[x\] 줄바꿈 확인/);
    assert.match(doneWhenVal, /\[ \] 두 번째 조건/);
    await page.locator("#edit-done-when").fill(doneWhenVal + "\n세 번째 조건");
    await page.locator("#edit-next").fill("다음 작업 확인");
    await button("저장").click();
    await page.locator("#doc-edit-form").waitFor({state: "hidden"});
    assert.match(await page.locator("#doc-content .meta").innerText(), /1\/3/);
    await page.locator("#doc-content").getByText("다음 작업 확인", {exact: false}).waitFor();

    await page.goto(base + "/?view=doc&path=specs/demo/search-sort/spec.md");
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-done").isVisible(), true);
    await page.locator("#doc-done").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "완료", exact: true}).click();
    await page.locator("#confirm-items li").first().waitFor({state: "visible"});
    assert.ok((await page.locator("#confirm-items li").count()) >= 2);
    await page.locator("#confirm-dialog").getByRole("button", {name: "취소", exact: true}).click();
    assert.equal(await page.locator("#doc-status-select").inputValue(), "active");

    await page.goto(base + "/?view=doc&path=tasks/demo/sort-verify.md");
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-status-select").inputValue(), "todo");
    assert.equal(await page.locator("#doc-content .meta .status-blocked").innerText(), "blocked");

    await page.goto(base + "/?view=doc&path=specs/demo/done-spec/spec.md");
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-status-select").inputValue(), "done");
    assert.equal(await page.locator('#doc-status-select option[value="done"]').evaluate(el => el.disabled), true);
    assert.equal(await page.locator("#doc-done").isVisible(), false);
    await page.locator("#doc-status-select").selectOption("active");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "active" && !document.activeElement.disabled);
    assert.equal(await page.locator("#doc-done").isVisible(), true);
    await page.locator("#doc-done").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "완료", exact: true}).click();
    await page.waitForFunction(() => document.querySelector("#doc-status-select")?.value === "done");
    assert.equal(await page.locator("#doc-done").isVisible(), false);

    await page.goto(base + "/?view=doc&path=tasks/demo/done-spec-task.md");
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-status-select").inputValue(), "done");
    assert.equal(await page.locator('#doc-status-select option[value="done"]').evaluate(el => el.disabled), true);
    assert.equal(await page.locator("#doc-done").isVisible(), false);
    assert.equal(await page.locator(".task-check-input").first().isDisabled(), true);
    await page.locator("#doc-status-select").selectOption("doing");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "doing" && !document.activeElement.disabled);
    assert.equal(await page.locator(".task-check-input").first().isDisabled(), false);
    assert.equal(await page.locator("#doc-done").isVisible(), true);
    await page.goto(base + "/?view=doc&path=specs/demo/done-spec/spec.md");
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-status-select").inputValue(), "active");
    assert.match(await page.locator("#doc-content .meta").innerText(), /human-reviewed/);

    await page.goto(base + "/?view=doc&path=tasks/demo/done-spec-task.md");
    await page.locator("#doc-content .markdown").waitFor();
    const taskBodyTop = await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top);
    await page.locator(".task-check-input").first().uncheck();
    await page.locator("#doc-content .meta").getByText("0/1", {exact: true}).waitFor();
    assert.equal(await page.locator(".task-check-input").first().isChecked(), false);
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), taskBodyTop);
    await page.locator("#doc-done").click();
    await page.locator("#field-dialog").getByRole("button", {name: "완료", exact: true}).click();
    await page.locator("#field-items li").first().waitFor({state: "visible"});
    assert.match(await page.locator("#field-items").innerText(), /하위 검증 완료/);
    await page.locator("#field-dialog").getByRole("button", {name: "취소", exact: true}).click();

    await page.locator("#doc-status-select").selectOption("deprecated");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "deprecated" && !document.activeElement.disabled);
    assert.equal(await page.locator("#doc-done").isVisible(), false);
    assert.equal(await page.locator(".task-check-input").first().isDisabled(), true);
    await page.goto(base + "/?view=space&id=demo&tab=tasks");
    await page.locator("#space-filters .filter-chip").first().waitFor();
    assert.deepEqual(await page.locator("#space-filters .filter-chip").allInnerTexts(), ["open", "doing", "review", "todo", "blocked", "waiting", "done", "deprecated", "all"]);
    assert.equal(await page.locator("#space-list").getByText("완료 스펙 하위 작업", {exact: true}).count(), 0);
    await page.locator("#space-filters").getByRole("button", {name: "deprecated", exact: true}).click();
    await page.locator("#space-list").getByText("완료 스펙 하위 작업", {exact: true}).waitFor();
    await page.locator("#space-list").getByText("완료 스펙 하위 작업", {exact: true}).click();
    await page.locator("#doc-content .markdown").waitFor();
    await page.locator("#doc-status-select").selectOption("doing");
    await page.waitForFunction(() => document.activeElement?.id === "doc-status-select" && document.activeElement.value === "doing" && !document.activeElement.disabled);
    assert.equal(await page.locator("#doc-done").isVisible(), true);
    assert.equal(await page.locator(".task-check-input").first().isDisabled(), false);

    await page.locator(".task-check-input").first().check();
    await page.locator("#doc-content .meta").getByText("1/1", {exact: true}).waitFor();
    assert.equal(await page.locator(".task-check-input").first().isChecked(), true);
    await page.locator("#doc-done").click();
    await page.locator("#field-input").fill("웹 완료 검증");
    await page.locator("#field-dialog").getByRole("button", {name: "완료", exact: true}).click();
    await page.waitForFunction(() => document.querySelector("#doc-status-select")?.value === "done");
    assert.equal(await page.locator(".task-check-input").first().isDisabled(), true);
    await page.locator("#doc-content").getByText("웹 완료 검증", {exact: false}).waitFor();

    await page.goto(base + "/?view=doc&path=tasks/demo/long-standalone.md");
    await page.locator("#doc-content .markdown").waitFor();

    await page.goto(base + "/?view=doc&path=knowledge/workspaces/demo/deploy.md");
    await page.locator("#doc-content .markdown").waitFor();

    await page.keyboard.press("Control+k");
    await page.locator("#query").fill("editsentinel");
    await page.locator("#search-results .file-row").first().waitFor();
    assert.match(await page.locator("#search-target").innerText(), /전체 · 지식/);
    await page.locator("#query").fill("검색 정렬 개선");
    await page.locator("#search-expand-layers").waitFor();
    assert.match(await page.locator("#search-results").innerText(), /결과 없음/);
    await page.locator("#search-expand-layers").click();
    await page.locator("#search-results .file-row").first().waitFor();
    assert.match(await page.locator("#query").inputValue(), /include:specs,tasks/);
    const searchResultsTop = await page.locator("#search-results").evaluate(el => el.getBoundingClientRect().top);
    await page.locator("#search-filter-toggle").click();
    await page.locator("#search-filter-popover").waitFor({state: "visible"});
    assert.equal(await page.locator("#search-results").evaluate(el => el.getBoundingClientRect().top), searchResultsTop);
    assert.equal(await page.locator("#sf-specs").isChecked(), true);
    assert.equal(await page.locator("#sf-tasks").isChecked(), true);
    await page.locator("#sf-reset").click();
    await page.locator("#sf-close").click();
    await page.locator("#query").fill('scope:demo #ops "03:00"');
    await page.locator("#search-results").getByText("결과 없음").waitFor();
    await page.locator("#search-filter-toggle").click();
    await page.locator("#search-filter-popover").waitFor({state: "visible"});
    assert.equal(await page.locator("#sf-scope").inputValue(), "demo");
    assert.equal(await page.locator("#sf-tag").inputValue(), "ops");
    await page.locator("#sf-specs").check();
    assert.match(await page.locator("#query").inputValue(), /"03:00"/);
    assert.match(await page.locator("#query").inputValue(), /include:specs/);
    await page.locator("#sf-status").selectOption("all");
    assert.match(await page.locator("#query").inputValue(), /include:specs,deprecated/);
    await page.keyboard.press("Escape");
    await page.locator("#search-filter-popover").waitFor({state: "hidden"});
    assert.equal(await page.locator("#search-panel").isVisible(), true);
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("#search-panel").isVisible(), false);

    await page.goto(base + "/?view=space&id=demo");
    await page.locator("#space-list").getByText("배포 절차", {exact: true}).waitFor();
    await page.locator("#search-open").click();
    await page.locator("#search-panel").waitFor({state: "visible"});
    assert.match(await page.locator("#search-target").innerText(), /demo · 지식/);
    await page.locator("#query").press("Enter");
    await page.locator("#search-results .file-row").first().waitFor();
    await page.locator("#query").fill("include:tasks status:blocked");
    await page.locator("#search-results").getByText("정렬 후속 검증", {exact: true}).waitFor();
    await page.locator("#search-filter-toggle").click();
    await page.locator("#search-filter-popover").waitFor({state: "visible"});
    assert.equal(await page.locator("#sf-tasks").isChecked(), true);
    assert.equal(await page.locator("#sf-status").inputValue(), "blocked");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("#search-panel").isVisible(), false);

    await page.locator("#attention-open").click();
    await page.locator("#history-list .file-row").first().waitFor();
    await page.locator("#history-list .file-row").first().click();
    await page.locator("#change-diff .diff-added").first().waitFor();
    assert.match(await page.locator("#change-diff").innerText(), /웹 완료 검증/);
    await button("이 변경 되돌리기").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "되돌리기", exact: true}).click();
    await page.locator("#attention-view").waitFor();

    const entry = name => page.locator("#skills-list").getByRole("button", {name: new RegExp("^" + name)});
    await button("스킬").click();
    await entry("내 스킬").waitFor();
    await button("묶음 받기").click();
    await page.locator("#add-url").fill(origin);
    await button("받기").click();
    await page.locator("#add-dialog").waitFor({state: "hidden"});
    assert.match(await entry("origin").innerText(), /스킬 1개 · 켜짐 0개/);
    await entry("origin").click();
    await entry("skills").click();
    await entry("engineering").click();
    await entry("tdd").click();
    const use = page.getByRole("switch", {name: "tdd 사용", exact: true});
    await use.waitFor();
    await use.click();
    await button("옮기고 켜기").click();
    await page.locator('#skill-switch[aria-checked="true"]').waitFor();
    assert.equal(fs.lstatSync(path.join(agents, "tdd")).isSymbolicLink(), true);

    await button("도움말").click();
    await page.locator("#help-list .file-row").first().waitFor();
    await page.locator("#help-list").getByRole("button", {name: /진입 방법/}).click();
    await page.locator("#help-text").getByText("AGENTS.md", {exact: false}).waitFor();
    await page.locator("#help-back").click();
    await page.locator("#help-list").getByRole("button", {name: /스펙 작성 기준/}).click();
    await page.locator("#help-command").getByText("ctm spec guide", {exact: true}).waitFor();
    await page.locator("#help-text").getByText("저장 전 체크리스트", {exact: false}).waitFor();
    await page.locator("#help-back").click();
    await page.locator("#help-list").getByRole("button", {name: /작업 작성 기준/}).click();
    await page.locator("#help-command").getByText("ctm task guide", {exact: true}).waitFor();
    await page.locator("#help-text").getByText("분할 전 점검", {exact: false}).waitFor();
    await page.locator("#help-back").click();
    await page.locator("#help-list").getByRole("button", {name: /ctm spec/}).click();
    await page.locator("#help-subcommands").getByRole("button", {name: /ctm spec add/}).click();
    await page.locator("#help-text").getByText("R1", {exact: false}).waitFor();
    await page.locator("#help-back").click();
    await page.locator("#help-title").getByText("ctm spec", {exact: true}).waitFor();

    await page.goto(base + "/?view=space&id=demo");
    await page.locator("#space-more").click();
    await page.locator("#space-menu").getByRole("menuitem", {name: "ctm start 보기", exact: true}).click();
    await page.locator("#help-command").getByText("ctm start --scope demo", {exact: true}).waitFor();
    await page.locator("#help-text").getByText("ctm -h", {exact: false}).waitFor();
    assert.equal((await page.locator("#help-text").innerText()).includes("검색 정렬 개선"), false);
    await page.locator("#help-back").click();
    await page.locator("#space-title").getByText("demo", {exact: true}).waitFor();

    await page.goto(base + "/?view=space&id=demo&tab=tasks");
    await page.locator("#space-list .status-blocked").first().waitFor();
    await page.emulateMedia({colorScheme: "dark"});
    assert.equal(await page.locator("#space-list .status-blocked").first().evaluate(el => getComputedStyle(el).color), "rgb(255, 184, 108)");
    await page.emulateMedia({colorScheme: "light"});

    await page.goto(base);
    await button("테마").click();
    await button("다크 테마").click();
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("html").getAttribute("data-theme"), "dark");
    for (const width of [390, 320]) {
      await page.setViewportSize({width, height: 780});
      for (const query of [{}, {view: "space", id: "demo", tab: "concepts"}, {view: "space", id: "demo", tab: "concepts", status: "draft"}, {view: "space", id: "demo", tab: "concepts", status: "deprecated"}, {view: "space", id: "demo", tab: "specs"}, {view: "space", id: "demo", tab: "specs", status: "all"}, {view: "space", id: "demo", tab: "tasks"}, {view: "space", id: "demo", tab: "tasks", status: "all"}, {view: "doc", path: "knowledge/workspaces/demo/deploy.md"}, {view: "doc", path: "knowledge/workspaces/demo/draft-guide.md"}, {view: "doc", path: "knowledge/workspaces/demo/legacy.md"}, {view: "doc", path: "specs/demo/search-sort/spec.md"}, {view: "doc", path: "tasks/demo/sort-verify.md"}, {view: "doc", path: "tasks/demo/long-standalone.md"}, {view: "attention"}, {view: "skills"}, {view: "help"}, {view: "help", command: "spec-guide"}, {view: "help", command: "task-guide"}, {view: "help", command: "start-preview", scope: "demo"}]) {
        await page.goto(base + "/?" + new URLSearchParams(query));
        await page.waitForLoadState("networkidle");
        await fits(width + "px " + (query.view || "overview"));
      }
      await page.goto(base + "/?view=space&id=demo");
      await page.waitForLoadState("networkidle");
      await page.locator("#search-open").click();
      await page.locator("#search-panel").waitFor({state: "visible"});
      await fits(width + "px search-panel");
      await page.locator("#search-filter-toggle").click();
      await page.locator("#search-filter-popover").waitFor({state: "visible"});
      await fits(width + "px search-filter-popover");
      const popBox = await page.locator("#search-filter-popover").boundingBox();
      assert.ok(popBox && popBox.x >= 0 && popBox.x + popBox.width <= width + 1, width + "px search popover clipped");
      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");
      await page.goto(base + "/?view=doc&path=knowledge/workspaces/demo/deploy.md");
      await page.locator("#doc-content .markdown").waitFor();
      await page.locator("#doc-more").click();
      await page.locator("#doc-menu").getByRole("menuitem", {name: "편집", exact: true}).click();
      await page.locator("#doc-edit-form").waitFor({state: "visible"});
      await fits(width + "px doc-edit-knowledge");
      await page.locator("#doc-cancel").click();
      await page.goto(base + "/?view=doc&path=tasks/demo/long-standalone.md");
      await page.locator("#doc-content .markdown").waitFor();
      await page.locator("#doc-more").click();
      await page.locator("#doc-menu").getByRole("menuitem", {name: "편집", exact: true}).click();
      await page.locator("#doc-edit-form").waitFor({state: "visible"});
      await fits(width + "px doc-edit-task");
      await page.locator("#doc-cancel").click();
    }
    await page.setViewportSize({width: 1280, height: 900});
    ctm("write", "--scope", "demo", "link-hub.md", "--type", "concept", "--title", "링크 허브", "--description", "절대 및 상대 링크 검증", "--body", [
      "[워크스페이스절대](/workspaces/demo/deploy.md)",
      "[공용절대](/shared/rules.md)",
      "[지식전체](/knowledge/workspaces/demo/deploy.md)",
      "[스펙절대](/specs/demo/search-sort/spec.md#요구사항)",
      "[상대링크](./deploy.md)",
    ].join("\n\n"));
    for (const checkLink of [
      {label: "워크스페이스절대", wantPath: "knowledge/workspaces/demo/deploy.md", wantTitle: "배포 절차"},
      {label: "공용절대", wantPath: "knowledge/shared/rules.md", wantTitle: "저장소 공통 규칙"},
      {label: "지식전체", wantPath: "knowledge/workspaces/demo/deploy.md", wantTitle: "배포 절차"},
      {label: "스펙절대", wantPath: "specs/demo/search-sort/spec.md", wantTitle: "검색 정렬 개선"},
      {label: "상대링크", wantPath: "knowledge/workspaces/demo/deploy.md", wantTitle: "배포 절차"},
    ]) {
      await page.goto(base + "/?view=doc&path=knowledge/workspaces/demo/link-hub.md");
      await page.locator("#doc-content .markdown").waitFor();
      await page.locator("#doc-content .markdown").getByRole("link", {name: checkLink.label, exact: true}).click();
      await page.locator("#doc-title").getByText(checkLink.wantTitle, {exact: true}).waitFor();
      assert.equal(new URL(page.url()).searchParams.get("path"), checkLink.wantPath);
    }
    ctm("write", "--scope", "demo", "start.md", "--type", "concept", "--title", "세션 진입", "--body", "웹 진입 핵심 규칙");
    ctm("write", "--scope", "demo", "arch/auth.md", "--type", "decision", "--title", "인증 설계", "--body", "세션 쿠키 인증");
    await page.goto(base);
    await page.locator("#open-index").click();
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(new URL(page.url()).searchParams.get("path"), "knowledge/index.md");
    await page.locator("#doc-content .markdown").getByRole("link", {name: "demo", exact: true}).click();
    await page.locator("#doc-content .markdown").getByRole("link", {name: "arch", exact: true}).waitFor();
    assert.equal(new URL(page.url()).searchParams.get("path"), "knowledge/workspaces/demo/index.md");

    await page.goto(base + "/?view=space&id=demo");
    await page.locator("#space-list").getByRole("button", {name: /arch/}).waitFor();
    assert.match(await page.locator("#space-list").getByRole("button", {name: /arch/}).innerText(), /문서 1/);
    await page.locator("#space-list").getByRole("button", {name: /arch/}).click();
    await page.locator("#space-list").getByText("인증 설계", {exact: true}).waitFor();
    assert.equal(new URL(page.url()).searchParams.get("dir"), "arch");
    await page.reload();
    await page.locator("#space-list").getByText("인증 설계", {exact: true}).waitFor();
    assert.equal(new URL(page.url()).searchParams.get("dir"), "arch");
    await page.locator("#space-back").click();
    await page.locator("#space-list").getByText("세션 진입", {exact: true}).waitFor();
    assert.equal(new URL(page.url()).searchParams.get("dir"), null);
    await page.locator("#space-more").click();
    await page.locator("#space-menu").getByRole("menuitem", {name: "ctm start 보기", exact: true}).click();
    await page.locator("#help-text").getByText("웹 진입 핵심 규칙", {exact: false}).waitFor();

    ctm("write", "--scope", "demo", "mermaid-doc.md", "--type", "concept", "--title", "Mermaid 검증", "--description", "Mermaid 렌더링과 오류 폴백 검증", "--body", [
      "```mermaid",
      "graph TD",
      "  Start[시작] --> End[완료]",
      "```",
      "",
      "```mermaid",
      "graph TD",
      "  Broken -->",
      "```",
    ].join("\n"));
    await page.goto(base + "/?view=doc&path=knowledge/workspaces/demo/mermaid-doc.md");
    await page.locator("#doc-content .mermaid-diagram svg").first().waitFor({timeout: 15000});
    await page.locator("#doc-content .mermaid-diagram.mermaid-error").waitFor({timeout: 15000});
    assert.match(await page.locator("#doc-content .mermaid-diagram.mermaid-error code").innerText(), /Broken -->/);
    assert.equal(await page.locator("body > [id^='dctm-mermaid-']").count(), 0);
    const svgIdBefore = await page.locator("#doc-content .mermaid-diagram svg").first().getAttribute("id");
    const nextChoice = (await page.evaluate(() => document.documentElement.dataset.theme)) === "dark" ? "light" : "dark";
    await page.locator("#theme-toggle").click();
    await page.locator(`#theme-menu [data-theme-choice='${nextChoice}']`).click();
    await page.waitForFunction(
      prevId => {
        const svg = document.querySelector("#doc-content .mermaid-diagram svg");
        return !!svg && svg.id !== prevId;
      },
      svgIdBefore,
      {timeout: 15000}
    );
    await fits("mermaid doc");

    assert.deepEqual(errors, []);
    console.log("Browser checks passed.");
  } finally {
    await browser.close();
    server.kill();
    if (!process.env.CTM_KEEP) fs.rmSync(root, {recursive: true, force: true});
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
