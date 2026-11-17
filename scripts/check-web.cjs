// Browser check of the viewer against an isolated home.
//   go build -o ctm ./cmd/ctm
//   NODE_PATH="$HOME/.local/lib/node_modules" CTM_BIN=./ctm node scripts/check-web.cjs
// Set CTM_CHROMIUM to use an existing Chromium, and CTM_SHOTS to keep screenshots.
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
const note = (description, body) => `---\ndescription: ${description}\nsource: 테스트\nverified: 2026-11-15\n---\n${body}\n`;
const skill = (name, description) => `---\nname: ${name}\ndescription: ${description}\n---\n\n본문\n`;
const shots = process.env.CTM_SHOTS;

function seed() {
  ctm("start");
  const first = ctm("memo", "--source", "사용자 발언", "staging DB는 매일 03:00에 초기화된다.");
  const second = ctm("memo", "--source", "docs/deploy.md", "배포는 태그로 시작한다.");
  ctm("memo", "--scope", "shared", "--source", "회의", "모든 저장소는 main에서 배포한다.");
  ctm("task", "add", "검색 결과 정렬 수정", "--goal", "동점 순서가 일정해야 한다", "--next", "정렬 함수를 확인한다");
  ctm("task", "add", "아주 긴 제목의 작업으로 좁은 화면에서도 줄바꿈이 되는지 확인하기 위한 작업 문서", "--status", "doing", "--owner", "claude");
  fs.writeFileSync(file("workspaces/demo/notes/배포.md"), note("배포 절차의 예외. 배포가 시작되지 않을 때 읽는다.", "# 배포\n\n태그를 달면 배포가 시작된다."));
  fs.writeFileSync(file("shared/notes/규칙.md"), note("저장소 공통 규칙", "main에서 배포한다."));
  // A person approves the starting notes; the test has no terminal, so it commits directly.
  git(home, "add", "-A"); git(home, "commit", "-q", "-m", "seed");
  ctm("tidy", "start");
  fs.writeFileSync(file("workspaces/demo/notes/staging-데이터베이스-초기화-시각과-주의할-점.md"), note("staging DB 초기화 시각. staging 데이터가 사라졌을 때 읽는다.", "staging DB는 매일 03:00에 초기화된다."));
  ctm("tidy", "resolve", first, "--as", "promoted", "--note", "notes/staging-데이터베이스-초기화-시각과-주의할-점.md");
  ctm("tidy", "resolve", second, "--as", "dropped", "--reason", "docs/deploy.md에 이미 있음");
  fs.writeFileSync(file("workspaces/demo/notes/배포.md"), note("배포 절차의 예외. 배포가 시작되지 않을 때 읽는다.", "# 배포\n\n태그를 달면 배포가 시작된다. websentinel"));
  ctm("tidy", "finish");
  const origin = path.join(root, "origin");
  fs.mkdirSync(path.join(origin, "skills/engineering/tdd/references"), {recursive: true});
  fs.writeFileSync(path.join(origin, "skills/engineering/tdd/SKILL.md"), skill("tdd", "테스트를 먼저 작성한다. 기능을 구현하거나 버그를 고칠 때 사용한다."));
  fs.writeFileSync(path.join(origin, "skills/engineering/tdd/references/아주-긴-이름의-참고-문서로-좁은-화면에서-줄바꿈을-확인한다.md"), "# 참고\n\nreferencesentinel\n");
  git(origin, "init", "-q", "-b", "main"); git(origin, "add", "-A"); git(origin, "commit", "-q", "-m", "first");
  fs.mkdirSync(path.join(agents, "tdd"), {recursive: true});
  fs.writeFileSync(path.join(agents, "tdd/SKILL.md"), "예전에 복사해 둔 스킬\n");
  return {origin, first};
}

