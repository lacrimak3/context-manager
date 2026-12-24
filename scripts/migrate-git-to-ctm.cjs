const fs = require("fs");
const path = require("path");
const os = require("os");
const crypto = require("crypto");
const { execFileSync } = require("child_process");

const KNOWLEDGE_ROOT = "knowledge";
const MAX_BUF = 64 * 1024 * 1024;
const HELP_TEXT = `Git 이력을 CTM 내장 버전관리(.ctm/objects, .ctm/revs, .ctm/HEAD) 형식으로 일회성 변환합니다.

사용법:
  node scripts/migrate-git-to-ctm.cjs [home-dir] [--dry-run] [--force]

인자:
  home-dir   변환할 CTM 홈 경로 (생략 시 CTM_HOME, 없으면 ~/.ctm/home)

옵션:
  --dry-run  파일을 쓰지 않고 변환될 커밋·리비전 개수만 출력합니다.
  --force    기존 .ctm 버전관리 데이터가 있어도 덮어씁니다.
  -h, --help 이 도움말을 출력합니다.

사전 조건 및 동작:
  - 변환 전에 ctm server를 먼저 중지하세요 (ctm server stop).
  - 원본 .git 디렉터리는 읽을 뿐 수정하거나 삭제하지 않습니다.
  - 추적 대상: knowledge/, skills/own/, skills/skills.json (숨김 경로 제외).
  - Git 커밋(--first-parent) 이후 작업 트리에 추가 변경이 있으면 마지막에 "현재 작업 상태 동기화" 리비전을 추가합니다.

예시:
  node scripts/migrate-git-to-ctm.cjs --dry-run
  node scripts/migrate-git-to-ctm.cjs ~/.ctm/home --force
`;

function parseArgs(argv) {
  let homeDir = "";
  let force = false;
  let dryRun = false;
  for (const arg of argv) {
    if (arg === "--force") {
      force = true;
    } else if (arg === "--dry-run") {
      dryRun = true;
    } else if (arg === "-h" || arg === "--help") {
      process.stdout.write(HELP_TEXT);
      process.exit(0);
    } else if (arg.startsWith("-")) {
      throw new Error(`알 수 없는 옵션입니다: ${arg}`);
    } else if (!homeDir) {
      homeDir = arg;
    } else {
      throw new Error(`불필요한 인자입니다: ${arg}`);
    }
  }
  if (!homeDir) {
    homeDir = process.env.CTM_HOME || path.join(os.homedir(), ".ctm", "home");
  }
  return { homeDir: path.resolve(homeDir), force, dryRun };
}

function sha256Hex(buf) {
  return crypto.createHash("sha256").update(buf).digest("hex");
}

function hasHiddenSegment(rel) {
  return rel.split("/").some((part) => part.startsWith("."));
}

function isTrackedPath(rel) {
  if (!rel || rel.includes("\\") || path.isAbsolute(rel) || rel.startsWith("/")) {
    return false;
  }
  if (hasHiddenSegment(rel)) {
    return false;
  }
  return (
    rel === "skills/skills.json" ||
    rel.startsWith(`${KNOWLEDGE_ROOT}/`) ||
    rel.startsWith("skills/own/")
  );
}

function writeAtomic(target, data, mode = 0o644) {
  fs.mkdirSync(path.dirname(target), { recursive: true });
  const tmp = path.join(
    path.dirname(target),
    `.ctm-migrate-${process.pid}-${crypto.randomBytes(6).toString("hex")}`,
  );
  try {
    fs.writeFileSync(tmp, data, { mode });
    fs.renameSync(tmp, target);
  } catch (err) {
    try {
      fs.unlinkSync(tmp);
    } catch {}
    throw err;
  }
}

function putObject(objectsDir, buf) {
  const hash = sha256Hex(buf);
  const target = path.join(objectsDir, hash);
  if (!fs.existsSync(target)) {
    writeAtomic(target, buf, 0o644);
  }
  return hash;
}

