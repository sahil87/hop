---
description: "`internal/proc` security choke point (LookPath/Run/RunGraceful/RunCapture/RunInteractive/RunForeground; RunGraceful = SIGTERM+grace cancel), `internal/fzf` wrapper, `internal/update` shll delegation and Homebrew fallback, `internal/yamled` comment-preserving YAML edits (atomic, written through symlinks), `internal/scan` git invocation routing"
type: memory
---
# Wrapper Boundaries

How `hop` wraps external tools. Enforces Constitution Principle I (Security First) and Principle IV (Wrap, Don't Reinvent).

## `internal/proc` — the security choke point

All subprocess invocations in production code MUST go through `src/internal/proc/proc.go`. No production package outside `internal/proc/` may import `os/exec` directly. Verified by audit:

```
grep --include='*.go' --exclude='*_test.go' -rn '"os/exec"' src/internal/ src/cmd/
# → matches restricted to src/internal/proc/

grep --include='*.go' --exclude='*_test.go' -rn 'exec\.Command\b' src/
# → zero matches (only exec.CommandContext is permitted)
```

Test files (`*_test.go`) MAY use `os/exec` directly — to spawn the built binary in integration tests, or to set up local git fixtures (e.g., `git init --bare` for ad-hoc URL clone tests). The audits scope to non-test code.

One process is started outside `internal/proc`, and not by hop's own code: `shll telemetry flush`, which the shared telemetry library (`github.com/sahil87/shll/src/telemetry`, a dependency, so outside the audits above) starts detached after it records a use. Constitution Principle I names it as the only exception: a fixed, explicit argument slice, no shell, null input and output, no context or timeout from hop, and hop neither waits for it nor reads from it. See [cli/telemetry](/cli/telemetry.md).

### API

| Symbol | Signature |
|---|---|
| `LookPath(file string) (string, error)` | Searches `PATH` for `file` via `exec.LookPath`, mapping `exec.ErrNotFound` to `ErrNotFound` so callers stay outside `os/exec` (Constitution Principle I). Used by `internal/update` to probe for `shll`. |
| `Run(ctx, name, args...) ([]byte, error)` | Non-interactive. Captures stdout to bytes; stderr passes through to parent. On context cancellation the subprocess is SIGKILL'd (`exec.CommandContext` default). |
| `RunGraceful(ctx, name, args...) ([]byte, error)` | `Run` with **graceful** context cancellation: sets `cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }` and `cmd.WaitDelay = gracefulWaitDelay` so a cancelled context delivers **SIGTERM + a grace period** before Go escalates to a kill — never the default SIGKILL-first. Captures stdout; stderr passes through. For subprocesses that must not be hard-killed mid-transaction — `internal/update`'s captured `brew update` (mutates tap git state) and `brew info` both route through it. Unix-only signal semantics (Windows unsupported, Constitution § Cross-Platform Behavior). |
| `RunCapture(ctx, dir, name, args...) ([]byte, error)` | `Run` with an explicit `cmd.Dir`. Captures stdout, stderr passes through. Used by `internal/scan` for `git remote` / `git remote get-url` invocations scoped to a discovered repo's working tree (cmd.Dir is preferred over `git -C` so the subprocess sees the canonical cwd directly). |
| `RunInteractive(ctx, stdin io.Reader, name, args...) (string, error)` | Pipes stdin, captures stdout to string; stderr passes through. Used for fzf. |
| `RunForeground(ctx, dir, name, args...) (int, error)` | Runs a child with `cmd.Dir = dir` and stdin/stdout/stderr **inherited** from the parent. Returns the child's exit code on success (error nil); returns `(-1, ErrNotFound)` if the binary is missing; returns `(-1, err)` for other I/O / exec failures. The subprocess always inherits the parent's environment. When `dir` is `""`, the subprocess inherits the parent's working directory. Used by `hop <name> open` (with `dir = ""` — the verb forwards the path to wt as a positional arg rather than chdir'ing) and `internal/update`'s `brew upgrade` (called with `context.Background()` — no deadline, so brew is never SIGKILL'd mid-transaction). Tool-form (`hop <name> <tool>`) runs in the parent shell via the shim's `RUN_IN_PARENT` plan, not through the binary — it has no `RunForeground` call site (gyo0). |
| `var ErrNotFound` | Sentinel returned when the binary is not on PATH. Callers use `errors.Is(err, proc.ErrNotFound)` to produce install-hint messages. |
| `ExitCode(err) (int, bool)` | Helper to extract the child's exit code from an `*exec.ExitError` without callers needing to import `os/exec`. |

