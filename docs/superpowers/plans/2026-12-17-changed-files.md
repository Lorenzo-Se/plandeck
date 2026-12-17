# A.4 Changed files per worktree Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `serve` lists every worktree of the repository with its changed files, read in the existing worktree poll, and shows them in the Branches popover.

**Architecture:** `internal/worktree` gains `Changes(dir)` (two read-only git calls) and unique labels. `internal/server` keeps a list of all worktrees next to the existing roadmap trees and reads their changes on every list poll. `roadmap.WorktreeInfo` becomes the entry per worktree that the view shows (A.2 later adds sessions to it).

**Tech Stack:** Go 1.x standard library, git CLI; React + TypeScript (Vite, shadcn/ui) in `web/`.

**Spec:** `docs/superpowers/specs/2026-12-17-changed-files-design.md`

## Global Constraints

- Every git call goes through `worktree.git` (sets `GIT_OPTIONAL_LOCKS=0`); nothing changes the repository.
- No file watcher; changes are read only on list polls (`listEvery`, every 2 s in `serve`).
- `next` and `check` stay roadmap-only; the merge takes only worktrees with a roadmap file, as today.
- At most 100 files per worktree in the model; `more` counts the rest.
- Unknown line counts (untracked, binary, no first commit) are `-1`.
- JSON lists are never `null` (`files: []`, `worktrees: []`).
- Code, comments and UI text in English.

## Review Focus

- A worktree removed between `git worktree list` and `git status`: no notice, no crash; it disappears on the next list. (Existing `TestEventsWorktreeRemoved` must stay green with the new list; Task 3 adapts it.)
- Paths with spaces or non-ASCII characters: `-z` output, no quoting. (Task 1 parse test uses `"a b/ä.txt"`.)
- A repository without a first commit: `git diff HEAD` fails, status still works, counts `-1`. (Task 1 test.)
- Two detached worktrees with the same folder name: labels differ, exclusion by label still targets one. (Task 2 test.)
- A single-worktree repository: the popover shows the base alone, no checkbox, no `0/0` counter. (Task 4, checked by hand.)

---

### Task 1: `worktree.Changes`

**Files:**
- Create: `internal/worktree/changes.go`
- Create: `internal/worktree/changes_test.go`

**Interfaces:**
- Produces:
  ```go
  type FileChange struct {
      Path    string `json:"path"`    // slash-separated, relative to the worktree root; for a rename the new path
      Status  string `json:"status"`  // "modified" | "added" | "deleted" | "renamed" | "untracked"
      Added   int    `json:"added"`   // lines; -1 when unknown
      Deleted int    `json:"deleted"` // lines; -1 when unknown
  }
  func Changes(dir string) ([]FileChange, error) // never nil on success; git's order
  ```

- [ ] **Step 1: Write the failing tests** in `changes_test.go`:
  - `TestParseStatus`: input `" M a.go\x00?? a b/ä.txt\x00R  new.go\x00old.go\x00D  gone.go\x00A  add.go\x00UU conflict.go\x00"` →
    `[{a.go modified} {a b/ä.txt untracked} {new.go renamed} {gone.go deleted} {add.go added} {conflict.go modified}]` with all counts `-1`.
  - `TestParseNumstat`: input `"3\t1\ta.go\x00-\t-\timg.png\x002\t0\t\x00old.go\x00new.go\x00"` → `map[string][2]int{"a.go": {3, 1}, "img.png": {-1, -1}, "new.go": {2, 0}}`.
  - `TestChanges` on a real repository (reuse `repo(t)` from `worktree_test.go`): in `feature`, append one line to `docs/roadmap.toml`, create untracked `notes.txt` → `[{docs/roadmap.toml modified 1 0} {notes.txt untracked -1 -1}]`; on `main` → `[]` (non-nil).
  - `TestChangesWithoutCommit`: `git init` in a temp dir, create `a.txt` → `[{a.txt untracked -1 -1}]`, no error.
  - `TestChangesOutsideRepo`: `Changes(t.TempDir())` returns an error.

- [ ] **Step 2: Run** `go test ./internal/worktree/` — Expected: FAIL (undefined `Changes`, `parseStatus`, `parseNumstat`).

