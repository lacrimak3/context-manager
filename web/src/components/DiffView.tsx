import React, { useMemo, useState } from "react";
import { ChevronDown, ChevronRight, Code2, WrapText } from "lucide-react";

interface InlineSegment {
  text: string;
  changed: boolean;
}

interface DiffLine {
  kind: "ctx" | "add" | "del";
  text: string;
  oldNum: number | null;
  newNum: number | null;
  segments?: InlineSegment[];
}

interface DiffHunk {
  oldStart: number;
  newStart: number;
  header: string;
  lines: DiffLine[];
  frontmatter: boolean;
}

interface DiffFile {
  path: string;
  isNew: boolean;
  isDeleted: boolean;
  isBinary: boolean;
  added: number;
  removed: number;
  hunks: DiffHunk[];
}

const FRONTMATTER_KEY_RE =
  /^(---|type|title|description|status|sources|generated|verified|stale_after|x-[a-z0-9-]+|by|at|resource):?/i;
const FRONTMATTER_INDENT_RE = /^\s+(-\s+|\w[\w-]*:)/;

function tokenizeLine(text: string): string[] {
  return text.match(/\s+|[\p{L}\p{N}_]+|[^\s\p{L}\p{N}_]/gu) ?? [];
}

function computeWordDiff(
  oldText: string,
  newText: string
): { oldSegs: InlineSegment[]; newSegs: InlineSegment[] } | null {
  if (oldText === newText) return null;
  if (oldText.length + newText.length > 4000) return null;
  const a = tokenizeLine(oldText);
  const b = tokenizeLine(newText);
  if (a.length === 0 || b.length === 0) return null;
  if (a.length > 300 || b.length > 300) return null;

  const n = a.length;
  const m = b.length;
  const dp = new Uint16Array((n + 1) * (m + 1));
  const stride = m + 1;

  for (let i = n - 1; i >= 0; i--) {
    const row = i * stride;
    const nextRow = (i + 1) * stride;
    for (let j = m - 1; j >= 0; j--) {
      if (a[i] === b[j]) {
        dp[row + j] = dp[nextRow + j + 1] + 1;
      } else {
        const down = dp[nextRow + j];
        const right = dp[row + j + 1];
        dp[row + j] = down >= right ? down : right;
      }
    }
  }

  const oldRaw: InlineSegment[] = [];
  const newRaw: InlineSegment[] = [];
  let matchedChars = 0;
  let totalChars = 0;
  for (const t of a) if (t.trim()) totalChars += t.length;
  for (const t of b) if (t.trim()) totalChars += t.length;

  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      if (a[i].trim()) matchedChars += a[i].length * 2;
      oldRaw.push({ text: a[i], changed: false });
      newRaw.push({ text: b[j], changed: false });
      i++;
      j++;
    } else if (dp[(i + 1) * stride + j] >= dp[i * stride + j + 1]) {
      oldRaw.push({ text: a[i], changed: true });
      i++;
    } else {
      newRaw.push({ text: b[j], changed: true });
      j++;
    }
  }
  while (i < n) {
    oldRaw.push({ text: a[i], changed: true });
    i++;
  }
  while (j < m) {
    newRaw.push({ text: b[j], changed: true });
    j++;
  }

  if (totalChars > 0 && matchedChars / totalChars < 0.25) {
    return null;
  }

  const merge = (segs: InlineSegment[]): InlineSegment[] => {
    const out: InlineSegment[] = [];
    for (const s of segs) {
      const prev = out[out.length - 1];
      if (prev && prev.changed === s.changed) {
        prev.text += s.text;
      } else {
        out.push({ text: s.text, changed: s.changed });
      }
    }
    return out;
  };

  return { oldSegs: merge(oldRaw), newSegs: merge(newRaw) };
}

function annotateWordDiffs(lines: DiffLine[]): void {
  let i = 0;
  while (i < lines.length) {
    if (lines[i].kind !== "del") {
      i++;
      continue;
    }
    const delStart = i;
    while (i < lines.length && lines[i].kind === "del") i++;
    const delEnd = i;
    const addStart = i;
    while (i < lines.length && lines[i].kind === "add") i++;
    const addEnd = i;
    const pairs = Math.min(delEnd - delStart, addEnd - addStart);
    for (let k = 0; k < pairs; k++) {
      const delLine = lines[delStart + k];
      const addLine = lines[addStart + k];
      const res = computeWordDiff(delLine.text, addLine.text);
      if (res) {
        delLine.segments = res.oldSegs;
        addLine.segments = res.newSegs;
      }
    }
  }
}

