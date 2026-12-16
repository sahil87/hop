---
description: "`src/cmd/hop/` + `src/internal/<pkg>/`, cobra wiring and `main` exiting through `runWithPing`, pre-cobra `--shim-plan` classifier (`shim_plan.go`), batch-verb action tokens (`batch_verb.go`), `help_dump.go` cobra-tree producer, `serve_stdio.go` hidden NDJSON v1 worker, telemetry dependency, conventions"
type: memory
---
# Package Layout

How the Go source tree is organized for the `hop` binary. Module path is `github.com/sahil87/hop`. The module is rooted at `src/go.mod`, not the repo root.

## Tree

```
src/
├── go.mod                        # module github.com/sahil87/hop, go 1.22; deps cobra, yaml.v3, golang.org/x/term, shll telemetry
├── go.sum
├── cmd/hop/                      # one cobra entrypoint
│   ├── main.go                   # entrypoint (exits once, through runWithPing) + translateExit (incl. errNoTTY→3) + extractShimPlan (pre-cobra --shim-plan dispatch)
│   ├── telemetry.go              # runWithPing (usage-ping wrapper around both exit paths) + pingArgs/spellOutVersionFlag (which typed words the shared telemetry library classifies)
│   ├── root.go                   # newRootCmd, rootLong help text, AddCommand wiring, runRoot (selection-first grammar) + runPluralSelection
│   ├── shim_plan.go              # hidden --shim-plan classifier — runShimPlan/classifySingular/classifyPlural/emitCD/emitRunInParent, protocol keyword consts, batchVerbs set, isBinaryVerb/isKnownSubcommand/isConfiguredGroupName
│   ├── batch_verb.go             # runBatchVerb — selection-first entry for the pull/push/sync action tokens; resolveTargets → existing pull/push/sync runners
│   ├── resolve.go                # shared loadRepos/resolveOne/resolveByName/buildPickerLines + resolveTargets/resolveMode/hasConfiguredGroup (name-or-group resolver for the batch verbs)
│   ├── repo_completion.go        # completeRepoNames, completeWorktreeCandidates, completeCloneArg (cobra ValidArgsFunctions)
│   ├── clone.go, ls.go
│   ├── pull.go                   # pullSingle/pullBatch/pullOne + lastNonEmptyLine (runner logic only; no cobra factory — gyo0)
│   ├── push.go                   # pushSingle/pushBatch/pushOne (runner logic only; no cobra factory — gyo0)
│   ├── sync.go                   # syncSingle/syncBatch/syncOne + mentionsConflict + defaultSyncCommitMessage (runner logic only; no cobra factory — gyo0)
│   ├── open.go                   # runOpen — execs `wt open <path>` (PASSTHROUGH passthrough; shim owns the cd-handoff)
│   ├── shell_init.go             # posixInit (shared zsh+bash protocol-interpreter shim, hard-codes zero subcommand names) — a SINGLE self-contained hop() (PASSTHROUGH body inlined; no _hop_passthrough sibling), exports HOP_WRAPPER=1; + cobra GenZshCompletion / GenBashCompletionV2 at runtime
│   ├── tty.go                    # isTTY seam (term.IsTerminal on stdin), errNoTTY sentinel, noTTYHint stderr line (1x1u)
│   ├── config.go                 # config parent + nested init/where/scan/print factories; also wires the HIDDEN config add/config rm aliases
│   ├── config_scan.go            # shared plan-building helpers for `hop add`: validateConfigDir, buildScanPlan, slugify, conflict resolution, scanPlanSummary (no `config scan` cobra command — w2bj)
│   ├── config_add.go             # canonical `hop add <dir>` (newAddCmd) + hidden alias `hop config add` (newConfigAddCmd), both backed by the shared runAdd(cmd, cmdName, arg, opts) — flags -r/-p/--depth/-g; single-dir (scan.ClassifyOne) or recursive (scan.Walk) discovery + buildScanPlan/buildForcedGroupPlan + MergeScan/RenderScan; addPrintHeader/emitAddSummary
│   ├── config_rm.go              # canonical `hop rm [<name>]` (newRmCmd) + hidden alias `hop config rm` (newConfigRmCmd), both backed by the shared runRm(cmd, cmdName, stale, name) — fzf picker (pickOne seam) + path-column map-back, OR resolveByName for the positional path, then the shared removeRepo → yamled.RemoveURL
│   ├── help_dump.go              # hidden `hop help-dump` producer — Doc/Node structs, cobra-tree walk, buildHelpDoc(cmd.Root())
│   ├── serve_stdio.go            # hidden `hop serve --stdio` NDJSON v1 worker — banner, bounded 16 MiB line reader, os.Pipe stdio capture, per-request dir/env/timeout isolation, panic containment
│   ├── skill.go                  # visible `hop skill` — newSkillCmd writes the embedded skill.md agent bundle verbatim to stdout (armh)
│   ├── *_test.go                 # adjacent unit tests (incl. shim_plan_test.go — classifier CD/RUN_IN_PARENT/PASSTHROUGH/plural-guard tests; telemetry_test.go — runWithPing/pingArgs against a local collector via telemetrytest.Isolate, and the check that the binary links no net/http or crypto/tls)
│   ├── integration_test.go       # builds the binary and exercises it end-to-end
│   └── testutil_test.go          # shared test helpers
└── internal/
    ├── config/                   # YAML schema, search order, embedded starter
    │   ├── config.go             # yaml.Node-based loader, group validation, URL uniqueness
    │   ├── resolve.go            # single fixed config path ($HOME/.config/hop/hop.yaml)
    │   ├── starter.yaml          # //go:embed (grouped form)
    │   ├── *_test.go
    │   └── testdata/             # valid + invalid fixtures (mixed shapes, bad names, dup URLs, etc.)
    ├── repos/                    # in-memory Repo model + match
    │   ├── repos.go              # FromConfig, MatchOne, ExpandDir, DeriveName, DeriveOrg
    │   └── repos_test.go
    ├── yamled/                   # comment-preserving YAML node-level edits
    │   ├── yamled.go             # AppendURL, RemoveURL, MergeScan, RenderScan, ScanPlan, InventedGroup, ErrGroupNotFound, ErrURLNotFound, atomic write
    │   └── yamled_test.go
    ├── scan/                     # DFS walk + repo classification for `hop add` (single-dir + recursive `-r`)
    │   ├── scan.go               # Walk, ClassifyOne, Found, Skip, Options, GitRunner; closed Reason enum; (dev,inode) loop dedup
    │   └── scan_test.go
    ├── fzf/                      # fzf wrapper
    │   ├── fzf.go
    │   └── fzf_test.go
    ├── proc/                     # centralized exec.CommandContext
    │   ├── proc.go               # Run, RunCapture, RunInteractive, RunForeground, ExitCode, ErrNotFound
    │   └── proc_test.go
    └── update/                   # self-update via Homebrew
        ├── update.go             # Run(version), brew detect/index/info/upgrade
        └── update_test.go
```

