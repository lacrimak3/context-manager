const { chromium } = require("playwright");
const { execFileSync, spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const assert = require("node:assert/strict");

const bin = path.resolve(process.env.CTM_BIN || "./ctm");
const root = fs.mkdtempSync(path.join(os.tmpdir(), "ctm-mermaid-check-"));
const home = path.join(root, "home");
const agents = path.join(root, "agents");
const env = {
  ...process.env,
  CTM_HOME: home,
  CTM_CLIENT_CONFIG: path.join(root, "client.json"),
  CTM_BINDINGS: path.join(root, "bindings.json"),
  CTM_SKILLS_STATE: path.join(root, "skills-state.json"),
  CTM_SCOPE: "demo",
  CTM_SKILL_TARGETS: agents,
};
const ctm = (...args) => execFileSync(bin, args, { env, encoding: "utf8" }).trim();
const git = (dir, ...args) =>
  execFileSync("git", ["-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", ...args], {
    encoding: "utf8",
  });

function seed() {
  ctm("start");
  ctm(
    "write",
    "--scope",
    "demo",
    "mermaid-doc.md",
    "--by",
    "agent:test",
    "--type",
    "concept",
    "--title",
    "Mermaid 검증",
    "--description",
    "Mermaid 렌더링과 오류 폴백 검증",
    "--body",
    [
      "```mermaid",
      "graph TD",
      "  Start[시작] --> Long[\"아주 긴 한글 라벨이 네모 박스 안에 들어가도 위아래나 좌우가 잘리지 않고 정상적으로 표시되어야 합니다\"]",
      "  Long --> End[완료]",
      "```",
      "",
      "```mermaid",
      "graph TD",
      "  Broken -->",
      "```",
    ].join("\n")
  );

  const origin = path.join(root, "origin");
  fs.mkdirSync(path.join(origin, "skills/mermaid-skill"), { recursive: true });
  fs.writeFileSync(
    path.join(origin, "skills/mermaid-skill/SKILL.md"),
    [
      "---",
      "name: mermaid-skill",
      "description: Mermaid diagram skill check",
      "---",
      "",
      "```mermaid",
      "graph LR",
      "  SkillA[스킬] --> SkillB[렌더]",
      "```",
      "",
    ].join("\n")
  );
  git(origin, "init", "-q", "-b", "main");
  git(origin, "add", "-A");
  git(origin, "commit", "-q", "-m", "first");
  ctm("skill", "add", origin);
}

async function run() {
  seed();
  const srv = spawn(bin, ["serve", "--host", "127.0.0.1", "--port", "0"], { env });
  let stderr = "";
  srv.stderr.on("data", (d) => {
    stderr += d.toString();
  });

  try {
    const base = await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("server startup timeout: " + stderr)), 10000);
      srv.stdout.on("data", (d) => {
        const m = d.toString().match(/http:\/\/127\.0\.0\.1:\d+/);
        if (m) {
          clearTimeout(timer);
          resolve(m[0]);
        }
      });
      srv.on("exit", (code) => {
        clearTimeout(timer);
        reject(new Error("server exited " + code + ": " + stderr));
      });
    });

    const browser = await chromium.launch({
      headless: true,
      executablePath: process.env.CTM_CHROMIUM || undefined,
    });
    const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
    const pageErrors = [];
    page.on("pageerror", (err) => pageErrors.push(err.message));

    const fits = async (label) =>
      assert.equal(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
        true,
        label + " overflows"
      );

    await page.goto(base + "/?ws=demo&doc=knowledge/workspaces/demo/mermaid-doc.md");
    await page.locator(".ctm-prose .mermaid-diagram svg").first().waitFor({ timeout: 20000 });
    const clippedLabels = await page.evaluate(() => {
      const issues = [];
      const fos = document.querySelectorAll(".ctm-prose .mermaid-diagram svg foreignObject");
      for (const fo of fos) {
        const inner = fo.firstElementChild;
        if (!inner) continue;
        const foRect = fo.getBoundingClientRect();
        if (foRect.width === 0 && foRect.height === 0) continue;
        if (inner.scrollHeight > foRect.height + 2 || inner.scrollWidth > foRect.width + 2) {
          issues.push({
            text: (inner.textContent || "").trim(),
            scrollW: inner.scrollWidth,
            rectW: foRect.width,
            scrollH: inner.scrollHeight,
            rectH: foRect.height,
          });
        }
      }
      return issues;
    });
    assert.deepEqual(clippedLabels, []);
    await page.locator(".ctm-prose .mermaid-diagram.mermaid-error").waitFor({ timeout: 20000 });
    const errCode = await page.locator(".ctm-prose .mermaid-diagram.mermaid-error code").innerText();
    assert.match(errCode, /Broken -->/);
    assert.equal(await page.locator("body > [id^='dctm-mermaid-']").count(), 0);
    await fits("mermaid read view");

    const svgIdBefore = await page.locator(".ctm-prose .mermaid-diagram svg").first().getAttribute("id");
    const wasDark = await page.evaluate(() => document.documentElement.classList.contains("dark"));
    for (let i = 0; i < 3; i++) {
      await page.getByRole("button", { name: "테마 전환", exact: true }).click();
      const nowDark = await page.evaluate(() => document.documentElement.classList.contains("dark"));
      if (nowDark !== wasDark) break;
    }
    const isDarkNow = await page.evaluate(() => document.documentElement.classList.contains("dark"));
    assert.notEqual(isDarkNow, wasDark);
    await page.waitForFunction(
      (prevId) => {
        const svg = document.querySelector(".ctm-prose .mermaid-diagram svg");
        return !!svg && svg.id !== prevId;
      },
      svgIdBefore,
      { timeout: 15000 }
    );
    assert.equal(await page.locator(".ctm-prose .mermaid-diagram.mermaid-error").count(), 1);
    assert.equal(await page.locator("body > [id^='dctm-mermaid-']").count(), 0);

    await page.getByRole("link", { name: "편집", exact: true }).click();
    await page.getByRole("button", { name: "분할 미리보기", exact: true }).click();
    await page.locator(".ctm-prose .mermaid-diagram svg").first().waitFor({ timeout: 15000 });
    await page.locator(".ctm-prose .mermaid-diagram.mermaid-error").waitFor({ timeout: 15000 });
    assert.equal(await page.locator("body > [id^='dctm-mermaid-']").count(), 0);

    const textarea = page.locator("textarea");
    const currentDraft = await textarea.inputValue();
    await textarea.fill(currentDraft.replace("End[완료]", "Updated[수정됨]"));
    await page.waitForFunction(
      () => {
        const svg = document.querySelector(".ctm-prose .mermaid-diagram svg");
        return !!svg && svg.textContent.includes("수정됨");
      },
      null,
      { timeout: 15000 }
    );
    await fits("mermaid edit split preview");

    await page.getByRole("link", { name: "보기", exact: true }).click();
    await page.locator(".ctm-prose .mermaid-diagram svg").first().waitFor({ timeout: 15000 });

    await page.goto(base + "/?view=skills");
    await page.getByRole("main").getByRole("link", { name: /origin/ }).click();
    await page.getByRole("main").getByRole("link", { name: /^skills/ }).click();
    await page.getByRole("main").getByRole("link", { name: /mermaid-skill/ }).click();
    await page.getByRole("main").getByRole("link", { name: /^SKILL\.md/ }).click();
    await page.locator(".ctm-prose .mermaid-diagram svg").first().waitFor({ timeout: 15000 });
    assert.equal(await page.locator("body > [id^='dctm-mermaid-']").count(), 0);
    await fits("mermaid skill file view");

    assert.deepEqual(pageErrors, []);
    await browser.close();
    console.log("mermaid check passed");
  } finally {
    srv.kill();
    fs.rmSync(root, { recursive: true, force: true });
  }
}

run().catch((err) => {
  console.error(err);
  process.exit(1);
});
