// Run against an isolated memory home marked ctm-task-browser-fixture.
const {chromium} = require("playwright");
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");
const base = process.env.CTM_WEB_URL;
const root = process.env.CTM_WEB_FIXTURE && path.resolve(process.env.CTM_WEB_FIXTURE);
if (!base || !root || fs.readFileSync(path.join(root, "fixture-marker"), "utf8") !== "ctm-task-browser-fixture\n") {
  throw new Error("An isolated CTM task browser fixture is required.");
}
const tasks = path.join(root, "data", "workspaces", "context-manager", "tasks");
(async () => {
  const browser = await chromium.launch({headless: true, executablePath: process.env.CTM_CHROMIUM || undefined});
  const page = await browser.newPage({viewport: {width: 1280, height: 900}});
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  const refresh = async () => {
    await Promise.all([
      page.waitForResponse(response => response.url().includes("/api/viewer/tasks?")),
      page.getByRole("button", {name: "새로고침", exact: true}).click()
    ]);
    await page.locator("#tasks-view[aria-busy=false]").waitFor();
  };
  try {
    await page.goto(base + "/?path=workspaces%2Fcontext-manager");
    await page.locator("#entries .file-row").first().waitFor();
    await page.locator("#browser-more").click();
    await page.getByRole("menuitem", {name: "작업판", exact: true}).click();
    await page.locator("#tasks-view[aria-busy=false]").waitFor();
    assert.equal(await page.locator(".task-group").count(), 5);
    assert.match(await page.locator("#tasks-next").innerText(), /중단한 작업/);
    assert.equal(await page.locator("#tasks-board .task-row").count(), 5);
    await page.screenshot({path: path.join(root, "task-board-desktop.jpg"), type: "jpeg", quality: 65, fullPage: true});

    await page.locator("#tasks-next .task-row").click();
    await page.locator("#content .markdown").waitFor();
    assert.match(await page.locator("#content").innerText(), /여기서부터 다시 시작/);
    await page.locator("#back-file").click();
    await page.locator("#tasks-view[aria-busy=false]").waitFor();
    await page.reload();
    await page.locator("#tasks-view[aria-busy=false]").waitFor();

    await page.getByRole("button", {name: "새 작업", exact: true}).click();
    await page.locator("#new-path").fill("한글 / 문맥 <작업>");
    await page.getByRole("button", {name: "만들기", exact: true}).click();
    await page.locator("#editor").waitFor({state: "visible"});
    const createdPath = await page.locator("#file-path").innerText();
    const createdFile = path.join(root, "data", createdPath);
    const original = fs.readFileSync(createdFile, "utf8");
    assert.match(original, /execution: manual/);
    assert.match(original, /## 완료 조건/);
    const modified = original.replace("status: todo", "status: blocked") + "\n입력이 필요하다.\n";
    await page.locator("#editor").fill(modified);
    await Promise.all([
      page.waitForResponse(response => response.url().includes("/api/viewer/write") && response.request().method() === "POST"),
      page.getByRole("button", {name: "저장", exact: true}).click()
    ]);
    await page.getByRole("button", {name: "편집", exact: true}).waitFor();
    assert.equal(fs.readFileSync(createdFile, "utf8"), modified);
    await page.locator("#back-file").click();
    await page.locator("#tasks-view[aria-busy=false]").waitFor();
    assert.equal(await page.locator('.task-group[data-status=blocked] .task-row').count(), 2);
    assert.match(await page.locator("#tasks-next").innerText(), /중단한 작업/);

    await page.getByRole("button", {name: "새 작업", exact: true}).click();
    await page.getByRole("button", {name: "만들기", exact: true}).click();
    assert.match(await page.locator("#new-error").innerText(), /제목/);
    await page.getByRole("button", {name: "취소", exact: true}).click();
    assert.equal(await page.locator("#tasks-new").evaluate(node => node === document.activeElement), true);
    await page.locator("#tasks-new").focus();
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");

    const resume = path.join(tasks, "resume.md");
    const resumeSource = fs.readFileSync(resume, "utf8");
    fs.writeFileSync(resume, resumeSource.replace("status: doing", "status: done"));
    await refresh();
    assert.equal(await page.locator("#tasks-next .task-row").count(), 0);
    assert.match(await page.locator("#tasks-next").innerText(), /이어갈 작업이 없습니다/);
    fs.writeFileSync(resume, resumeSource.replace("execution: auto", "execution: invalid"));
    await refresh();
    await page.locator("#tasks-diagnostics button").waitFor();
    assert.match(await page.locator("#tasks-next").innerText(), /속성을 확인/);
    fs.writeFileSync(resume, resumeSource);
    await refresh();
    await page.locator("#tasks-next .task-row").waitFor();
    await page.getByRole("button", {name: "테마", exact: true}).click();
    await page.getByRole("button", {name: "다크 테마", exact: true}).click();
    for (const width of [390, 320]) {
      await page.setViewportSize({width, height: 844});
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      assert.equal(await page.locator("#tasks-new").isVisible(), true);
      await page.screenshot({path: path.join(root, "task-board-" + width + ".jpg"), type: "jpeg", quality: 65, fullPage: true});
    }
    await page.goto(base + "/?path=shared");
    await page.locator("#browser-more").click();
    assert.equal(await page.getByRole("menuitem", {name: "작업판", exact: true}).count(), 0);
    assert.deepEqual(errors, []);
    console.log("Task browser checks passed: selection, creation, editing, navigation, validation, keyboard, and mobile/dark layouts.");
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