## Conventions

| Convention | Value |
|---|---|
| Module path | `github.com/sahil87/hop` |
| `go.mod` location | `src/go.mod` (not repo root — mirrors `fab-kit/src/go/wt`) |
| Go version | `1.22` |
| CLI framework | `github.com/spf13/cobra` v1.8.1 |
| YAML library | `gopkg.in/yaml.v3` |
| Telemetry | `github.com/sahil87/shll/src/telemetry` v0.2.0 (standard library only); started once from `main` through `runWithPing`; see [cli/telemetry](/cli/telemetry.md). The package hop imports makes no network request and links no network code: `net/http` and `crypto/tls` are absent from `go list -deps ./cmd/hop`, which `TestHopBinaryLinksNoNetworkCode` pins. linux/amd64 with the release flags (go1.27.4) is 8,283,434 bytes, against 8,186,004 bytes without the library |
| TTY detection | `golang.org/x/term` v0.27.0 (+ indirect `golang.org/x/sys` v0.28.0) (1x1u); pins mirror the sibling `idea`. The `go` directive stays at `1.22` deliberately — term v0.27.0 builds clean against it. |
| Tests | Adjacent to source (`config.go` + `config_test.go`) |
| Test fixtures | `testdata/` next to the tests that use them (per-package, not centralized) |
| `internal/<pkg>/` shape | Flat — no nested sub-packages |