function computeRevID(rev) {
  const lines = [
    `seq:${rev.seq}`,
    `parent:${rev.parent || ""}`,
    `at:${rev.at}`,
    `subject:${rev.subject}`,
    `body:${rev.body || ""}`,
  ];
  const keys = Object.keys(rev.tree).sort();
  for (const k of keys) {
    lines.push(`${k}:${rev.tree[k]}`);
  }
  return sha256Hex(Buffer.from(lines.join("\n") + "\n", "utf8")).slice(0, 40);
}

function diffPaths(prevTree, nextTree) {
  const set = new Set();
  for (const [k, v] of Object.entries(prevTree)) {
    if (nextTree[k] !== v) {
      set.add(k);
    }
  }
  for (const [k, v] of Object.entries(nextTree)) {
    if (prevTree[k] !== v) {
      set.add(k);
    }
  }
  return Array.from(set).sort();
}

function gitRun(homeDir, args, encoding = "utf8") {
  return execFileSync("git", ["-C", homeDir, ...args], {
    encoding,
    maxBuffer: MAX_BUF,
  });
}

function scanWorkingTree(homeDir, objectsDir, dryRun) {
  const tree = {};
  const roots = [KNOWLEDGE_ROOT, "skills/own", "skills/skills.json"];
  const walk = (abs, rel) => {
    const stat = fs.statSync(abs);
    if (stat.isFile()) {
      if (!isTrackedPath(rel)) return;
      const raw = fs.readFileSync(abs);
      tree[rel] = dryRun ? sha256Hex(raw) : putObject(objectsDir, raw);
      return;
    }
    if (!stat.isDirectory()) return;
    for (const entry of fs.readdirSync(abs, { withFileTypes: true })) {
      if (entry.name.startsWith(".")) continue;
      const childRel = rel ? `${rel}/${entry.name}` : entry.name;
      if (entry.isDirectory()) {
        walk(path.join(abs, entry.name), childRel);
      } else if (entry.isFile() && isTrackedPath(childRel)) {
        const raw = fs.readFileSync(path.join(abs, entry.name));
        tree[childRel] = dryRun ? sha256Hex(raw) : putObject(objectsDir, raw);
      }
    }
  };
  for (const root of roots) {
    const abs = path.join(homeDir, root);
    if (!fs.existsSync(abs)) continue;
    walk(abs, root);
  }
  return tree;
}

function listCommitTree(homeDir, commit, blobCache, objectsDir, dryRun) {
  const raw = gitRun(homeDir, ["ls-tree", "-r", "-z", commit], "buffer");
  const tree = {};
  let start = 0;
  while (start < raw.length) {
    const end = raw.indexOf(0, start);
    if (end === -1) break;
    const line = raw.subarray(start, end).toString("utf8");
    start = end + 1;
    const tab = line.indexOf("\t");
    if (tab === -1) continue;
    const meta = line.slice(0, tab).split(" ");
    if (meta.length !== 3) continue;
    const [mode, type, oid] = meta;
    const rel = line.slice(tab + 1);
    if (type !== "blob" || (mode !== "100644" && mode !== "100755")) continue;
    if (!isTrackedPath(rel)) continue;
    let hash = blobCache.get(oid);
    if (!hash) {
      const data = gitRun(homeDir, ["cat-file", "blob", oid], "buffer");
      hash = dryRun ? sha256Hex(data) : putObject(objectsDir, data);
      blobCache.set(oid, hash);
    }
    tree[rel] = hash;
  }
  return tree;
}

function readCommitMeta(homeDir, commit) {
  const raw = gitRun(homeDir, ["log", "-1", "--format=%ct%x00%s%x00%b", commit], "utf8");
  const parts = raw.split("\0");
  const at = Number.parseInt(parts[0] || "0", 10) || Math.floor(Date.now() / 1000);
  const subject = (parts[1] || "").trim() || "변경";
  const body = (parts[2] || "").trim();
  return { at, subject, body };
}

