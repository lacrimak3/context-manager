const {chromium} = require("playwright");
const fs = require("node:fs"), path = require("node:path"), assert = require("node:assert/strict");
const root = path.resolve(process.env.CTM_WEB_FIXTURE), base = process.env.CTM_WEB_URL;
assert.equal(fs.readFileSync(path.join(root, "fixture-marker"), "utf8"), "ctm-history-browser-fixture\n");
(async () => {
  const browser = await chromium.launch({headless:true, executablePath:process.env.CTM_CHROMIUM || undefined});
  const page = await browser.newPage({viewport:{width:1280,height:900}});
  const errors=[]; page.on("pageerror",e=>errors.push(e.message));
  const folder="shared/웹-관리-"+Date.now();
  const disk = p => path.join(root,"data",p);
  async function more(item) { await page.locator("#browser-more").click(); await page.getByRole("menuitem",{name:item,exact:true}).click(); }
  async function create(kind,name) {
    await more(kind==="directory"?"새 폴더":"새 문서");
    await page.locator("#new-path").fill(name);
    await page.locator("#new-submit").click();
    await page.locator("#new-dialog").waitFor({state:"hidden"});
    if (kind==="directory") await page.waitForFunction(name=>document.getElementById("folder-title").textContent===name,name);
    else {
      await page.locator("#editor").waitFor({state:"visible"});
      await page.locator("#editor").fill("# "+name+"\n보존할 최신 내용\n");
      await page.locator("#save").click(); await page.locator("#edit").waitFor({state:"visible"});
    }
  }
  try {
    await page.goto(base); await page.locator("#entries .file-row").first().waitFor();
    assert.equal(await page.locator("#browser-more").isDisabled(),true);
    for(const target of ["","shared","workspaces"]) for(const op of ["mkdir","delete"]) {
      const response=await fetch(base+"/api/viewer/"+op,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({path:target})});
      assert.equal(response.status,403);
    }
    await page.goto(base+"/?path=shared"); await page.locator("#entries").waitFor();
    const originalButton=await page.locator("#browser-more").boundingBox();
    await page.locator("#browser-more").click();
    assert.equal(await page.locator("#delete-folder").isDisabled(),true);
    await page.keyboard.press("ArrowDown"); assert.equal(await page.evaluate(()=>document.activeElement.id),"new-folder");
    await page.keyboard.press("Escape"); assert.equal(await page.evaluate(()=>document.activeElement.id),"browser-more");
    await create("directory",path.basename(folder));
    assert.ok(fs.statSync(disk(folder)).isDirectory());
    const emptyButton=await page.locator("#browser-more").boundingBox();
    assert.ok(Math.abs(originalButton.x-emptyButton.x)<1);
    assert.ok(Math.abs(originalButton.y-emptyButton.y)<1);
    await page.locator("#browser-more").click();
    await page.screenshot({path:path.join(root,"operations-menu-desktop.png")});
    await page.keyboard.press("Escape");
    await create("document","노트");
    assert.equal(fs.readFileSync(disk(folder+"/노트.md"),"utf8"),"# 노트\n보존할 최신 내용\n");
    await page.locator("#file-more").click(); await page.getByRole("menuitem",{name:"문서 삭제",exact:true}).click();
    await page.locator("#delete-cancel").click();
    assert.ok(fs.existsSync(disk(folder+"/노트.md")));
    await page.locator("#file-more").click(); await page.getByRole("menuitem",{name:"문서 삭제",exact:true}).click();
    await page.locator("#delete-confirm").click(); await page.locator("#delete-dialog").waitFor({state:"hidden"});
    assert.equal(fs.existsSync(disk(folder+"/노트.md")),false);
    await more("삭제된 문서 보기");
    await page.locator("#entries").getByRole("button",{name:/노트.md/}).waitFor();
    await more("현재 문서 보기");
    await create("directory","하위 폴더"); await create("document","중첩");
    await page.locator("#back-file").click(); await more("이 폴더 삭제");
    await page.keyboard.press("Escape");
    assert.ok(fs.existsSync(disk(folder+"/하위 폴더/중첩.md")));
    await more("이 폴더 삭제"); await page.locator("#delete-confirm").click(); await page.locator("#delete-dialog").waitFor({state:"hidden"});
    assert.equal(fs.existsSync(disk(folder+"/하위 폴더")),false);
    await page.setViewportSize({width:320,height:844});
    await page.locator("#browser-more").click();
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
    const menu=await page.locator("#browser-menu").boundingBox(); assert.ok(menu.x>=0 && menu.x+menu.width<=320);
    await page.screenshot({path:path.join(root,"operations-menu-mobile.png")});
    await page.mouse.click(5,200); assert.equal(await page.locator("#browser-menu").isVisible(),false);
    await more("이 폴더 삭제"); await page.locator("#delete-confirm").click(); await page.locator("#delete-dialog").waitFor({state:"hidden"});
    assert.equal(fs.existsSync(disk(folder)),false);
    const response=await fetch(base+"/api/viewer/history?"+new URLSearchParams({path:folder+"/노트.md"}));
    const history=await response.json(); assert.equal(history.deleted,true); assert.equal(history.items[0].change,"D");
    const source=await (await fetch(base+"/api/viewer/history-show?"+new URLSearchParams({path:folder+"/노트.md",revision:history.items[1].revision}))).json();
    assert.equal(source.content,"# 노트\n보존할 최신 내용\n");
    await page.goto(base+"/?path=workspaces"); await page.locator("#browser-more").click();
    assert.equal(await page.locator("#new-document").isDisabled(),true); assert.equal(await page.locator("#delete-folder").isDisabled(),true);
    await page.keyboard.press("Escape");
    await create("directory","web-management");
    await more("이 폴더 삭제"); await page.locator("#delete-confirm").click(); await page.locator("#delete-dialog").waitFor({state:"hidden"});
    assert.equal(fs.existsSync(disk("workspaces/web-management")),false);
    assert.deepEqual(errors,[]);
    console.log("File management browser checks passed: fixed overflow menu, root protection, document/folder creation, cancel/Escape, recursive deletion, immediate history, keyboard, mobile.");
  } finally {await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
