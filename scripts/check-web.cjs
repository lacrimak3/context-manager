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
  ctm("write", "--scope", "shared", "rules.md", "--type", "policy", "--title", "저장소 공통 규칙", "--description", "저장소 공통 배포 규칙", "--body", "모든 저장소는 main에서 배포한다.");
  ctm("write", "--scope", "emptyws", "note.md", "--type", "concept", "--title", "빈 워크스페이스 문서", "--description", "스펙과 작업이 없는 워크스페이스", "--body", "본문");
  ctm("spec", "add", "search-sort", "검색 정렬 개선", "--description", "동점 정렬 안정화 스펙", "--req", "동점 순서가 일정하다", "--decision", "경로 오름차순으로 동점 해소", "--question", "대소문자 구분 여부");
  ctm("task", "add", "검색 결과 정렬 수정", "--spec", "search-sort", "--covers", "R1", "--goal", "동점 순서가 일정해야 한다", "--done-when", "동점 테스트 통과", "--next", "internal/ctm/search.go 확인");
  ctm("task", "add", "아주 긴 제목의 작업으로 좁은 화면에서도 줄바꿈이 되는지 확인하기 위한 작업 문서", "--status", "doing", "--owner", "claude");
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
    assert.equal(await page.locator("#spaces .file-row").count(), 3);
    assert.equal(await page.locator("#attention-badge").isVisible(), false);
    const spacesTopBefore = await page.locator("#spaces").evaluate(el => el.getBoundingClientRect().top);
    assert.match(await page.locator("#spaces").innerText(), /지식 2 · 스펙 1 · 작업 2/);
    await shot("overview");
    ctm("write", "--scope", "demo", "expired.md", "--type", "concept", "--title", "만료 문서", "--description", "만료 알림 테스트", "--stale-after", "2020-01-01", "--body", "만료됨");
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("#attention-badge").innerText(), "1");
    assert.equal(await page.locator("#spaces").evaluate(el => el.getBoundingClientRect().top), spacesTopBefore);
    await page.locator("#attention-open").click();
    await page.locator("#attention-list").getByText("만료 문서", {exact: false}).waitFor();
    await page.locator("#home").click();
    await page.locator("#spaces .file-row").first().waitFor();
    ctm("rm", "--scope", "demo", "expired.md");
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("#attention-badge").isVisible(), false);
    assert.equal(await page.locator("#spaces").evaluate(el => el.getBoundingClientRect().top), spacesTopBefore);

    await page.locator("#spaces").getByRole("button", {name: /공용/}).click();
    await page.locator("#space-list").getByText("저장소 공통 규칙", {exact: true}).waitFor();
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["지식"]);
    await page.locator("#space-back").click();
    await page.locator("#spaces .file-row").first().waitFor();

    await page.locator("#spaces").getByRole("button", {name: /emptyws/}).click();
    await page.locator("#space-list").getByText("빈 워크스페이스 문서", {exact: true}).waitFor();
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["지식", "스펙", "작업"]);
    await page.getByRole("tab", {name: "스펙", exact: true}).click();
    await page.locator("#space-list").getByText("스펙 없음", {exact: true}).waitFor();
    await page.getByRole("tab", {name: "작업", exact: true}).click();
    await page.locator("#space-list").getByText("작업 없음", {exact: true}).waitFor();
    await page.locator("#space-back").click();
    await page.locator("#spaces .file-row").first().waitFor();

    await page.locator("#spaces").getByRole("button", {name: /demo/}).click();
    await page.locator("#space-list").getByText("배포 절차", {exact: true}).waitFor();
    assert.equal(await page.locator("#space-list .mark").count(), 0);
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["지식", "스펙", "작업"]);
    assert.equal(await page.locator("#space-list .file-row").count(), 2);
    await page.getByRole("tab", {name: "스펙", exact: true}).click();
    await page.locator("#space-list").getByText("검색 정렬 개선", {exact: true}).waitFor();
    await page.locator("#space-list").getByRole("button", {name: /검색 정렬 개선/}).click();
    await page.locator("#doc-content .markdown").waitFor();
    assert.match(await page.locator("#doc-content .meta").innerText(), /미확인/);
    const specBodyTop = await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top);
    await button("확인 표시").click();
    await page.locator("#doc-content .meta").getByText("사람 확인", {exact: false}).waitFor();
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), specBodyTop);
    await page.locator("#doc-content .graph-box").getByRole("button", {name: /검색 결과 정렬 수정/}).click();
    await page.locator("#doc-content .meta").getByText("search-sort", {exact: false}).waitFor();
    await page.locator("#doc-back").click();
    await page.locator("#space-list").getByText("진행 중 · 보통 · @claude", {exact: true}).waitFor();
    await page.getByRole("tab", {name: "지식", exact: true}).click();
    await page.locator("#space-list").getByRole("button", {name: /Staging DB 초기화/}).click();
    await page.locator("#doc-content .markdown").waitFor();
    assert.match(await page.locator("#doc-content .meta").innerText(), /미확인/);
    const bodyTopBefore = await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top);
    await button("확인 표시").click();
    await page.locator("#doc-content .meta").getByText("사람 확인", {exact: false}).waitFor();
    assert.equal(await page.locator("#doc-content .markdown").evaluate(el => el.getBoundingClientRect().top), bodyTopBefore);
    await shot("doc-verified");

    await page.locator("#doc-content .graph-box").getByRole("button", {name: /배포 절차/}).click();
    await page.locator("#doc-title").getByText("배포 절차", {exact: true}).waitFor();
    await page.locator("#doc-content .graph-box").getByText("역링크", {exact: true}).waitFor();

    await page.getByRole("tab", {name: "원문", exact: true}).click();
    await button("편집").click();
    const orig = await page.locator("#doc-editor").inputValue();
    await page.locator("#doc-editor").fill(orig + "\neditsentinel\n");
    await button("저장").click();
    await page.locator("#doc-editor").waitFor({state: "hidden"});
    await page.locator("#doc-content").getByText("editsentinel", {exact: false}).waitFor();

    await page.keyboard.press("Control+k");
    await page.locator("#query").fill("editsentinel");
    await page.locator("#search-results .file-row").first().waitFor();
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("#search-panel").isVisible(), false);

    await page.locator("#attention-open").click();
    await page.locator("#history-list .file-row").first().waitFor();
    await page.locator("#history-list .file-row").first().click();
    await page.locator("#change-diff .diff-added").first().waitFor();
    assert.match(await page.locator("#change-diff").innerText(), /editsentinel/);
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
    await page.locator("#help-list").getByRole("button", {name: /ctm spec/}).click();
    await page.locator("#help-subcommands").getByRole("button", {name: /ctm spec add/}).click();
    await page.locator("#help-text").getByText("R1", {exact: false}).waitFor();
    await page.locator("#help-back").click();
    await page.locator("#help-title").getByText("ctm spec", {exact: true}).waitFor();

    await page.goto(base + "/?view=space&id=demo");
    await page.locator("#space-more").click();
    await page.locator("#space-menu").getByRole("menuitem", {name: "ctm start 보기", exact: true}).click();
    await page.locator("#help-command").getByText("ctm start --scope demo", {exact: true}).waitFor();
    await page.locator("#help-text").getByText("검색 정렬 개선", {exact: false}).waitFor();
    await page.locator("#help-back").click();
    await page.locator("#space-title").getByText("demo", {exact: true}).waitFor();

    await page.goto(base);
    await button("테마").click();
    await button("다크 테마").click();
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("html").getAttribute("data-theme"), "dark");
    for (const width of [390, 320]) {
      await page.setViewportSize({width, height: 780});
      for (const query of [{}, {view: "space", id: "demo", tab: "concepts"}, {view: "space", id: "demo", tab: "specs"}, {view: "space", id: "demo", tab: "tasks"}, {view: "doc", path: "knowledge/workspaces/demo/deploy.md"}, {view: "doc", path: "specs/demo/search-sort/spec.md"}, {view: "attention"}, {view: "skills"}, {view: "help"}, {view: "help", command: "start-preview", scope: "demo"}]) {
        await page.goto(base + "/?" + new URLSearchParams(query));
        await page.waitForLoadState("networkidle");
        await fits(width + "px " + (query.view || "overview"));
      }
    }
    assert.deepEqual(errors, []);
    console.log("Browser checks passed.");
  } finally {
    await browser.close();
    server.kill();
    if (!process.env.CTM_KEEP) fs.rmSync(root, {recursive: true, force: true});
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