- [ ] **Step 3: Implement** in `changes.go`:
  - `parseStatus(out []byte) []FileChange` for `git status --porcelain=v1 -z --untracked-files=all`: entries `XY path\0`; when X or Y is `R` or `C` the next `\0` field is the old path and is skipped. Status: `??` untracked; `R` in X or Y renamed; `A` in X added (`C` too); `D` in X or Y deleted; else modified. Counts `-1`.
  - `parseNumstat(out []byte) map[string][2]int` for `git diff HEAD --numstat -z`: `added\tdeleted\tpath\0`, or `added\tdeleted\t\0old\0new\0` for a rename (key: new). `-` counts become `-1`.
  - `Changes`: status via `git`; on error return it. Then `git diff HEAD --numstat -z`; if that fails (no HEAD), keep `-1`. Fill counts from the map by path.

- [ ] **Step 4: Run** `go test ./internal/worktree/` — Expected: PASS.

- [ ] **Step 5: Commit** `git add internal/worktree && git commit -m "worktree: changed files of a worktree from git status and numstat"`

### Task 2: Unique worktree labels

**Files:**
- Modify: `internal/worktree/worktree.go` (`parse`)
- Test: `internal/worktree/worktree_test.go`

**Interfaces:**
- Produces: `List` and `parse` return labels that differ whenever paths differ. Branch labels never change; a detached worktree whose folder name collides gets parent folders prepended, one per round, until unique (`milky-haven/plandeck`).

- [ ] **Step 1: Write the failing test** `TestParseUniqueLabels`: porcelain with `worktree /w/a/plandeck` (detached), `worktree /w/b/plandeck` (detached), `worktree /r/plandeck` with `branch refs/heads/plandeck` → labels `["a/plandeck", "b/plandeck", "plandeck"]`. Second case: `/x/a/p` and `/y/a/p`, both detached → `["x/a/p", "y/a/p"]`. `TestParsePorcelain` stays unchanged.

- [ ] **Step 2: Run** `go test ./internal/worktree/ -run Parse` — Expected: FAIL.

- [ ] **Step 3: Implement** in `parse`: remember which entries are detached (local slice), then loop: count labels; every detached entry whose label occurs more than once and has parent components left takes one more trailing path component (joined with `/`, from `filepath.ToSlash(path)`); stop when a round changes nothing.

- [ ] **Step 4: Run** `go test ./internal/worktree/` — Expected: PASS.

- [ ] **Step 5: Commit** `git commit -am "worktree: unique labels for detached worktrees with the same folder name"`

### Task 3: All worktrees with their changes in the model

**Files:**
- Modify: `internal/roadmap/model.go:25-29` (`WorktreeInfo`)
- Modify: `internal/server/server.go` (`Server`, `poll`, `listTrees`, `model`)
- Test: `internal/server/server_test.go`

**Interfaces:**
- Consumes: `worktree.Changes`, `worktree.FileChange` (Task 1), unique labels (Task 2).
- Produces (JSON as the view gets it):
  ```go
  // WorktreeInfo is one worktree of the repository: its changed files and, for one with a roadmap, whether the view includes it.
  type WorktreeInfo struct {
      Label    string                `json:"label"`
      Base     bool                  `json:"base"`     // the worktree serve runs in
      Roadmap  bool                  `json:"roadmap"`  // has the roadmap file, so the view can include it; false for the base
      Included bool                  `json:"included"` // Roadmap and not excluded
      Files    []worktree.FileChange `json:"files"`    // at most 100, never nil
      More     int                   `json:"more"`     // changed files beyond Files
  }
  ```
  `Model.Worktrees` lists every worktree, base first, then git's order; empty outside git.

- [ ] **Step 1: Adapt and add tests** in `server_test.go`, with a helper `labels(m roadmap.Model) []string`:
  - `TestEventsMergeWorktree`: worktrees are `main` (Base, !Roadmap, !Included, Files `[]`) and `feature` (Roadmap, Included, Files `[{docs/roadmap.toml modified ...}]`, compare Path and Status).
  - `TestEventsExclude`: `feature` has Roadmap true, Included false.
  - `TestEventsNewWorktreeAppears`: first event has `labels == ["main"]`.
  - `TestEventsWorktreeRemoved`: await `labels(m) == ["main"]` instead of `len == 0`.
  - New `TestEventsWorktreeWithoutRoadmap`: add a worktree, delete its `docs/roadmap.toml` (`os.Remove`), create `x.txt` in it → it appears with Roadmap false and Files containing `docs/roadmap.toml` deleted and `x.txt` untracked; the merge is unchanged (task a open, no notices).
  - New `TestEventsFilesCapped`: base with 105 untracked files → base entry has 100 Files and More 5.
  - `TestEventsSendsModelImmediately` stays (outside git: `[]`).