(async () => {
  const {origin, first} = seed();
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
    // Overview: the pending review is the first thing a person sees.
    await page.goto(base);
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("#spaces .file-row").count(), 2);
    assert.match(await page.locator("#review-banner").innerText(), /검토를 기다리는 변경 4건/);
    assert.equal(await page.locator("#review-badge").innerText(), "4");
    assert.match(await page.locator("#spaces").innerText(), /노트 1 · 작업 2 · 메모 2/);
    await shot("overview");

    // Workspace lists show approved state only.
    await page.locator("#spaces").getByRole("button", {name: /demo/}).click();
    await page.locator("#space-list").getByText("변경 대기", {exact: true}).waitFor();
    assert.equal(await page.getByRole("tab", {name: "노트", exact: true}).getAttribute("aria-selected"), "true");
    assert.deepEqual(await page.getByRole("tab").allInnerTexts(), ["노트", "작업", "메모"]);
    assert.match(await page.locator("#space-state").innerText(), /정리 결과 검토 대기/);
    assert.equal(await page.locator("#space-list .file-row").count(), 1);
    await page.getByRole("tab", {name: "작업", exact: true}).click();
    await page.locator("#space-list").getByText("진행 중 · 보통 · @claude", {exact: true}).waitFor();
    await page.getByRole("tab", {name: "메모", exact: true}).click();
    await page.locator("#space-list").getByText("근거: 사용자 발언", {exact: false}).waitFor();
    assert.equal(await page.locator("#space-list .file-row").count(), 2);
    await page.goto(base + "/?" + new URLSearchParams({view: "space", id: "shared", tab: "tasks"}));
    await page.locator('#tab-notes[aria-selected="true"]').waitFor();
    assert.equal(await page.locator("#tab-tasks").isVisible(), false);
    await page.goto(base + "/?" + new URLSearchParams({view: "space", id: "demo", tab: "notes"}));
    await page.locator("#space-list .file-row").first().click();
    await page.locator("#doc-content .markdown").waitFor();
    assert.equal(await page.locator("#doc-pending").isVisible(), true);
    assert.doesNotMatch(await page.locator("#doc-content").innerText(), /websentinel/);
    assert.match(await page.locator("#doc-content .meta").innerText(), /언제 필요한지/);
    await button("원문").click().catch(() => page.getByRole("tab", {name: "원문", exact: true}).click());
    assert.equal(await page.locator("#doc-actions").isVisible(), false);
    await shot("doc-pending");

    // Review: read the change, then decide.
    await button("변경 보기").click();
    await page.locator("#change-diff .diff-added").first().waitFor();
    assert.match(await page.locator("#change-diff").innerText(), /websentinel/);
    assert.equal(await page.evaluate(() => document.activeElement.id), "change-title");
    await shot("change");
    await button("되돌리기").click();
    await page.locator("#confirm-dialog[open]").waitFor();
    assert.equal(await page.evaluate(() => document.activeElement.id), "confirm-cancel");
    await page.keyboard.press("Escape");
    assert.match(fs.readFileSync(file("workspaces/demo/notes/배포.md"), "utf8"), /websentinel/);
    assert.equal(await page.evaluate(() => document.activeElement.id), "change-reject");
    await button("되돌리기").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "되돌리기", exact: true}).click();
    await page.locator("#review-view").waitFor();
    assert.doesNotMatch(fs.readFileSync(file("workspaces/demo/notes/배포.md"), "utf8"), /websentinel/);
    await page.locator("#review-list .file-row").first().waitFor();
    assert.equal(await page.locator("#review-list .file-row").count(), 3);
    assert.match(await page.locator("#review-tidy").innerText(), /노트로 올림 1 · 버림 1/);
    assert.match(await page.locator("#review-list").innerText(), /버림: docs\/deploy.md에 이미 있음/);
    await shot("review");
    await page.locator("#review-list").getByRole("button", {name: /노트 · 추가/}).click();
    await page.locator("#change-diff .diff-added").first().waitFor();
    await button("승인").click();
    await page.locator("#review-view").waitFor();
    await page.locator("#review-list .file-row").first().waitFor();
    assert.equal(await page.locator("#review-list .file-row").count(), 2);
    // A review made from the command line shows up here with its reason.
    assert.match(ctm("review", "approve", first, "--reason", "노트 내용과 대조해 확인"), /승인 1건/);
    await page.reload();
    await page.locator("#history-list").getByText("이유: 노트 내용과 대조해 확인", {exact: true}).waitFor();
    assert.equal(await page.locator("#review-list .file-row").count(), 1);
    assert.equal(await page.locator("#history-list .file-row").count(), 3);
    assert.match(await page.locator("#history-list .file-row").first().innerText(), /메모 1개\n승인 · \d{4}-\d\d-\d\d \d\d:\d\d/);
    assert.match(await page.locator("#history-list .file-row").last().innerText(), /배포\n되돌림/);
    await shot("review-history");
    await button("모두 승인").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "모두 승인", exact: true}).click();
    await page.getByText("검토할 변경 없음", {exact: true}).waitFor();
    assert.equal(await page.locator("#review-badge").isVisible(), false);
    assert.equal(git(home, "status", "--porcelain").trim(), "");
    assert.equal(fs.readdirSync(file("workspaces/demo/memos")).length, 0);

    // Look at a past decision and overturn it.
    await page.locator("#history-list").getByRole("button", {name: /노트 내용과 대조해 확인/}).click();
    await page.locator("#change-diff .diff-removed").first().waitFor();
    assert.match(await page.locator("#change-diff").innerText(), /03:00에 초기화된다/);
    assert.match(await page.locator("#change-decision").innerText(), /이유: 노트 내용과 대조해 확인/);
    assert.equal(await button("승인").isVisible(), false);
    await shot("decision");
    await button("이 변경 되돌리기").click();
    await page.locator("#confirm-dialog[open]").getByText("승인된 변경을 되돌릴까요?", {exact: true}).waitFor();
    await page.keyboard.press("Escape");
    assert.equal(fs.readdirSync(file("workspaces/demo/memos")).length, 0);
    await button("이 변경 되돌리기").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "되돌리기", exact: true}).click();
    await page.locator("#review-view").waitFor();
    assert.equal(fs.readdirSync(file("workspaces/demo/memos")).length, 1);
    await page.locator("#history-list .file-row").first().waitFor();
    assert.match(await page.locator("#history-list .file-row").first().innerText(), /번복 · /);
    await page.locator("#history-list").getByRole("button", {name: /번복됨/}).click();
    await page.locator("#change-decision").getByText("번복된 결정", {exact: false}).waitFor();
    assert.equal(await button("이 변경 되돌리기").isVisible(), false);
    await button("검토 목록").click();
    await page.locator("#history-list").getByRole("button", {name: /배포 되돌림/}).click();
    await page.locator("#change-diff .diff-removed").first().waitFor();
    await button("이 변경 반영하기").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "반영하기", exact: true}).click();
    await page.locator("#review-view").waitFor();
    assert.match(fs.readFileSync(file("workspaces/demo/notes/배포.md"), "utf8"), /websentinel/);
    assert.equal(git(home, "status", "--porcelain").trim(), "");

    // A person's own edit is saved as approved; leaving a draft asks first.
    await page.goto(base + "/?" + new URLSearchParams({view: "doc", path: "workspaces/demo/notes/배포.md"}));
    await page.locator("#doc-content .markdown").waitFor();
    await page.getByRole("tab", {name: "원문", exact: true}).click();
    await button("편집").click();
    await page.locator("#doc-editor").fill("버릴 내용");
    await button("목록").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "계속 편집", exact: true}).click();
    assert.equal(await page.locator("#doc-editor").inputValue(), "버릴 내용");
    const edited = note("배포 절차의 예외", "# 배포\n\n웹에서 고친 내용 editsentinel");
    await page.locator("#doc-editor").fill(edited);
    await button("저장").click();
    await page.locator("#doc-editor").waitFor({state: "hidden"});
    assert.equal(fs.readFileSync(file("workspaces/demo/notes/배포.md"), "utf8"), edited);
    assert.equal(git(home, "status", "--porcelain").trim(), "");
    await page.locator("#doc-content").getByText("editsentinel", {exact: false}).waitFor();

    // Search, then delete from the document menu.
    await page.keyboard.press("Control+k");
    await page.locator("#query").fill("editsentinel");
    await page.locator("#search-results .file-row").first().waitFor();
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("#search-panel").isVisible(), false);
    await page.goto(base + "/?" + new URLSearchParams({view: "doc", path: "shared/notes/규칙.md"}));
    await page.locator("#doc-content .markdown").waitFor();
    await button("더보기").click();
    await page.getByRole("menuitem", {name: "문서 삭제", exact: true}).click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "삭제하기", exact: true}).click();
    assert.equal(fs.existsSync(file("shared/notes/규칙.md")), false);
    await page.getByText("노트 없음", {exact: true}).waitFor();

    // Skills: browse sources like folders, read files, enable with a name
    // conflict, update, copy to own skills, organize them, remove a source.
    const entry = name => page.locator("#skills-list").getByRole("button", {name: new RegExp("^" + name)});
    const menu = async item => { await button("더보기").click(); await page.getByRole("menuitem", {name: item, exact: true}).click(); };
    await button("스킬").click();
    await entry("내 스킬").waitFor();
    assert.equal(await page.locator("#skills-list .file-row").count(), 1);
    await button("묶음 받기").click();
    await page.locator("#add-url").fill(path.join(root, "none"));
    await button("받기").click();
    await page.locator("#add-error").getByText("저장소를 받지 못했습니다", {exact: false}).waitFor();
    await page.locator("#add-url").fill(origin);
    await button("받기").click();
    await page.locator("#add-dialog").waitFor({state: "hidden"});
    assert.match(await entry("origin").innerText(), /스킬 1개 · 켜짐 0개/);
    await entry("origin").click();
    await entry("skills").click();
    await entry("engineering").click();
    await page.locator("#skills-path").getByText("origin / skills", {exact: true}).waitFor();
    await entry("tdd").click();
    const use = page.getByRole("switch", {name: "tdd 사용", exact: true});
    await use.waitFor();
    assert.equal(await use.getAttribute("aria-checked"), "false");
    assert.match(await page.locator("#skills-list .file-row").first().innerText(), /^SKILL\.md/);
    await entry("references").click();
    await entry("아주-긴-이름").click();
    await page.locator("#skill-file-content").getByText("referencesentinel", {exact: true}).waitFor();
    await button("폴더").click();
    await button("상위 폴더").click();
    await entry("SKILL.md").click();
    await page.locator("#skill-file-content .meta").getByText("tdd", {exact: true}).waitFor();
    await page.getByRole("tab", {name: "원문", exact: true}).click();
    assert.match(await page.locator("#skill-file-raw").innerText(), /name: tdd/);
    await button("폴더").click();
    await use.click();
    await page.locator("#confirm-dialog").getByText("같은 이름의 폴더를 옮기고 켤까요?", {exact: true}).waitFor();
    assert.equal(await page.locator("#confirm-target").innerText(), "tdd");
    await button("취소").click();
    assert.equal(fs.lstatSync(path.join(agents, "tdd")).isSymbolicLink(), false);
    await use.click();
    await button("옮기고 켜기").click();
    await page.locator('#skill-switch[aria-checked="true"]').waitFor();
    assert.equal(fs.lstatSync(path.join(agents, "tdd")).isSymbolicLink(), true);
    assert.equal(fs.lstatSync(path.join(claude, "tdd")).isSymbolicLink(), true);
    await page.locator('#skill-switch[aria-checked="true"]').waitFor();
    await shot("skill");
    await button("상위 폴더").click();
    await entry("tdd 켜짐").waitFor();
    fs.writeFileSync(path.join(origin, "skills/engineering/tdd/SKILL.md"), skill("tdd", "새 설명 skillsentinel"));
    git(origin, "add", "-A"); git(origin, "commit", "-q", "-m", "설명 변경");
    await page.goto(base + "/?" + new URLSearchParams({view: "skills", path: "skills/vendor/origin"}));
    await entry("skills").waitFor();
    await button("더보기").click();
    await page.keyboard.press("Escape");
    assert.equal(await page.locator("#skills-menu").isVisible(), false);
    assert.equal(await page.evaluate(() => document.activeElement.id), "skills-more");
    await menu("새 버전 확인");
    await page.locator("#skills-notice").getByText("새 버전 있음", {exact: false}).waitFor();
    await page.locator("#skills-notice").getByRole("button", {name: "변경 보기", exact: true}).click();
    await page.locator("#change-diff .diff-added").first().waitFor();
    assert.match(await page.locator("#change-diff").innerText(), /skillsentinel/);
    await button("새 버전 반영").click();
    await page.locator("#review-view").waitFor();
    await page.goto(base + "/?" + new URLSearchParams({view: "skills", path: "skills/vendor/origin/skills/engineering/tdd"}));
    await page.locator("#skill-use-sub").getByText("새 설명 skillsentinel", {exact: true}).waitFor();
    await menu("내 스킬로 복사");
    await page.locator("#confirm-dialog").getByRole("button", {name: "복사하기", exact: true}).click();
    await page.locator("#skills-path").getByText("내 스킬", {exact: true}).waitFor();
    await page.locator('#skill-switch[aria-checked="true"]').waitFor();
    assert.equal(fs.readlinkSync(path.join(claude, "tdd")), file("skills/own/tdd"));
    await button("상위 폴더").click();
    await menu("새 폴더");
    await page.locator("#field-input").fill(".숨김");
    await button("만들기").click();
    await page.locator("#field-error").getByText("폴더 이름", {exact: false}).waitFor();
    await page.locator("#field-input").fill("엔지니어링");
    await button("만들기").click();
    await entry("엔지니어링").waitFor();
    await entry("tdd").click();
    await menu("옮기기");
    await page.locator("#field-select").selectOption("skills/own/엔지니어링");
    await button("옮기기").click();
    await page.locator("#skills-path").getByText("내 스킬 / 엔지니어링", {exact: true}).waitFor();
    assert.equal(fs.readlinkSync(path.join(claude, "tdd")), file("skills/own/엔지니어링/tdd"));
    assert.equal(git(home, "status", "--porcelain").trim(), "");
    // Turning a skill on or off refreshes in place without jumping to the top.
    await page.goto(base + "/?" + new URLSearchParams({view: "skills", path: "skills/own/엔지니어링/tdd"}));
    await page.setViewportSize({width: 1280, height: 330});
    await page.locator('#skill-switch[aria-checked="true"]').waitFor();
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const scrolled = await page.evaluate(() => scrollY);
    assert.ok(scrolled > 0);
    await use.click();
    await page.locator('#skill-switch[aria-checked="false"]').waitFor();
    assert.equal(await page.evaluate(() => scrollY), scrolled);
    assert.equal(await page.locator("#status").innerText(), "");
    await use.click();
    await page.locator('#skill-switch[aria-checked="true"]').waitFor();
    assert.equal(await page.evaluate(() => scrollY), scrolled);
    await page.setViewportSize({width: 1280, height: 900});
    await button("상위 폴더").click();
    await button("더보기").click();
    assert.equal(await page.getByRole("menuitem", {name: "폴더 삭제", exact: true}).isDisabled(), true);
    await page.keyboard.press("Escape");
    await page.goto(base + "/?" + new URLSearchParams({view: "skills", path: "skills/vendor/origin"}));
    await entry("skills").waitFor();
    await menu("묶음 지우기");
    await page.locator("#confirm-dialog").getByRole("button", {name: "지우기", exact: true}).click();
    await entry("내 스킬").waitFor();
    assert.equal(fs.existsSync(file("skills/vendor/origin")), false);
    assert.equal(fs.lstatSync(path.join(claude, "tdd")).isSymbolicLink(), true);

    // Help lists every command.
    await button("도움말").click();
    await page.locator("#help-list .system-row").first().waitFor();
    await page.locator("#help-list").getByRole("button", {name: "ctm tidy finish -h", exact: true}).click();
    await page.locator("#help-text").getByText("정리 결과를 검사하고 검토에 넘기기", {exact: false}).waitFor();
    await button("도움말 닫기").click();
    await page.locator("#help-list").getByRole("button", {name: "설정 안내", exact: true}).click();
    await page.locator("#help-text").getByText("ctm start --scope <WORKSPACE_ID>", {exact: false}).first().waitFor();

    // Dark theme persists; narrow screens do not scroll sideways.
    await page.goto(base);
    await button("테마").click();
    await button("다크 테마").click();
    await page.reload();
    await page.locator("#spaces .file-row").first().waitFor();
    assert.equal(await page.locator("html").getAttribute("data-theme"), "dark");
    fs.writeFileSync(file("workspaces/demo/notes/아주-긴-이름의-노트-파일로-좁은-화면에서-줄바꿈을-확인한다.md"), note("좁은 화면 확인용 노트. 설명이 길어도 화면 밖으로 나가지 않아야 한다.", "본문 ".repeat(40)));
    const decision = JSON.parse(ctm("review", "log", "--json"))[0].id;
    for (const width of [390, 320]) {
      await page.setViewportSize({width, height: 780});
      for (const query of [{}, {view: "space", id: "demo", tab: "tasks"}, {view: "review"}, {view: "change", path: "workspaces/demo/notes/아주-긴-이름의-노트-파일로-좁은-화면에서-줄바꿈을-확인한다.md"}, {view: "change", decision}, {view: "skills"}, {view: "skills", path: "skills/own/엔지니어링/tdd"}, {view: "skill-file", path: "skills/own/엔지니어링/tdd/references/아주-긴-이름의-참고-문서로-좁은-화면에서-줄바꿈을-확인한다.md"}, {view: "help"}]) {
        await page.goto(base + "/?" + new URLSearchParams(query));
        await page.waitForLoadState("networkidle");
        await fits(width + "px " + (query.view || "overview"));
        if (width === 390) await shot("mobile-dark-" + (query.view || "overview") + (query.decision ? "-decision" : "") + (query.path ? "-" + query.path.split("/").length : ""));
      }
    }
    await page.goto(base + "/?" + new URLSearchParams({view: "review"}));
    await page.locator("#review-list .file-row").first().focus();
    await page.keyboard.press("Enter");
    await page.locator("#change-diff .diff-added").first().waitFor();
    await button("되돌리기").click();
    await page.locator("#confirm-dialog").getByRole("button", {name: "되돌리기", exact: true}).click();
    await page.locator("#review-view").waitFor();
    await page.locator("#review-list .file-row").first().waitFor({state: "detached"});
    assert.deepEqual(errors, []);
    console.log("Browser checks passed: overview, workspace lists, approved-only reading, review approve/reject/approve-all, agent decisions and overturning them, editing, search, delete, skills browse/read/add/conflict/update/copy/folders/move/remove, help, dark theme, 390px and 320px layouts, keyboard and focus.");
  } finally {
    await browser.close();
    server.kill();
    if (!process.env.CTM_KEEP) fs.rmSync(root, {recursive: true, force: true});
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