function isFrontmatterLineText(text: string): boolean {
  const trimmed = text.trim();
  if (!trimmed) return true;
  if (FRONTMATTER_KEY_RE.test(trimmed)) return true;
  if (FRONTMATTER_INDENT_RE.test(text)) return true;
  return false;
}

function splitFrontmatterFromHunk(hunk: DiffHunk): DiffHunk[] {
  if (hunk.oldStart > 25 && hunk.newStart > 25) return [hunk];
  if (hunk.header.trim().startsWith("#")) return [hunk];

  const lines = hunk.lines;
  if (lines.length === 0) return [hunk];

  const startsAtOne = hunk.oldStart <= 1 || hunk.newStart <= 1;
  if (startsAtOne && lines[0].text.trim() === "---") {
    let closeIdx = -1;
    for (let i = 1; i < lines.length; i++) {
      if (lines[i].text.trim() === "---") {
        closeIdx = i;
        break;
      }
    }
    if (closeIdx > 0) {
      const fmLines = lines.slice(0, closeIdx + 1);
      const bodyLines = lines.slice(closeIdx + 1);
      const fmHasChanges = fmLines.some((l) => l.kind !== "ctx");
      const bodyHasChanges = bodyLines.some((l) => l.kind !== "ctx");
      const out: DiffHunk[] = [];
      if (fmHasChanges) {
        out.push({
          oldStart: hunk.oldStart,
          newStart: hunk.newStart,
          header: "",
          lines: fmLines,
          frontmatter: true,
        });
      }
      if (bodyHasChanges) {
        const firstBody = bodyLines[0];
        out.push({
          oldStart: firstBody?.oldNum ?? hunk.oldStart + closeIdx + 1,
          newStart: firstBody?.newNum ?? hunk.newStart + closeIdx + 1,
          header: hunk.header,
          lines: bodyLines,
          frontmatter: false,
        });
      }
      return out.length > 0 ? out : [hunk];
    }
  }

  let closeIdx = -1;
  for (let i = 0; i < lines.length; i++) {
    if (lines[i].text.trim() === "---") {
      closeIdx = i;
      break;
    }
  }
  if (closeIdx >= 0) {
    const before = lines.slice(0, closeIdx + 1);
    const after = lines.slice(closeIdx + 1);
    const beforeChanged = before.filter((l) => l.kind !== "ctx");
    if (beforeChanged.length > 0 && beforeChanged.every((l) => isFrontmatterLineText(l.text))) {
      const out: DiffHunk[] = [
        {
          oldStart: hunk.oldStart,
          newStart: hunk.newStart,
          header: "",
          lines: before,
          frontmatter: true,
        },
      ];
      if (after.some((l) => l.kind !== "ctx")) {
        const firstAfter = after[0];
        out.push({
          oldStart: firstAfter?.oldNum ?? hunk.oldStart + closeIdx + 1,
          newStart: firstAfter?.newNum ?? hunk.newStart + closeIdx + 1,
          header: hunk.header,
          lines: after,
          frontmatter: false,
        });
      }
      return out;
    }
  }

  const changed = lines.filter((l) => l.kind !== "ctx");
  if (changed.length > 0 && changed.every((l) => isFrontmatterLineText(l.text))) {
    return [{ ...hunk, frontmatter: true }];
  }

  return [hunk];
}