Every runner uses `exec.CommandContext(ctx, name, args...)` — never `exec.Command`, never shell strings. Callers supply the `context.Context` (with timeout for bounded non-interactive ops; `context.Background()` for fzf, `wt open`, and the foreground `brew upgrade` — cases where the user is at the keyboard / interacting with a menu / watching brew's own progress and can Ctrl-C). The cancel behavior differs by runner: `Run`/`RunCapture`/`RunInteractive`/`RunForeground` all take the `exec.CommandContext` default (SIGKILL on cancel); `RunGraceful` overrides it with SIGTERM + `WaitDelay` grace.

## `internal/fzf` — fzf wrapper

`Pick(ctx, lines []string, query string) (string, error)`:

- Joins `lines` with `\n` and pipes via stdin to `fzf`.
- Argv built by `buildArgs(query)`: `--query <q>` (omitted when empty), then `--select-1 --height 40% --reverse --with-nth 1 --delimiter '\t'`.
- All exec goes through `proc.RunInteractive` — no direct `os/exec`.
- A package-level `var runInteractive = proc.RunInteractive` provides a test seam for asserting argv composition without spawning fzf.
- Errors propagate directly; callers `errors.Is(err, proc.ErrNotFound)` to detect missing fzf.

Why a dedicated package: the invocation is non-trivial (multiple flags, stdin piping, query prefill) and used by 5+ subcommands. Worth one file.

## `internal/update` — `shll` delegation and Homebrew fallback

`Run(currentVersion string, skipBrewUpdate bool, out, errOut io.Writer) error`:

- Classifies install origin via `isShllManaged()` (inspecting both `os.Executable()` and `filepath.EvalSymlinks` for `/shll/libexec/`, `/shll/bin/`, or `$SHLL_HOME/{libexec,bin}/`) and `isBrewInstalled()` (`/Cellar/` in the symlink-resolved path). Dev builds outside both paths print a manual-update hint to `out` and return `nil` (exit 0).
- When `shllManaged || brewInstalled` and `proc.LookPath("shll")` succeeds, delegates foreground to `shll update hop` via `proc.RunForeground(context.Background(), "", shllPath, "update", "hop")` (migrating Homebrew installs when `shll` is present). `skipBrewUpdate` is a silent no-op on this path. Non-zero exit codes return `*ExitError{Code: code}`, which `cmd/hop/update.go` translates to `&errExitCode{code}` without printing a duplicate error line.
- When `shll` is absent from `PATH` and `brewInstalled` is true, runs the standalone Homebrew fallback: refreshes the tap index (`brew update --quiet`, `brewUpdateTimeout` = 10-minute generous bound via `proc.RunGraceful`, skipped when `skipBrewUpdate` is true), queries `brew info --json=v2 sahil87/tap/hop` (`brewInfoTimeout` = 30s via `proc.RunGraceful`), short-circuits on matching normalized versions, and runs unbounded foreground `brew upgrade sahil87/tap/hop` via `proc.RunForeground` (`context.Background()`).
- When `shll` is absent from `PATH` and `shllManaged && !brewInstalled`, writes `hop update: shll not found on PATH (required to update a shll-managed install).` to `errOut` and returns `proc.ErrNotFound`.
- All `PATH` lookups and subprocess invocations (`shll` and `brew`) route through `internal/proc` (Constitution Principle I).

**Brew-handling timeout policy** (shll update standard's brew-handling clause): on the Homebrew fallback path, brew must never be SIGKILL'd mid-transaction — a kill landing between `brew unlink` and `brew link` corrupts the keg. The mutating calls route through `proc.RunGraceful` (SIGTERM + grace), and the foreground `brew upgrade` carries no bound at all (inherited stdio, user-initiated Ctrl-C is the only interruption). `brew update` gets a generous 10-minute graceful bound; the read-only `brew info` keeps a short 30s graceful bound.

Stream routing — `out` and `errOut` receive **only the wrapper messages this package emits** (manual-update hints, Homebrew fallback status lines, error hints). Subprocess stdout/stderr from `shll` and `brew` is owned by `internal/proc` (`proc.RunGraceful` pipes stderr to `os.Stderr`; `proc.RunForeground` inherits all three streams). Production callers pass `os.Stdout` / `os.Stderr` to keep both consistent.

Error contract — missing `shll` (on a `shll`-managed install) or missing `brew` (on the Homebrew fallback) writes a single hint line to `errOut` and returns `proc.ErrNotFound`; `cmd/hop/update.go` converts `proc.ErrNotFound` to `errSilent` so `translateExit` does not print a second error line. Non-zero exit codes from `shll update hop` return `*ExitError` and propagate through `&errExitCode`.

Formula name: **`sahil87/tap/hop` (fully qualified)** to dodge a name collision with the Homebrew core `hop` cask (an HWP document viewer).

## `internal/yamled` — comment-preserving YAML write-back

`AppendURL(path, group, url string) error`:

- Reads the file, parses to `*yaml.Node`, navigates `repos.<group>`, appends a new scalar to either the sequence body (flat group) or the `urls:` child sequence (map-shaped group), marshals, and writes back via temp file + `os.Rename` (atomic on the same filesystem).
- **Symlinks are written through.** Every writer (`AppendURL`, `RemoveURL`, `EnsureGroup`, `MergeScan`) ends in the unexported `atomicWrite`, which resolves the path with `filepath.EvalSymlinks` before creating the temp file. The temp file therefore lands beside the link's target, the rename replaces the target, and the link stays in place — a `hop.yaml` symlinked into a dotfiles repo stays linked. If resolution fails, the path is used as given. If the target's directory is not writable, the write fails with the `yamled: create temp in <dir>` error and neither the link nor the target changes; there is no fallback to writing beside the link.
- Comments are preserved by the yaml.v3 round-trip. **Indentation is normalized to yaml.v3 defaults** — comment preservation is the contract, byte-perfect formatting is not.
- `ErrGroupNotFound` is a sentinel wrapped via `%w` when the named group is absent. Detect via `errors.Is(err, yamled.ErrGroupNotFound)`.

Why a dedicated package separate from `internal/config`: `config` validates and consumes; `yamled` produces a node tree, navigates, mutates, writes. Different responsibilities — `config` is the schema validator; `yamled` is a node-level mutator. Either can be tested independently.

## `internal/scan` — directory walk + repo classification

`Walk(ctx, root, opts) ([]Found, []Skip, error)`:

- Stack-based DFS with `(path, depth)` frames. Depth-bounded; symlinks followed with `(device, inode)` loop dedup (`syscall.Stat_t` keys). Each `Found.Path` is `filepath.EvalSymlinks`-resolved (canonical).
- Classifies each candidate dir via first-match-wins (`classifyDir`): worktree (`.git` is a regular file) → bare repo (HEAD + config + objects/, no `.git`) → normal repo (`.git` is a directory) → plain dir (recurse). `ReasonSubmodule` is part of the public Skip enum but never emitted — the no-descent invariant ("never enqueue children of a registered repo") makes nested `.git` dirs unreachable through DFS.
- All `git` invocations route through `Options.GitRunner`, which production binds to `internal/proc.RunCapture` (Constitution Principle I). Tests inject a fake `GitRunner` so no real `git` subprocess spawns. Each invocation gets a 5-second `context.WithTimeout`.
- The package is **UI-free**: knows about repos and skips, knows nothing about groups, slugify, conflict resolution, YAML, or stderr UX. The CLI layer (`cmd/hop/config_add.go`'s `runAdd`, with shared plan-building helpers in `cmd/hop/config_scan.go`) handles those concerns.

Why a dedicated package: discovery is non-trivial (DFS + inode dedup + classifier + git invocation), benefits from isolated unit tests with an injected `GitRunner`, and slots cleanly alongside `internal/yamled` and `internal/update` as a per-feature internal package. See [config/add-register](/config/add-register.md) for the per-rule details.

## What is NOT wrapped

Per Constitution Principle IV ("Wrap, Don't Reinvent") — wrap external tools, but don't over-package:

| External call | Where | Why no wrapper package |
|---|---|---|
| `git clone`, `git pull`, `git pull --rebase`, `git push` | `cmd/hop/clone.go`, `cmd/hop/pull.go`, `cmd/hop/sync.go` each call `proc.RunCapture(ctx, path, "git", ...)` (or `proc.Run` for clone) inline | Each call site is one line; `internal/proc.RunCapture` already enforces the cmd.Dir + argv-slice contract. A dedicated `internal/git/` package would be a thin pass-through that adds an indirection without containing logic. Promote later if a verb composes more git operations (e.g., a `status`-then-`fetch` flow that benefits from a single function boundary). |
| YAML parsing | `internal/config/config.go` calls `yaml.Unmarshal` directly into `*yaml.Node` | `gopkg.in/yaml.v3` already is the wrapper. |
| tool-form child exec | **none — the shim runs it** | Tool-form runs in the parent shell via the shim's `RUN_IN_PARENT` plan (`cd -- <path>; shift; "$@"`) — there is no Go-side exec to wrap; the binary only classifies and resolves a path (gyo0). |
| `wt open` invocation | `cmd/hop/open.go::runOpen` calls `proc.RunForeground(ctx, "", "wt", "open", repo.Path)` inline | Single operation; the binary is a transparent passthrough — the cd-handoff and env setup live in the shim, not the binary. A dedicated `internal/wt/` package would have nothing to encapsulate (one `RunForeground` call). |
| `wt list --json` invocation | `cmd/hop/wt_list.go::defaultListWorktrees` calls `proc.RunCapture(ctx, repoPath, "wt", "list", "--json")` and unmarshals into `[]WtEntry`. Used by `resolve.go::resolveWorktreePath` (single-worktree path resolution for the `<name>/<wt>` grammar suffix), `ls.go::runLsTrees` (fan-out for `hop ls --trees`), and `repo_completion.go` (both the post-slash `completeWorktreeCandidates` and the root-only pre-slash eager branch in `completeRepoNames` — odle). | Three distinct features, four call sites — same "promote later" rationale as `internal/git/`. Logic is a thin `RunCapture` + JSON unmarshal; a dedicated `internal/wt/` package would add an indirection without containing logic. The helper lives in `cmd/hop/` as a package-level `var listWorktrees = defaultListWorktrees` seam (mirroring `internal/fzf/fzf.go::runInteractive`) so tests inject fakes without spawning a real `wt`. Promote to `internal/wt/` if a fourth distinct feature emerges (e.g. a verb that needs `wt list --json` to drive new logic, not another consumer of the same single-shot-and-filter pattern). |

## `wt` integration (`cmd/hop/open.go` + shim)

`hop <name> open` delegates to `wt open <path>` for app detection, menu selection, and launching. wt is a **runtime-probed optional tool** — there is no Homebrew formula `depends_on`, so `brew install sahil87/tap/hop` does not pull it; when wt is absent, the delegating surfaces fail fast with the `wtMissingHint` line, which carries the install command (`brew install sahil87/tap/wt`) — see [`build/release-pipeline`](/build/release-pipeline.md) and [`cli/subcommands`](/cli/subcommands.md).

The binary is a transparent passthrough: it resolves the repo and `exec`s `wt open <path>` via `proc.RunForeground(ctx, "", "wt", "open", repo.Path)` with stdio fully inherited. **All env-var orchestration lives in the shell shim**, not the binary. This keeps the binary trivial (~20 lines) and respects the rule that interactive subprocesses can't multiplex stdout with a return-value channel.

**Unified `WT_CD_FILE` cd-channel (gyo0)**: `open` is classified as `PASSTHROUGH` by `--shim-plan`, and the shim's **inlined PASSTHROUGH arm** (inlined into `hop()` for partial-capture immunity — 1x1u; see [package-layout § single self-contained hop()](/architecture/package-layout.md#posixinit-is-a-single-self-contained-hop--partial-capture-immunity)) exports `WT_CD_FILE` on **every** passthrough invocation (not just `open`). One env var crosses the shim→wt boundary (the binary is a passive carrier — it's set on the shim's `command hop "$@"` invocation prefix-style, hop's process inherits it, and wt sees it via the parent env):

| Env var | Lifecycle | Purpose |
|---|---|---|
| `WT_CD_FILE` | the PASSTHROUGH arm creates a temp file via `mktemp -t hop-cd.XXXXXX`, exports its path on the `command hop "$@"` line, reads the file after the command exits, removes it via `rm -f` | wt writes the resolved repo path to this file iff the user picks "Open here"; for any other menu choice (editors, terminals, file managers) wt leaves the file empty. The shim reads the file with `[[ -s "$cdfile" ]]` and `cd -- "$target"` if non-empty (and the command exited 0). The **same channel** is reused by `hop clone <url>`, whose `writeCDTarget` writes the landed path to `WT_CD_FILE` when set. |

**Wrapper env vars**: the shim does NOT export `WT_WRAPPER=1` — the cd side-channel is only `WT_CD_FILE` (gyo0). It DOES export the hop-specific `HOP_WRAPPER=1` (1x1u), which the binary reads to suppress its shell-only hints (NOT a wt-boundary concern — see [cli/subcommands § HOP_WRAPPER hint suppression](/cli/subcommands.md#hop_wrapper--shell-only-hint-suppression) and [cli/agent-non-interactive-usage](/cli/agent-non-interactive-usage.md)). (If wt prints its "Open here requires the shell wrapper" hint in some configs, that is wt's own surface, not something hop suppresses.)

**Why temp file (not stdout capture)**: wt's app menu is interactive and renders to stdout. Capturing stdout with `$(...)` would swallow the menu and leave the user staring at a blank prompt while wt blocks on stdin. The temp file is a side-channel that keeps wt's stdio fully connected to the user's terminal. This single channel serves all three path-handoffs (gyo0): `where` prints to stdout for scripts (file stays empty, no cd); `open` and `clone <url>` route their cd-target through `WT_CD_FILE`.

**Path-arg, not chdir**: hop passes the resolved repo path to wt as a positional arg (`wt open <path>`) rather than chdir'ing first. wt has a "path-first" branch that opens the app menu when called with an existing-directory arg; chdir'ing into a main-repo cwd would instead trigger wt's worktree-selection menu (which is wrong for hop's use case — hop wants to open the directory, not pick a worktree underneath it).

**Why no `internal/wt` wrapper package**: the binary's call site is one `proc.RunForeground` line; there's nothing to encapsulate. The env-orchestration that *would* warrant a wrapper lives in the shim (shell, not Go). If hop grows additional wt-delegating verbs that share Go-side env construction (none planned), promote then.

**Direct binary invocation** (no shim, e.g., `/path/to/hop webapp open`): the binary still execs `wt open <path>` correctly. wt's interactive menu reaches the user's terminal. Picking "Open here" with no `WT_CD_FILE` set falls through to wt's own `cd -- '<path>'` printout + `wt shell-setup` install hint — that's wt's contract, surfacing transparently.

## `wt list --json` integration (`cmd/hop/wt_list.go`)

`wt list --json` is the second wt subcommand hop invokes from Go (alongside `wt open`). It supports the `hop <name>/<wt-name>` grammar suffix and the `hop ls --trees` flag (7eab). The invocation is a thin `proc.RunCapture` + JSON unmarshal — no env-var orchestration, no interactive stdio, no cd-handoff (those concerns belong to `open.go` and the shim).

### Contract

```go
const wtListTimeout = 5 * time.Second

type WtEntry struct {
    Name      string `json:"name"`
    Branch    string `json:"branch"`
    Path      string `json:"path"`
    IsMain    bool   `json:"is_main"`
    IsCurrent bool   `json:"is_current"`
    Dirty     bool   `json:"dirty"`
    Unpushed  int    `json:"unpushed"`
}

var listWorktrees = defaultListWorktrees

func defaultListWorktrees(ctx context.Context, repoPath string) ([]WtEntry, error) {
    ctx, cancel := context.WithTimeout(ctx, wtListTimeout)
    defer cancel()
    out, err := proc.RunCapture(ctx, repoPath, "wt", "list", "--json")
    if err != nil {
        return nil, err
    }
    return unmarshalWtEntries(out)
}
```

| Aspect | Value / rationale |
|---|---|
| Subprocess routing | `proc.RunCapture(ctx, repoPath, "wt", "list", "--json")` — Constitution Principle I (no direct `os/exec` outside `internal/proc/`). `cmd.Dir = repoPath` runs wt in the resolved repo's main checkout so wt discovers worktrees via `.git/worktrees/`. |
| Per-call timeout | 5 seconds, set via `context.WithTimeout` inside `defaultListWorktrees`. Matches `internal/scan`'s precedent for `git remote` invocations. wt list is a local op (reads `.git/worktrees/`) with no network round-trip, so 5s is generous. |
| JSON unmarshal | `encoding/json` default — `[]WtEntry` with `json` tags matching wt's documented schema. Unknown fields are silently ignored (no `DisallowUnknownFields`) so future wt schema additions don't break hop. Unmarshal failures are wrapped with `fmt.Errorf("wt list: %w", err)` so callers can route the error through the `hop: wt list: <err>` stderr line without further wrapping. |
| Test seam | Package-level `var listWorktrees = defaultListWorktrees` in `wt_list.go` — exactly the seam pattern used by `internal/fzf/fzf.go::runInteractive`. Tests swap `listWorktrees` to inject canned `[]WtEntry` or trigger error paths without needing a real `wt` binary on PATH. |
| Error surfaces | `proc.ErrNotFound` (wt missing on PATH — callers match via `errors.Is` to produce `wtMissingHint`); JSON unmarshal errors wrapped with `wt list:` prefix; any other subprocess error returned verbatim. All four wt-list error wordings (uncloned-with-`/`, wt missing, malformed JSON, no-such-worktree) are formatted by the callers (`resolveWorktreePath` and `runLsTrees`), not by `defaultListWorktrees` itself. |

### Call sites

- `resolve.go::resolveWorktreePath` — single-worktree lookup invoked by `resolveByName`'s `/`-suffix branch. Resolves `hop <name>/<wt> where`, `hop <name>/<wt> open`, the `CD`/`RUN_IN_PARENT` plans for `hop <name>/<wt>` (bare cd and tool-form), and the `pull`/`push`/`sync` batch verbs on a `<name>/<wt>` selection.
- `ls.go::runLsTrees` — fans `wt list --json` across every cloned repo in `hop.yaml` source order for the `hop ls --trees` flag. Per-row failures degrade gracefully as inline `(wt list failed: <err>)` rows; the FIRST `proc.ErrNotFound` aborts the run with `wtMissingHint`.

### Why no `internal/wt/` package

Two call sites is below the threshold for a dedicated wrapper package — same "promote later" rationale as `internal/git/`'s non-creation (which has more call sites than this and still stays inline). The helper is a thin `RunCapture` + JSON unmarshal; extracting to `internal/wt/` would add an indirection without containing logic. The `cmd/hop/wt_list.go` location keeps the `WtEntry` type next to its only consumers (`resolveWorktreePath` and `runLsTrees`) and keeps the test seam in the same package as the tests that swap it. Promote to `internal/wt/` if a third call site emerges (e.g., a future `hop wt-status`-shaped verb).

### Why no env-var orchestration

Unlike `wt open` (whose cd-target rides the shim's unified `WT_CD_FILE` channel for the "Open here" handoff), `wt list --json` is a pure read — no shell-mutation side channel, no interactive stdio, no orchestration needed. The hop side is just `RunCapture` and unmarshal; no shim changes were required for this surface.

## Composability primitives

The composability primitives under the selection-first grammar (gyo0):

- **`hop <name> where`** — path resolver. Stdin/stdout-friendly: `cd "$(hop webapp where)"` works as a shell composition (and is the scriptable fallback for callers that bypass the shim). Reached via the `PASSTHROUGH` plan so it stays a real binary command printing to stdout. The selection-first grammar puts the repo first (there is no top-level `hop where <name>`).
- **Tool-form `hop <name> <tool>...`** — exec-in-context, owned by the **shell**, not the binary (gyo0). The `--shim-plan` classifier returns `RUN_IN_PARENT\n<path>` and the shim runs `cd -- <path>; shift; "$@"`, executing the user's already-parsed words in the parent shell — the binary never execs the child. Because the shim runs the user's literal words, aliases and shell functions resolve (a binary exec could not honor them).

The `pull`/`push`/`sync` batch verbs (action tokens; gyo0) compose a third primitive — `resolveTargets` (`cmd/hop/resolve.go`) — which wraps `resolveByName` with an `--all`/name-or-group rule order so the verbs can take a single repo, a worktree, a group, or `--all` from the same selection slot (`runBatchVerb` in `batch_verb.go`). Future batch-friendly verbs build on `resolveTargets` rather than each re-implementing the rule order. Path resolution stays on `where` (binary) and the `CD`/`RUN_IN_PARENT` plans (shim).

## Security guarantees

1. **`exec.CommandContext` everywhere** — kernel never sees a shell string; argv is an explicit slice.
2. **User input passes as args, not shell tokens** — repo names from `hop.yaml` reach `git clone` via `proc.Run("git", "clone", url, path)`; fzf queries reach fzf as `--query <q>` (a single arg) and the candidate list is on stdin.
3. **`--shim-plan` is not an injection surface** (gyo0) — the classifier never execs the user's action; it emits only the fixed 3-keyword vocabulary plus a resolved path used as a quoted `cd` operand. The shim runs the user's **already-parsed** `"$@"` (`RUN_IN_PARENT`) and **never `eval`s** binary stdout, so binary output is never re-parsed as code.
4. **No `sh -c`, no `bash -c`, no command-string interpolation anywhere in production code.**
5. **Atomic file writes** — `internal/yamled` uses temp file + rename in the same directory as the file being replaced (the symlink-resolved target), preserving the original on rename failure.

## Design Decisions

### Config writes resolve symlinks, then temp-file + rename beside the target

**Decision**: `yamled.atomicWrite` calls `filepath.EvalSymlinks(path)` first and, on success, uses the resolved path for the mode stat, the temp file's directory, and the rename.

**Why**: `rename(2)` onto a symlink replaces the link itself. `hop config init` tells users to symlink `~/.config/hop/hop.yaml` into their dotfiles, and the config has a single fixed path, so a symlink is the only sync mechanism hop offers. Resolving first keeps the temp-file + rename atomicity while writing to the real file.

**Rejected**: (a) Telling users to symlink the whole `~/.config/hop` directory — a workaround in the user's dotfiles tooling that contradicts hop's own file-level tip. (b) A non-atomic in-place write through the link (`os.WriteFile`) — a crash mid-write could leave a truncated `hop.yaml`.

*Introduced by*: 261205-kvqm-write-through-symlinked-config

### Graceful cancel is a new `proc.RunGraceful` function

**Decision**: Expose graceful (SIGTERM + grace) cancellation as a new `RunGraceful(ctx, name, args...)` runner alongside `Run`/`RunCapture`/`RunCaptureBoth`/`RunForeground`/`RunInteractive`, rather than as an option or flag on `Run`.

**Why**: `internal/proc`'s surface is one function per execution mode with a fixed positional signature. A sixth runner reads consistently against that shape; an options struct or variadic flag on `Run` would be the package's first and only such parameter, diverging from the established form for a single caller.

**Rejected**: `proc.Run(ctx, name, args..., WithGracefulCancel())` — functional options on a variadic-args signature are awkward in Go and inconsistent with the package's existing per-mode runners.

*Introduced by*: 260719-g94r-shll-update-version-shell-init-conformance

### Grace period is an unexported package var, not a const or parameter

**Decision**: The escalation grace period is `var gracefulWaitDelay = 20 * time.Second` — an unexported package-level var in `proc.go`, set on `cmd.WaitDelay`.

**Why**: A swappable var is the codebase's established test-seam pattern (`internal/fzf.runInteractive`, `cmd/hop.listWorktrees`, `update.brewRun`). The escalation-after-grace test shortens it to milliseconds so it runs fast; a const could not be swapped, and a parameter would push a policy knob to every call site when both production callers want the same value.

**Rejected**: A `grace time.Duration` parameter on `RunGraceful` — surfaces a knob no caller needs to vary.

*Introduced by*: 260719-g94r-shll-update-version-shell-init-conformance

### Typed `update.ExitError` for delegated exit-code passthrough

**Decision**: Export `ExitError{Code int}` in `internal/update` and translate it to `&errExitCode{code}` in `cmd/hop/update.go`.

**Why**: Keeps `internal/update` decoupled from cobra/`main` sentinels while returning `shll update hop`'s exact exit code without printing a duplicate error message after `shll` already wrote to stderr.

**Rejected**: Returning `fmt.Errorf("shll update exited with code %d", code)` — collapses all non-zero exit codes to `1` and double-prints an error line on stderr.

*Introduced by*: 261216-cxyg-delegate-update-to-shll-and-checksums

### Dual raw and symlink-resolved path check for `isShllManaged`

**Decision**: Inspect both `os.Executable()` and `filepath.EvalSymlinks` against `/shll/libexec/`, `/shll/bin/`, and (when set) `$SHLL_HOME/libexec/` and `$SHLL_HOME/bin/`.

**Why**: `shll` installs `bin/hop` as a symlink into `libexec/hop/<ver>/hop` and supports `SHLL_HOME` overrides for custom roots and tests; inspecting both paths catches standard XDG installs, custom `SHLL_HOME` roots, and direct `bin/` installs without false positives on `/Cellar/` or dev builds.

**Rejected**: Checking only `filepath.EvalSymlinks` against a hardcoded `$HOME/.local/share/shll/` prefix — breaks under `XDG_DATA_HOME` or `SHLL_HOME` overrides.

*Introduced by*: 261216-cxyg-delegate-update-to-shll-and-checksums
