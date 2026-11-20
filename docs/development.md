# Development

This repository builds the `ctm` executable. It is pure Go with no native dependencies. Git must be on PATH at runtime.

## Build and check

```sh
go build -o ctm ./cmd/ctm
gofmt -l cmd internal
go vet ./...
go test ./...
go install ./cmd/ctm
```

The browser check starts its own server on an isolated home and needs Playwright with Chromium:

```sh
NODE_PATH="$HOME/.local/lib/node_modules" CTM_BIN=./ctm node scripts/check-web.cjs
```

Set `CTM_CHROMIUM` to use an existing Chromium and `CTM_SHOTS` to a folder to keep screenshots.

Set `CTM_CHROMIUM` to use an existing Chromium, `CTM_SHOTS` to a directory to keep screenshots, and `CTM_KEEP=1` to keep the fixture home.

## Structure

- `cmd/ctm`: entry point and signal handling.
- `internal/cli`: Cobra commands and text/JSON rendering.
- `internal/ctm`: everything else.
  - `home`: home discovery, folders, the file lock, scopes, and the path rules that decide a document's layer.
  - `git`: the Git wrapper, pending changes, approved content, commit, restore, and diff.
  - `doc`: frontmatter, document parsing, and the approved view.
  - `memo`: memo creation, the read log, and search.
  - `task`: task documents and next-task choice.
  - `tidy`: the session-start summary and the tidy pass.
  - `review`: the review list, approve, reject, the decision log, and undo.
  - `skill`: the skill library, exposure links, and received sources.
  - `web`: the HTTP API and embedded viewer.
  - `builtin/`: the instructions that `setup`, `start`, `tidy start`, and `review start` print. `web/`: embedded viewer assets.

## How it works

Every command works directly on the home folder; there is no server process to start first and no index. Commands that write take a file lock under `.ctm/` so several agents can share one home.

The home is a Git repository and the commit is the unit of approval. `Home.Pending` is `git status` filtered to reviewed paths: Markdown under `notes/` and `memos/`, and everything under `skills/own/`. `Home.Load` builds the view agents read: a pending added file is left out, a pending modified or deleted file is served from `HEAD`. Commands that are themselves the accepted way to change something (`ctm memo`, `ctm task`, viewer edits, skill settings) commit their own paths right away.

Review decisions are commits marked with a `Ctm-Review` trailer, and the reason is the commit body. Approve commits the selected paths. Reject commits the proposal and then reverts it, so what was turned down stays readable and can be applied later. Undo reverts a decision's commit and records which one in a `Ctm-Undo` trailer; if the documents changed since, it fails and restores them. `Home.Decisions` reads this log. Rejecting a note also rejects the removal of the memos promoted into it, and a promoted memo's removal cannot be approved before its note.

ctm cannot tell sessions apart, so it does not enforce that the reviewer is a different session from the one that tidied. The printed instructions ask for a subagent, and the decision log is what lets a person catch a bad review afterwards.

Agents learn how to use ctm from command output, not from installed skills: `ctm start` ends with the memory rules, `ctm tidy start` with the tidy procedure, and `ctm review start` with the review checklist. The texts are in `internal/ctm/builtin`. They are read when they apply and always match the binary.

Search folds text with NFKC and lowercase, then scores each document by which query words it contains as substrings. This is adequate for Korean endings at the scale of one person's memory and keeps the tool free of models and indexes.

`.ctm/usage.jsonl` logs reads made through `ctm read`. A memo read less than 30 minutes after it was written does not count as reuse. `.ctm/tidy/<space>.json` holds a tidy pass: the memo list, decisions, and the content-line baseline that the result may not exceed. Both are ignored by Git; losing them loses no memory.

Received skill sources are plain clones under `skills/vendor/`, ignored by the home repository; `skills/skills.json` records their URLs and which skills are enabled. `SkillSync` creates and removes only symlinks that point into the home's `skills/` folder. Targets default to `~/.agents/skills`, `~/.claude/skills`, and `~/.gemini/config/skills`; tests set `CTM_SKILL_TARGETS`.

Checking received sources for new versions or in-place edits runs Git in each source, so it is not done on every read. `CheckSkillUpdates` runs when a source is added, removed, fetched, or resolved, when `ctm web` starts, and for `ctm review` and `ctm review start`; it saves the result in `.ctm/skill-updates.json`, which `SkillUpdates` reads. Lists read the approved versions of waiting documents with one `git cat-file --batch`, the overview counts documents by name only, and reading one document looks only at that path.

Skills are found by `SKILL.md` up to six folders deep in every source, so own skills can be grouped into folders. The viewer browses the library as folders (`skill-browse`, `skill-file`). Paths inside a received source must resolve inside it, so a link in a cloned repository cannot expose other files. Only own skills and their folders can be created, moved, or removed; a move is committed at once, is refused while anything under it waits for review, and keeps the skill's name, so its enabled state and links follow it. Empty folders are not recorded in Git.

The viewer's POST endpoints require an `X-CTM: 1` header, which a cross-site form cannot send.

## Verification

`internal/lint` fails on any comment in Go, JS, CSS, or HTML files other than Go directives (`//go:`).

Go tests cover path rules, memo limits, search, the approved view for added/modified/deleted notes, tasks, read counting, the tidy checks, review decisions (reasons, the log, memo and note coupling, undo, a failed undo, unrelated pending changes), skills (conflicts, replace, update, restore, fork, remove, browsing, reading files, folders and moves), the web API, and the CLI.

`scripts/check-web.cjs` covers the viewer in a real browser: overview, workspace lists, approved-only reading, approve/reject/approve-all, recent decisions and undoing them, editing and discard, search, delete, skill browse/read/add/conflict/update/copy/folders/move/remove, help, dark theme, 390px and 320px layouts, keyboard and focus.