function parseUnifiedDiff(diffText: string): DiffFile[] {
  const rawLines = diffText.replace(/\r\n/g, "\n").split("\n");
  const files: DiffFile[] = [];
  let currentFile: DiffFile | null = null;
  let currentHunk: DiffHunk | null = null;
  let oldLine = 0;
  let newLine = 0;

  const ensureFile = (path: string): DiffFile => {
    if (!currentFile) {
      currentFile = {
        path,
        isNew: false,
        isDeleted: false,
        isBinary: false,
        added: 0,
        removed: 0,
        hunks: [],
      };
      files.push(currentFile);
    }
    return currentFile;
  };

  for (let idx = 0; idx < rawLines.length; idx++) {
    const line = rawLines[idx];
    if (idx === rawLines.length - 1 && line === "") break;

    if (line.startsWith("diff --git ")) {
      const m = /^diff --git a\/(.+?) b\/(.+)$/.exec(line);
      currentFile = {
        path: m ? m[2] : line.slice(11),
        isNew: false,
        isDeleted: false,
        isBinary: false,
        added: 0,
        removed: 0,
        hunks: [],
      };
      files.push(currentFile);
      currentHunk = null;
      continue;
    }

    if (line.startsWith("new file mode ")) {
      ensureFile("").isNew = true;
      continue;
    }
    if (line.startsWith("deleted file mode ")) {
      ensureFile("").isDeleted = true;
      continue;
    }
    if (line.startsWith("Binary files ") || line.startsWith("GIT binary patch")) {
      ensureFile("").isBinary = true;
      continue;
    }
    if (
      line.startsWith("index ") ||
      line.startsWith("old mode ") ||
      line.startsWith("new mode ") ||
      line.startsWith("similarity index ") ||
      line.startsWith("rename from ") ||
      line.startsWith("rename to ")
    ) {
      continue;
    }
    if (line.startsWith("--- ")) {
      const f = ensureFile("");
      const p = line.slice(4).trim();
      if (p === "/dev/null") {
        f.isNew = true;
      } else if (!f.path) {
        f.path = p.startsWith("a/") ? p.slice(2) : p;
      }
      continue;
    }
    if (line.startsWith("+++ ")) {
      const f = ensureFile("");
      const p = line.slice(4).trim();
      if (p === "/dev/null") {
        f.isDeleted = true;
      } else {
        f.path = p.startsWith("b/") ? p.slice(2) : p;
      }
      continue;
    }

    if (line.startsWith("@@ ")) {
      const f = ensureFile("");
      const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@\s?(.*)$/.exec(line);
      oldLine = m ? parseInt(m[1], 10) : 1;
      newLine = m ? parseInt(m[2], 10) : 1;
      currentHunk = {
        oldStart: oldLine,
        newStart: newLine,
        header: m ? m[3].trim() : "",
        lines: [],
        frontmatter: false,
      };
      f.hunks.push(currentHunk);
      continue;
    }

    if (line.startsWith("\\ No newline at end of file")) {
      continue;
    }

    if (!currentHunk) continue;
    const f = ensureFile("");

    if (line.startsWith("+")) {
      currentHunk.lines.push({
        kind: "add",
        text: line.slice(1),
        oldNum: null,
        newNum: newLine++,
      });
      f.added++;
    } else if (line.startsWith("-")) {
      currentHunk.lines.push({
        kind: "del",
        text: line.slice(1),
        oldNum: oldLine++,
        newNum: null,
      });
      f.removed++;
    } else if (line.startsWith(" ") || line === "") {
      currentHunk.lines.push({
        kind: "ctx",
        text: line.startsWith(" ") ? line.slice(1) : "",
        oldNum: oldLine++,
        newNum: newLine++,
      });
    }
  }

  for (const f of files) {
    const expanded: DiffHunk[] = [];
    for (const h of f.hunks) {
      annotateWordDiffs(h.lines);
      expanded.push(...splitFrontmatterFromHunk(h));
    }
    f.hunks = expanded;
  }

  return files;
}

interface DiffViewProps {
  diffText: string;
  showFileHeaders?: boolean;
  maxHeightClass?: string;
}