## Cobra wiring

Each subcommand is exposed via a `func newXxxCmd() *cobra.Command` factory in its own file. `root.go::newRootCmd()` constructs the root and calls `AddCommand(newAddCmd(), newRmCmd(), newCloneCmd(), newLsCmd(), newShellInitCmd(), newConfigCmd(), newUpdateCmd(), newSkillCmd(), newHelpDumpCmd(), newServeCmd())`. That is **eight user-facing top-level subcommands** (`add`, `rm`, `clone`, `ls`, `shell-init`, `config`, `update`, `skill`) plus the hidden `help-dump` and `serve` subcommands. **`pull`/`push`/`sync` are action tokens, not subcommands** (gyo0) — dispatched by `runRoot` → `runBatchVerb` (see [batch_verb.go](#batch_verbgo--batch-verb-action-tokens) below). The registry-edit verbs `add` / `rm` are the canonical top-level commands; `config add` / `config rm` survive as hidden aliases sharing the same `runAdd` / `runRm` bodies (wired under `config` in `config.go`, not here) — see [cli/subcommands § Migration: hidden config aliases](/cli/subcommands.md#migration-hidden-config-aliases). `main.go::main()`:

1. Builds `rootCmd := newRootCmd()`.
2. Sets `rootCmd.Version = version` (the package-level `var version = "dev"`, overridden via `-ldflags "-X main.version=…"` at build time — see [build/local](/build/local.md)).
3. Sets `rootForCompletion = rootCmd` (a package-level var used by `shell-init` to call `GenZshCompletion` / `GenBashCompletionV2` without threading rootCmd through the factory).
4. Exits through `os.Exit(runWithPing(os.Args, func() int {...}))` — the single `os.Exit` call. `runWithPing` (`telemetry.go`) records the use for the toolkit usage ping, runs the closure, and returns the closure's code; it makes no network request and has nothing to wait for at exit (see [cli/telemetry](/cli/telemetry.md)). The closure holds both ways the process ends:
   - It inspects `os.Args` for the hidden `--shim-plan` flag via `extractShimPlan`; if present, it returns `runShimPlan(os.Stdout, os.Stderr, rest)` — classifying the user's argv and emitting the 3-keyword protocol **before cobra parses argv** (the action token after a selection, e.g. `git pull`, is an arbitrary child command line cobra must never parse). See [shim_plan.go](#shim_plango--the---shim-plan-classifier) below.
   - Otherwise it calls `rootCmd.Execute()` and returns `translateExit(err)` for an error, or 0.

`rootCmd` sets `SilenceUsage = true` and `SilenceErrors = true` so we control all stderr/exit emission via `translateExit`. The root uses `cobra.ArbitraryArgs` (no positional cap) and a `--all` bool flag; its `RunE` calls `runRoot(cmd, args, all)`, which implements the selection-first grammar (bare picker, plural selection, `where`/`cd`/`open` verbs, `pull`/`push`/`sync` action tokens, tool-form hint).

### Why pre-Execute argv inspection for `--shim-plan`

Cobra's flag parser would try to dispatch the action token after a selection (`hop <name> git status`) as a subcommand or its args, which fails for arbitrary child command lines. Handling `--shim-plan` before `rootCmd.Execute()` lets `runShimPlan` classify the full argv and resolve a path without cobra ever touching the action token. The detection is a single function (`extractShimPlan` in `shim_plan.go`), and the classifier itself is unit-tested in `shim_plan_test.go`.

## `help_dump.go` — help-tree producer

Houses the hidden `hop help-dump` subcommand and its pure-Go producer (jr5f); `newHelpDumpCmd()` is wired into `newRootCmd()`'s `AddCommand(...)` alongside the other factories. The file follows the package's conventions: a `newXxxCmd()` factory, structured cobra accessors, adjacent `help_dump_test.go`.

The producer **walks the live cobra tree** rather than regex-parsing `-h` output: `buildHelpDoc(cmd.Root())` (called from `RunE` so it gets the wired root with `Version` set and all subcommands attached), then `buildNode` recurses via `cmd.Commands()`. `shouldSkipChild` prunes `completion`, `help`, any `Hidden` command (including `help-dump` itself), and `IsAdditionalHelpTopicCommand()` topics. It is **pure Go** — `encoding/json` + cobra only, **no subprocess** (no `internal/proc`, no `os/exec`) and no `time.Now()` — so it builds on all four targets and stays deterministic/testable. The emitted JSON contract, field semantics, and the shll.ai pull flow that consumes it are documented in [cli/subcommands § help-dump contract](/cli/subcommands.md#hop-help-dump--json-help-tree-contract) and [build/release-pipeline § help reference](/build/release-pipeline.md#help-reference-shllai).

Note the `--shim-plan` classifier (`shim_plan.go`, handled pre-cobra in `main.go`) and the tool-form / batch-verb action tokens live **outside** the cobra tree, so the walk never sees them as nodes — they are described only via the root node's `text` (which carries `rootLong`). This is intentional, consistent with why `--shim-plan` uses pre-Execute argv inspection rather than a cobra flag/subcommand (see above). The dump's top-level node list is the eight user-facing subcommands.

## `serve_stdio.go` — NDJSON v1 stdio worker

Houses the hidden `hop serve --stdio` persistent worker (`newServeCmd`, `runServeStdio`, `serveStdioLoop`, `readBoundedLine`, `executeServeRequest`, `startStdioCapture`, `dispatchServeCommand`) and its adjacent `serve_stdio_test.go` (no5l). Pure Go stdlib + `cobra` — links no network packages (`TestHopBinaryLinksNoNetworkCode` remains green) and contains zero `os.Exit` calls (`main.go` remains the sole production `os.Exit` site; panic recovery returns `&errExitCode{code: 1}` after flushing the error response).

`serveStdioLoop` accepts an injectable `serveExecFunc` seam (`executeServeRequest` in production) so unit tests verify malformed/oversized lines and panic containment deterministically in-process, while `serve_stdio_test.go` also compiles and exercises the full `hop` binary over pipes (including a round-trip latency benchmark). See [cli/subcommands § `hop serve --stdio`](/cli/subcommands.md#hop-serve---stdio--ndjson-v1-worker) for the wire protocol and per-request semantics.

## `shim_plan.go` — the `--shim-plan` classifier

Houses the hidden `--shim-plan` dispatch core (gyo0): `extractShimPlan` (pre-cobra detection of the flag in `os.Args`), `runShimPlan` (top-level classifier), `classifySingular` / `classifyPlural` (per-selection-shape logic), `emitCD` / `emitRunInParent` (resolve a path and print the plan), `shimResolveErr` (mirrors `translateExit`'s code policy), and the protocol vocabulary as named constants (`planCD` / `planRunInParent` / `planPassthrough` / `shimPlanFlag` / `allSelectionFlag`) plus the `batchVerbs` set. `isBinaryVerb(verb)` names the actions the binary runs itself for a selection (`where`, `open`, or a batch verb); `classifySingular` uses it to choose PASSTHROUGH, and `pingArgs` (`telemetry.go`) uses it to tell a selection whose action the shim carries out from one the binary parses. `isKnownSubcommand` walks the **live** `newRootCmd().Commands()` — the single source of truth — so the shim hard-codes zero subcommand names; `isConfiguredGroupName` reuses `hasConfiguredGroup` (resolve.go) for the singular-vs-plural decision. The classifier NEVER execs the user's action — it only resolves a path and emits the fixed vocabulary (Constitution I — no injection surface). See [cli/subcommands § Shim ↔ binary protocol](/cli/subcommands.md#shim--binary---shim-plan-protocol) for the full classification contract.

## `batch_verb.go` — batch-verb action tokens

Houses `runBatchVerb(cmd, verb, selection, all)` — the selection-first entry point for the `pull`/`push`/`sync` action tokens (gyo0). It resolves the selection via `resolveTargets` (`resolve.go`) and dispatches into the single/batch runners in `pull.go` / `push.go` / `sync.go` (`pullSingle`/`pullBatch`, `pushSingle`/`pushBatch`, `syncSingle`/`syncBatch`) — the runner logic, per-repo summary lines, and exit-code policy live in those runners (xj3k). Called from `root.go::runRoot` (singular `$2` ∈ {pull,push,sync}) and `root.go::runPluralSelection` (plural selection), and reached via the `--shim-plan` classifier's `PASSTHROUGH` plan. `sync` has no `-m`/`--message` flag; it uses the fixed `defaultSyncCommitMessage`.

## `internal/yamled`

Owns node-level YAML edits — comment-preserving append into a group's URL list. See [wrapper-boundaries](/architecture/wrapper-boundaries.md) for why it's a separate package from `internal/config`.

API:

```go
func AppendURL(path, group, url string) error
func RemoveURL(path, group, url string) error
var ErrGroupNotFound = errors.New("yamled: group not found")
var ErrURLNotFound   = errors.New("yamled: url not found")
```

`AppendURL` reads the file as a `*yaml.Node` tree, navigates `repos.<group>`, appends a new scalar to either the sequence body (flat group) or the `urls:` child sequence (map-shaped group), then marshals and atomically writes back via temp file + rename. The write resolves symlinks first, so a symlinked `hop.yaml` keeps its link and the link's target is replaced (see [wrapper-boundaries](/architecture/wrapper-boundaries.md)). Comments are preserved by the yaml.v3 round-trip; **indentation is normalized to yaml.v3 defaults** (this is a deliberate design choice, not a guarantee — comment preservation is the contract, byte-perfect formatting is not).

`RemoveURL` is the mirror of `AppendURL` (n1me; consumed by the canonical `hop rm` and its hidden `hop config rm` alias via the shared `removeRepo` helper): same tree round-trip + `atomicWrite`, but it locates the matching URL scalar (via the `urlsSequenceOf` / `indexOfScalar` helpers, handling both the flat-list and `urls:`-map shapes) and drops it from the group's URL sequence. Removing a group's last URL **leaves the empty group node in place** (the group key is never deleted), keeping it a valid `hop clone --group` target — see [config/yaml-schema](/config/yaml-schema.md#empty--placeholder-groups).

Errors are wrapped fmt.Errorf strings; missing-group is additionally wrapped via `%w` with `ErrGroupNotFound` so callers can detect via `errors.Is`. `RemoveURL` also wraps `ErrURLNotFound` when the group exists but the URL is absent (and reuses `ErrGroupNotFound` when the group itself is missing); both not-found cases are no-ops that leave the file byte-for-byte unchanged, so `hop rm` / `hop config rm` (via `removeRepo`) can surface them as a forgiving message + exit 0.

## `internal/scan`

Owns the directory walk and repo classification for `hop add` (single-dir via `ClassifyOne`, recursive via `Walk` under `-r`). UI-free: knows how to recognize git working trees (vs worktrees, submodules, bare repos, no-remote repos) and how to follow symlinks safely with `(dev, inode)` loop dedup; does NOT know about groups, slugify, conflict resolution, YAML rendering, or stderr UX (those live in the CLI / yamled layers).

API:

```go
func Walk(ctx context.Context, root string, opts Options) ([]Found, []Skip, error)
func ClassifyOne(ctx context.Context, dir string, opts Options) (found Found, skipReason string, isRepo bool, err error)

type Found struct { Path, URL string }              // canonical path + remote URL
type Skip struct { Path, Reason string }            // closed reason set
type Options struct { Depth int; GitRunner GitRunner }
type GitRunner func(ctx, dir, args ...string) ([]byte, error)

const (
    ReasonNoRemote  = "no remote"
    ReasonBareRepo  = "bare repo"
    ReasonWorktree  = "worktree"
    ReasonSubmodule = "submodule"  // reserved; never emitted by Walk (no-descent invariant suffices)
)
```

`Walk` performs a stack-based DFS, classifies each candidate via first-match-wins rules, and registers found repos by invoking `git remote` + `git remote get-url` through `Options.GitRunner` (production binds `internal/proc.RunCapture`). It is the discovery engine behind `hop add -r`. Tests inject a fake `GitRunner` so no real `git` subprocess spawns. Discovery order is DFS lexical (deterministic for reproducible test fixtures and slug-tie tiebreaking). See [config/add-register](/config/add-register.md) for the classification rules and the submodule-handling rationale.

`ClassifyOne` (n1me; consumed by `cmd/hop/config_add.go`'s shared `runAdd` body) is the **single-dir entry point** for `hop add` (and its hidden `hop config add` alias): it classifies one already-canonical directory (no recursion, `opts.Depth` ignored) and, for a normal repo, inspects its remote — reusing the *exact* unexported `classifyDir` + `inspectRepo` logic `Walk` applies per directory. It returns exactly one of: `isRepo=true` with `Found` populated (normal repo with a usable remote); `isRepo=false` with `skipReason` set to a `Reason*` constant (worktree / bare repo / no-remote); or `isRepo=false` with `skipReason==""` (a plain non-git dir). `err` is non-nil only on a fatal `git` failure (wraps `proc.ErrNotFound` for `errors.Is` matching). The exported-seam choice is a Design Decision (below). The CLI canonicalizes `dir` (via the shared `validateConfigDir`) before calling, and `ClassifyOne` stays UI-free like the rest of the package.

## `tty.go` — TTY seam + no-TTY sentinel

Houses the package-level `isTTY` seam (swappable in tests via `withIsTTY` / a `TestMain` default of `true` in `testutil_test.go`, since the test binary runs with stdin redirected), the `errNoTTY` sentinel, and the `noTTYHint` stderr constant (1x1u). The seam mirrors `idea`'s `internal/idea.IsTTY` and hop's own package-level seam idiom (`pickResolve`, `pickOne`, `listWorktrees`). It **probes `/dev/tty`** (opens it and runs `term.IsTerminal` on the result) — **not `os.Stdin`** — see the Design Decision below. Consumed by `resolve.go::resolveByName` (before `pickResolve`) and `config_rm.go::pickRepo` (before `pickOne`); `errNoTTY` maps to exit 3 in `main.go::translateExit` and `shim_plan.go::shimResolveErr`. See [cli/match-resolution](/cli/match-resolution.md) and [cli/agent-non-interactive-usage](/cli/agent-non-interactive-usage.md).

## Design Decisions

### Subcommand list lives only in cobra

**Decision**: The shim hard-codes **zero** subcommand names. The binary's `isKnownSubcommand` (`shim_plan.go`) walks the live `newRootCmd().Commands()`, so the subcommand list has exactly one source of truth (cobra registration).

**Why**: Structural fix for the "stale shim" bug class — an already-open interactive shell cannot drift out of sync with the binary's subcommand set, because the shim branches only on the fixed 3-keyword protocol, never on subcommand names. Changes that add/remove/promote subcommands need no shim change.

*Introduced by*: gyo0

### posixInit is a single self-contained hop() — partial-capture immunity

**Decision**: `posixInit` emits **one** top-level shell function, `hop()`, with the PASSTHROUGH cd side-channel body (the `WT_CD_FILE` mktemp/`-s`/`cd`/`rm -f` dance) inlined directly into its `PASSTHROUGH)` case arm (`shell_init.go`). There is no standalone `_hop_passthrough()` sibling function.

**Why**: Defends against **partial capture** — a second facet of the "stale shim" bug class (alongside the name-drift fix above). Claude Code's shell-snapshot mechanism captures shell functions per-function; a dispatcher that depends on a separately-defined top-level sibling can be captured without it, making every PASSTHROUGH command (`where`, `ls`, `add`, `rm`, `clone`, `config`, `pull`/`push`/`sync`, `--help`, `--version`, …) die with `_hop_passthrough: command not found` even when the binary, config, and resolution logic are all correct. Inlining is the only form **provably immune** to partial capture: there is no second definition object for a snapshotter to drop, and it matches the file's "logic-free interpreter" framing. The inlined body keeps the `WT_CD_FILE` semantics verbatim, so the unified cd side-channel (`open`/`clone <url>` handoff) is unaffected; the `__complete*` arm, `CD`/`RUN_IN_PARENT` arms, defensive `*)` fallback, and the `h()` alias are ordinary arms of the same single function. See [cli/agent-non-interactive-usage](/cli/agent-non-interactive-usage.md) for how this ties into the broader agent contract.

**Rejected**: Nesting `_hop_passthrough` inside `hop()` — a nested function is still a separate definition object a snapshotter could in principle split.

*Introduced by*: 1x1u

### TTY probe targets /dev/tty, not os.Stdin

**Decision**: `isTTY` opens `/dev/tty` and runs `term.IsTerminal` on the result — it never keys on `os.Stdin`.

**Why**: fzf opens the controlling terminal directly for its picker UI and reads the candidate list hop pipes in from stdin separately (`internal/fzf.Pick` feeds a `strings.Reader` as fzf's stdin). An agent/CI run with no controlling terminal cannot open `/dev/tty`, so the probe correctly returns false there.

**Rejected**: Probing `os.Stdin.Fd()` — mis-reports `hop </dev/null` (or any stdin redirect) at a real terminal as "no TTY" even though fzf could still run via `/dev/tty`. (Caught in PR review — 1x1u.)

*Introduced by*: 1x1u

### Standalone stdlib NDJSON v1 worker in `serve_stdio.go`

**Decision**: Implement the frozen NDJSON v1 worker protocol directly in `src/cmd/hop/serve_stdio.go` using only Go standard library packages and `cobra`, with a testable internal loop helper (`serveStdioLoop`) and `&errExitCode{code: 1}` panic exit instead of `os.Exit`.

**Why**: Eliminates cross-repo Go module release-gate coupling across sibling shll tools, preserves `TestHopBinaryLinksNoNetworkCode` (zero `net/http` or `crypto/tls`), maintains `main.go` as the single production `os.Exit` call site, and makes panic recovery and `errFzfCancelled` (`130`) deterministically unit-testable in-process alongside compiled-binary subprocess tests.

**Rejected**: Extracting a shared Go module in `shll` (adds `GOPROXY` release coupling across repos) or calling `os.Exit(1)` inside `serve_stdio.go` on panic (breaks single-`os.Exit` invariant and prevents in-process panic tests).

*Introduced by*: 261216-no5l-hop-serve-stdio-worker

### ClassifyOne is the exported scan seam

**Decision**: `scan.ClassifyOne` is the single-dir entry point exported to the CLI; it wraps the unexported `classifyDir` + `inspectRepo` pair.

**Why**: It is the smallest exported surface that gives the CLI what it needs — classification plus remote inspection — while keeping the package UI-free.

**Rejected**: Exporting `classifyDir` raw — it would leak the private `dirClass` enum and skip the remote-inspection step (`inspectRepo`) the CLI requires.

*Introduced by*: n1me

## Cross-references

- CLI grammar, `--shim-plan` protocol, shim shape: [cli/subcommands](/cli/subcommands.md)
- Agent / non-interactive contract (self-contained shim, `--json`, exit 3, `HOP_WRAPPER`): [cli/agent-non-interactive-usage](/cli/agent-non-interactive-usage.md)
- Match resolution + the TTY guard on fzf paths: [cli/match-resolution](/cli/match-resolution.md)
- Wrapper boundaries (`internal/proc`, `internal/fzf`, `internal/yamled`, `internal/scan` separation): [wrapper-boundaries](/architecture/wrapper-boundaries.md)
- `hop add` behavior (single-dir + recursive `-r`), classification rules, group assignment: [config/add-register](/config/add-register.md)
- Build pipeline: [build/local](/build/local.md)