- [ ] **Step 2: Run** `go test ./internal/server/` — Expected: FAIL (new fields, base missing).

- [ ] **Step 3: Implement:**
  - `roadmap.WorktreeInfo` as above (roadmap imports `internal/worktree` for the type).
  - `Server` gains `all []entry` (written under `s.mu` in `poll`), `entry{label, path string; base bool; files []worktree.FileChange}`.
  - `listTrees` returns `(repo, []*tree, []entry)`: for every worktree from `worktree.List` (base included) call `worktree.Changes(wt.Path)` outside the lock; on error `files = []`. Order: base first, then the rest in git's order. Roadmap trees as today.
  - `model`: build `infos` from `s.all`; `Roadmap` = a tree exists whose worktree is that entry (match `tree.path` = `filepath.Join(entry.path, rel)`; keep a `root` field on `tree` if simpler); `Included` = Roadmap and not excluded; cap Files at 100, `More` = rest. The trees loop for branches and notices is unchanged.

- [ ] **Step 4: Run** `go test ./...` — Expected: PASS.

- [ ] **Step 5: Commit** `git add internal && git commit -m "serve: every worktree with its changed files in the model"`

### Task 4: Branches popover shows changed files

**Files:**
- Modify: `web/src/model.ts` (`WorktreeInfo`, new `FileChange`)
- Modify: `web/src/Branches.tsx`
- Modify: `web/src/App.tsx:66-69`

**Interfaces:**
- Consumes: the JSON of Task 3.
- Produces:
  ```ts
  export type FileChange = { path: string; status: "modified" | "added" | "deleted" | "renamed" | "untracked"; added: number; deleted: number } // -1 = unknown
  export type WorktreeInfo = { label: string; base: boolean; roadmap: boolean; included: boolean; files: FileChange[]; more: number }
  ```

- [ ] **Step 1: Implement:**
  - `App.tsx`: `included: w.roadmap && !excluded.includes(w.label)`.
  - `Branches.tsx`: render when `worktrees.length > 0`; the trigger counter `included/n` only when `n` (worktrees with `roadmap`) > 0. Popover hint: `Changed files per worktree. Check one to include its roadmap.` One row per worktree: a checkbox only when `roadmap` (else a spacer of the same width, so labels align), the label in mono (`base` adds a muted `(this)`), and on the right `clean` or `3 files · +120 −30` (sum of known counts; `files.length + more` files). Below, up to 5 lines `M path` (letters M A D R ?; mono, muted, truncated with `title`), then `+ N more` for the rest including `more`. Popover width `w-80`.
  - Comment at the top of `model.ts` still holds: types mirror the Go model.

- [ ] **Step 2: Verify** `npm --prefix web run build` — Expected: no TypeScript errors.

- [ ] **Step 3: Check by hand:** `go build -o /tmp/plandeck-a4 . && cd /Volumes/Projekte/lse/coding-projects/plandeck && /tmp/plandeck-a4 serve`; open the popover: `main` (this), `arctic-egret/plandeck`, `milky-haven/plandeck` with their changes, no checkboxes (their roadmaps are untracked). Screenshot for the review; stop the server.

- [ ] **Step 4: Commit** `git add web && git commit -m "web: changed files per worktree in the Branches popover"`

### Task 5: Docs

**Files:**
- Modify: `README.md` (section "Worktrees", the Branches bullet)

- [ ] **Step 1:** Change the Branches bullet to: `**Branches** in the header lists every worktree with its changed files (git status, refreshed every 2 s) and chooses which worktrees' roadmaps to include.`
- [ ] **Step 2: Run** `go test ./...` — Expected: PASS.
- [ ] **Step 3: Commit** `git commit -am "docs: changed files in the Branches popover"`