function main() {
  const { homeDir, force, dryRun } = parseArgs(process.argv.slice(2));
  const gitDir = path.join(homeDir, ".git");
  if (!fs.existsSync(gitDir)) {
    throw new Error(`Git 저장소가 아닙니다: ${homeDir}`);
  }

  const ctmDir = path.join(homeDir, ".ctm");
  const objectsDir = path.join(ctmDir, "objects");
  const revsDir = path.join(ctmDir, "revs");
  const headFile = path.join(ctmDir, "HEAD");
  const serverFile = path.join(ctmDir, "server.json");

  if (!dryRun) {
    if (fs.existsSync(serverFile)) {
      throw new Error("ctm server가 실행 중입니다. 먼저 ctm server stop으로 중지하세요.");
    }
    const hasHead = fs.existsSync(headFile);
    const hasRevs = fs.existsSync(revsDir) && fs.readdirSync(revsDir).some((n) => n.endsWith(".json"));
    if ((hasHead || hasRevs) && !force) {
      throw new Error("이미 .ctm 버전관리 데이터가 있습니다. 덮어쓰려면 --force 옵션을 지정하세요.");
    }
  }

  const commitsRaw = gitRun(homeDir, ["rev-list", "--reverse", "--first-parent", "HEAD"], "utf8").trim();
  const commits = commitsRaw ? commitsRaw.split(/\r?\n/).filter(Boolean) : [];
  if (!dryRun) {
    fs.mkdirSync(objectsDir, { recursive: true });
  }

  const stagingDir = path.join(ctmDir, "revs.migrating");
  if (!dryRun) {
    fs.rmSync(stagingDir, { recursive: true, force: true });
    fs.mkdirSync(stagingDir, { recursive: true });
  }

  const blobCache = new Map();
  let prevTree = {};
  let parentID = "";
  let seq = 0;

  const emitRev = (at, subject, body, nextTree, paths) => {
    seq += 1;
    const rev = {
      seq,
      id: "",
      at,
      subject,
      paths,
      tree: nextTree,
    };
    if (parentID) {
      rev.parent = parentID;
    }
    if (body) {
      rev.body = body;
    }
    rev.id = computeRevID(rev);
    if (!dryRun) {
      const revName = `${String(seq).padStart(6, "0")}-${rev.id}.json`;
      writeAtomic(path.join(stagingDir, revName), Buffer.from(JSON.stringify(rev), "utf8"), 0o644);
    }
    parentID = rev.id;
    prevTree = nextTree;
  };

  for (const commit of commits) {
    const nextTree = listCommitTree(homeDir, commit, blobCache, objectsDir, dryRun);
    const paths = diffPaths(prevTree, nextTree);
    if (paths.length === 0) continue;
    const meta = readCommitMeta(homeDir, commit);
    emitRev(meta.at, meta.subject, meta.body, nextTree, paths);
  }

  const workTree = scanWorkingTree(homeDir, objectsDir, dryRun);
  const workPaths = diffPaths(prevTree, workTree);
  if (workPaths.length > 0) {
    emitRev(Math.floor(Date.now() / 1000), "현재 작업 상태 동기화", "", workTree, workPaths);
  }

  if (dryRun) {
    process.stdout.write(`미리보기: Git 커밋 ${commits.length}개 -> CTM 리비전 ${seq}개 (${homeDir})\n`);
    return;
  }

  if (seq === 0) {
    fs.rmSync(stagingDir, { recursive: true, force: true });
    process.stdout.write(`변환할 추적 파일이 없습니다 (${homeDir})\n`);
    return;
  }

  const backupDir = path.join(ctmDir, `revs.prev.${Date.now()}`);
  let movedOld = false;
  try {
    if (fs.existsSync(revsDir)) {
      fs.renameSync(revsDir, backupDir);
      movedOld = true;
    }
    fs.renameSync(stagingDir, revsDir);
    writeAtomic(headFile, Buffer.from(`${parentID}\n`, "utf8"), 0o644);
    if (movedOld) {
      fs.rmSync(backupDir, { recursive: true, force: true });
    }
  } catch (err) {
    if (movedOld && !fs.existsSync(revsDir) && fs.existsSync(backupDir)) {
      fs.renameSync(backupDir, revsDir);
    }
    fs.rmSync(stagingDir, { recursive: true, force: true });
    throw err;
  }

  process.stdout.write(
    `변환 완료: Git 커밋 ${commits.length}개 -> CTM 리비전 ${seq}개 (HEAD ${parentID}, ${homeDir})\n`,
  );
}

try {
  main();
} catch (err) {
  process.stderr.write(`오류: ${err instanceof Error ? err.message : String(err)}\n`);
  process.exit(1);
}