export const DiffView: React.FC<DiffViewProps> = ({
  diffText,
  showFileHeaders,
  maxHeightClass,
}) => {
  const [wrap, setWrap] = useState(true);
  const [mono, setMono] = useState(false);
  const [openMeta, setOpenMeta] = useState<Record<string, boolean>>({});

  const files = useMemo(() => {
    if (!diffText || !diffText.trim()) return [];
    return parseUnifiedDiff(diffText);
  }, [diffText]);

  const totals = useMemo(() => {
    let added = 0;
    let removed = 0;
    for (const f of files) {
      added += f.added;
      removed += f.removed;
    }
    return { added, removed };
  }, [files]);

  if (!diffText || !diffText.trim() || files.length === 0) {
    return (
      <div className="rounded-lg border border-[var(--border)] bg-[var(--surface-soft)] px-4 py-6 text-center text-xs text-[var(--tertiary)]">
        변경 없음
      </div>
    );
  }

  const displayFileHeaders = showFileHeaders ?? files.length > 1;

  const renderLine = (line: DiffLine, key: string) => {
    const isAdd = line.kind === "add";
    const isDel = line.kind === "del";
    const rowBg = isAdd
      ? "bg-emerald-500/10 border-l-2 border-l-emerald-500/70"
      : isDel
        ? "bg-red-500/10 border-l-2 border-l-red-500/70"
        : "border-l-2 border-l-transparent";
    const signColor = isAdd
      ? "text-emerald-700 dark:text-emerald-400 font-semibold"
      : isDel
        ? "text-red-700 dark:text-red-400 font-semibold"
        : "text-[var(--tertiary)]";
    const textColor = isAdd
      ? "text-emerald-950 dark:text-emerald-100"
      : isDel
        ? "text-red-950 dark:text-red-100"
        : "text-[var(--secondary)]";
    const sign = isAdd ? "+" : isDel ? "−" : " ";
    const mobileNum = isDel ? line.oldNum : (line.newNum ?? line.oldNum);

    return (
      <div
        key={key}
        className={`grid grid-cols-[2.25rem_1.25rem_minmax(0,1fr)] sm:grid-cols-[2.5rem_2.5rem_1.35rem_minmax(0,1fr)] items-baseline ${rowBg}`}
      >
        <span className="hidden sm:block select-none text-right pr-2 py-0.5 text-[11px] font-mono tabular-nums text-[var(--tertiary)]">
          {line.oldNum ?? ""}
        </span>
        <span className="sm:hidden select-none text-right pr-2 py-0.5 text-[11px] font-mono tabular-nums text-[var(--tertiary)]">
          {mobileNum ?? ""}
        </span>
        <span className="hidden sm:block select-none text-right pr-2 py-0.5 text-[11px] font-mono tabular-nums text-[var(--tertiary)]">
          {line.newNum ?? ""}
        </span>
        <span
          aria-hidden="true"
          className={`select-none text-center py-0.5 text-xs font-mono ${signColor}`}
        >
          {sign}
        </span>
        <div
          className={`py-0.5 pr-3 pl-1 ${textColor} ${
            mono ? "font-mono text-xs leading-[1.6]" : "text-[13px] leading-[1.65]"
          } ${wrap ? "whitespace-pre-wrap break-words" : "whitespace-pre"}`}
        >
          {line.segments ? (
            line.segments.map((seg, si) => {
              if (!seg.changed) return <React.Fragment key={si}>{seg.text}</React.Fragment>;
              if (isAdd) {
                return (
                  <mark
                    key={si}
                    className="bg-emerald-500/25 dark:bg-emerald-400/30 text-inherit rounded-[2px] px-[1px]"
                  >
                    {seg.text}
                  </mark>
                );
              }
              return (
                <del
                  key={si}
                  className="bg-red-500/25 dark:bg-red-400/30 text-inherit rounded-[2px] px-[1px] line-through decoration-red-500/70 dark:decoration-red-400/70"
                >
                  {seg.text}
                </del>
              );
            })
          ) : line.text ? (
            line.text
          ) : (
            "\u00A0"
          )}
        </div>
      </div>
    );
  };

  return (
    <div className="rounded-lg border border-[var(--border)] bg-[var(--surface-soft)] overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 border-b border-[var(--border)] bg-[var(--surface)]">
        <div className="flex items-center gap-2 text-xs tabular-nums">
          {totals.added > 0 && (
            <span className="font-mono font-medium text-emerald-700 dark:text-emerald-400">
              +{totals.added}
            </span>
          )}
          {totals.removed > 0 && (
            <span className="font-mono font-medium text-red-700 dark:text-red-400">
              −{totals.removed}
            </span>
          )}
          {displayFileHeaders && (
            <span className="text-[11px] text-[var(--tertiary)]">
              {files.length}개 파일
            </span>
          )}
        </div>
        <div className="flex items-center gap-1">
          <button
            type="button"
            aria-pressed={wrap}
            onClick={() => setWrap((v) => !v)}
            className={`inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium transition-colors ${
              wrap
                ? "bg-[var(--selected)] text-[var(--blue)]"
                : "text-[var(--secondary)] hover:bg-[var(--hover)]"
            }`}
          >
            <WrapText className="w-3 h-3" />
            <span>줄바꿈</span>
          </button>
          <button
            type="button"
            aria-pressed={mono}
            onClick={() => setMono((v) => !v)}
            className={`inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] font-medium transition-colors ${
              mono
                ? "bg-[var(--selected)] text-[var(--blue)]"
                : "text-[var(--secondary)] hover:bg-[var(--hover)]"
            }`}
          >
            <Code2 className="w-3 h-3" />
            <span>고정폭</span>
          </button>
        </div>
      </div>

      <div className={`overflow-x-auto thin-scroll ${maxHeightClass ?? ""}`}>
        <div className={wrap ? "w-full" : "min-w-full w-max"}>
          {files.map((file, fi) => {
            const bodyHunks = file.hunks.filter((h) => !h.frontmatter);
            const metaHunks = file.hunks.filter((h) => h.frontmatter);
            const metaKey = `${fi}:${file.path}`;
            const metaExpanded = openMeta[metaKey] ?? true;
            const metaAdded = metaHunks.reduce(
              (acc, h) => acc + h.lines.filter((l) => l.kind === "add").length,
              0
            );
            const metaRemoved = metaHunks.reduce(
              (acc, h) => acc + h.lines.filter((l) => l.kind === "del").length,
              0
            );

            return (
              <div
                key={`${file.path}-${fi}`}
                className={fi > 0 ? "border-t border-[var(--border)]" : ""}
              >
                {displayFileHeaders && (
                  <div className="flex items-center justify-between gap-2 px-3 py-1.5 bg-zinc-100/80 dark:bg-zinc-800/60 border-b border-[var(--border)] text-xs">
                    <span className="font-mono text-[var(--text)] truncate">{file.path}</span>
                    <span className="shrink-0 flex items-center gap-1.5 font-mono text-[11px] tabular-nums">
                      {file.isNew && (
                        <span className="text-emerald-700 dark:text-emerald-400">추가</span>
                      )}
                      {file.isDeleted && (
                        <span className="text-red-700 dark:text-red-400">삭제</span>
                      )}
                      {file.added > 0 && (
                        <span className="text-emerald-700 dark:text-emerald-400">+{file.added}</span>
                      )}
                      {file.removed > 0 && (
                        <span className="text-red-700 dark:text-red-400">−{file.removed}</span>
                      )}
                    </span>
                  </div>
                )}

                {file.isBinary ? (
                  <div className="px-4 py-3 text-xs text-[var(--tertiary)]">
                    바이너리 파일 변경
                  </div>
                ) : (
                  <>
                    {metaHunks.length > 0 && (
                      <div className="border-b border-[var(--border)]">
                        <button
                          type="button"
                          aria-expanded={metaExpanded}
                          onClick={() =>
                            setOpenMeta((prev) => ({ ...prev, [metaKey]: !metaExpanded }))
                          }
                          className="w-full flex items-center gap-1.5 px-3 py-1.5 text-[11px] text-[var(--secondary)] hover:bg-[var(--hover)] transition-colors text-left"
                        >
                          {metaExpanded ? (
                            <ChevronDown className="w-3.5 h-3.5 shrink-0 text-[var(--tertiary)]" />
                          ) : (
                            <ChevronRight className="w-3.5 h-3.5 shrink-0 text-[var(--tertiary)]" />
                          )}
                          <span>메타데이터 변경</span>
                          <span className="font-mono tabular-nums text-[var(--tertiary)]">
                            {metaAdded > 0 ? `+${metaAdded}` : ""}
                            {metaAdded > 0 && metaRemoved > 0 ? " " : ""}
                            {metaRemoved > 0 ? `−${metaRemoved}` : ""}
                          </span>
                        </button>
                        {metaExpanded && (
                          <div className="py-1 border-t border-[var(--border)]">
                            {metaHunks.map((h, hi) =>
                              h.lines.map((l, li) => renderLine(l, `m-${fi}-${hi}-${li}`))
                            )}
                          </div>
                        )}
                      </div>
                    )}

                    {bodyHunks.map((hunk, hi) => (
                      <div key={`h-${fi}-${hi}`}>
                        {(hi > 0 || hunk.oldStart > 1 || hunk.header) && (
                          <div className="px-3 py-1 text-[11px] text-[var(--tertiary)] bg-zinc-100/70 dark:bg-zinc-800/50 border-y border-[var(--border)] flex items-center gap-2">
                            <span className="font-mono tabular-nums shrink-0">
                              {hunk.newStart}행 부근
                            </span>
                            {hunk.header && (
                              <span className="truncate text-[var(--secondary)]">
                                {hunk.header}
                              </span>
                            )}
                          </div>
                        )}
                        <div className="py-1">
                          {hunk.lines.map((l, li) => renderLine(l, `b-${fi}-${hi}-${li}`))}
                        </div>
                      </div>
                    ))}
                  </>
                )}
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
};
