# Intake: Add Hidden `hop serve --stdio` NDJSON v1 Worker

**Change**: 261216-no5l-hop-serve-stdio-worker
**Created**: 2026-12-16

## Origin

> Execute step H1 (Add hidden hop serve --stdio NDJSON v1 worker in src/cmd/hop/ + os.Exit audit + tests) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md. Read the whole plan first (Decisions, Frozen Contract, Rules, and H1 Spec bind you), then implement only H1.

Initiated as Wave 1 unit **H1** of the cross-repo zero-overhead IPC plan (`/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md`, authored 2026-12-16). All architectural and wire-protocol decisions are locked by the plan's **Decisions Already Taken**, **Frozen Contract: `serve --stdio` NDJSON v1 Wire Protocol**, **Operator Unattended Execution Rules**, and **Detailed Unit Spec `H1`** sections.

## Why

HexoKit orchestrates the `shll` suite of Go CLIs (`gig`, `fab`, `hop`, `wt`) from its long-running daemon. Today every `hop` read from HexoKit (including serial chains such as `hop config where` followed by `hop ls --json`) spawns a fresh `hop` process via cold `fork+exec`, paying 3–16 ms on Linux and 15–50 ms on macOS per call.

Without a persistent stdio worker in `hop`, HexoKit's pooled NDJSON v1 client (`internal/stdioexec`, plan unit `P1`) must fall back to cold `exec.CommandContext` for every `hop` invocation. Implementing `hop serve --stdio` using the standalone frozen NDJSON v1 contract drops steady-state RPC latency to **~0.2–0.5 ms** while:

- Preserving independent binary upgrades without linking `hop` as a Go module inside `hexokit` (no `GOPROXY` or cross-repo release coupling — Wave 1 ships independently in parallel across all repos).
- Preserving backward compatibility: older `hop` binaries degrade silently to cold exec in `hexokit`, and upgrading `hop` automatically activates the warm pipe on the next call.
- Honoring `hop` Constitution Principle II (No Database) by keeping the worker completely stateless per request (every request re-reads `hop.yaml` and checks the filesystem at request time) and Principle VI (Minimal Surface Area): `serve` is a hidden internal IPC transport (`Hidden: true`), matching the precedent of `help-dump` and `--shim-plan`, and cannot be expressed as a flag on an existing subcommand because it hosts arbitrary subcommand dispatch over a persistent connection.

## What Changes

### 1. Hidden `hop serve --stdio` Subcommand (`src/cmd/hop/serve_stdio.go` + `src/cmd/hop/root.go`)

Register a new hidden Cobra subcommand `newServeCmd()` in `src/cmd/hop/root.go::newRootCmd()`:

- `Use: "serve"`
- `Short: "run an NDJSON v1 stdio worker loop (hidden, for daemon IPC)"`
- `Hidden: true`
- `SilenceUsage: true`
- `SilenceErrors: true`
- `Args: cobra.NoArgs`
- Flag: `--stdio` (bool, default `false`). When `--stdio` is absent, return `&errExitCode{code: 2, msg: "hop serve: --stdio is required"}` so `translateExit` exits with code `2` (usage error).
- Because `Hidden: true` is set:
  - Absent from `hop --help` (`cobra` excludes hidden commands).
  - Absent from `hop help-dump` JSON (`help_dump.go::shouldSkipChild` drops any `c.Hidden` command, preserving `shll standards help-dump`).
  - Absent from shell tab-completion subcommand collision filter (`repo_completion.go` checks `sub.IsAvailableCommand()`, which is false for hidden commands).
  - Recognized by `shim_plan.go::isKnownSubcommand` as `PASSTHROUGH` (same behavior as `help-dump`).

### 2. Frozen NDJSON v1 Wire Protocol (`src/cmd/hop/serve_stdio.go`)

Implement the standalone stdlib-only NDJSON v1 worker protocol (no shared module dependency, no `net/http` or `crypto/tls` imports — preserving `TestHopBinaryLinksNoNetworkCode`):

#### Framing & Stream Isolation
- Immediately on entering `serve --stdio`:
  - Save original `protoIn := os.Stdin` and `protoOut := os.Stdout`.
  - Redirect `os.Stdout = os.Stderr` before emitting the banner or entering the request loop (restoring `os.Stdin`/`os.Stdout`/`os.Stderr` on exit) so stray writes outside a request can never corrupt NDJSON framing on `protoOut`.
- Wrap `protoIn` with `bufio.NewReaderSize(protoIn, 64*1024)` and read newline-delimited JSON lines bounded at **16 MiB** (`maxProtoLineBytes = 16 * 1024 * 1024`) — never `bufio.Scanner`'s 64 KiB default.
- Wrap `protoOut` with `bufio.NewWriter` (or write compact JSON + `\n` and flush) so every message is a single compact JSON object followed by `\n` and flushed immediately.

#### Startup Banner (Worker → Client, Line 1)
Emit immediately on startup and flush before reading `protoIn`:

```go
type serveBanner struct {
    Protocol int    `json:"protocol"`
    Tool     string `json:"tool"`
    Version  string `json:"version"`
}
```

Example:
```json
{"protocol":1,"tool":"hop","version":"0.2.10"}
```

#### Request & Response Types
Go's `encoding/json` marshals/unmarshals `[]byte` as standard base64 automatically, giving byte-exact fidelity for arbitrary binary/ANSI/non-UTF-8 payloads:

```go
type serveRequest struct {
    ID        uint64   `json:"id"`
    Args      []string `json:"args"`
    Dir       string   `json:"dir,omitempty"`
    Stdin     []byte   `json:"stdin_b64,omitempty"`
    EnvUnset  []string `json:"env_unset,omitempty"`
    TimeoutMS int      `json:"timeout_ms,omitempty"`
}

type serveResponse struct {
    ID       uint64 `json:"id"`
    ExitCode int    `json:"exit_code"`
    Stdout   []byte `json:"stdout_b64,omitempty"`
    Stderr   []byte `json:"stderr_b64,omitempty"`
}
```

#### Per-Request Execution Semantics (Sequential, 1 Request at a Time)
1. **Recursive guard**: if `len(req.Args) > 0 && req.Args[0] == "serve"`, respond immediately with `serveResponse{ID: req.ID, ExitCode: 2, Stderr: []byte("serve cannot be invoked recursively\n")}` (contains `"serve cannot be invoked recursively"`).
2. **Stdio capture (`os.Pipe()` with concurrent drain)**:
   - Create `outR, outW` and `errR, errW` via `os.Pipe()`.
   - Create stdin reader `inR`: if `len(req.Stdin) > 0`, create an `os.Pipe()` and feed `req.Stdin` in a goroutine closing `inW` when done; if empty, use `os.Open(os.DevNull)` (or an immediately-closed pipe) so reads see immediate EOF without blocking.
   - Start two drain goroutines reading `outR` and `errR` into bounded buffers capped at **16 MiB** (`maxCaptureBytes = 16 * 1024 * 1024`), draining any excess bytes with `io.Copy(io.Discard, r)` after the cap so writers never deadlock on a full OS pipe buffer.
   - Bind `os.Stdin = inR`, `os.Stdout = outW`, `os.Stderr = errW` for the duration of the request so **both** `cmd.OutOrStdout()`/`cmd.ErrOrStderr()` **and** raw `os.Stdout`/`os.Stderr` (including `translateExit`'s `fmt.Fprintln(os.Stderr, ...)` and inherited child subprocess output via `internal/proc`) are captured cleanly.
   - On `defer` (in exact order before reading captured buffers): restore `os.Stdin`, `os.Stdout` (back to `os.Stderr`), `os.Stderr`, close `outW`/`errW`/`inR`, and wait for the drain (and stdin writer) goroutines to finish so no pipe descriptor leaks and no deadlock can occur.
3. **Working directory (`req.Dir`)**:
   - If `req.Dir != ""`: record `origDir, _ := os.Getwd()`, call `os.Chdir(req.Dir)`. On `Chdir` error, respond with `ExitCode: 1` and `Stderr: []byte(err.Error())`. Restore `origDir` via `defer`.
4. **Environment unset (`req.EnvUnset`)**:
   - For each `name` in `req.EnvUnset`: save `(old, existed := os.LookupEnv(name))`, call `os.Unsetenv(name)`, and restore on `defer` (in reverse order: `os.Setenv(name, old)` if `existed`, else `os.Unsetenv(name)`).
5. **Context & timeout (`req.TimeoutMS`)**:
   - Start from `ctx := context.Background()`. If `req.TimeoutMS > 0`, derive `ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond)` and `defer cancel()`.
   - Bind via `reqRoot.SetContext(ctx)` and execute via `reqRoot.ExecuteContext(ctx)`.
6. **Fresh command tree & `main()` parity**:
   - Construct a brand-new `reqRoot := newRootCmd()`, set `reqRoot.Version = version`.
   - Save and temporarily set `rootForCompletion = reqRoot` (restored via `defer`) so `hop shell-init` and `isKnownSubcommand` use the live request root.
   - Normalize `args := req.Args`; when `args == nil`, pass `[]string{}` (non-nil empty slice) to `reqRoot.SetArgs(args)` so Cobra does **not** fall back to `os.Args[1:]` (`["serve", "--stdio"]`).
   - Bind `reqRoot.SetIn(inR)`, `reqRoot.SetOut(outW)`, `reqRoot.SetErr(errW)`.
   - Mirror `main.go`'s pre-cobra `--shim-plan` check: if `rest, ok := extractShimPlan(append([]string{"hop"}, args...))`; `ok`, run `exitCode = runShimPlan(outW, errW, rest)`.
   - Otherwise run `if err := reqRoot.ExecuteContext(ctx); err != nil { exitCode = translateExit(err) }`, preserving `hop`'s exact CLI exit codes (`0`, `1`, `2`, `3`, `130`) verbatim! Because `os.Stderr` is redirected to `errW` during execution, `translateExit`'s `fmt.Fprintln(os.Stderr, ...)` writes directly into the captured `Stderr` payload.
7. **Panic containment**:
   - Recover panics inside per-request execution (`if r := recover(); r != nil`).
   - Close capture pipes, emit `serveResponse{ID: req.ID, ExitCode: 1, Stderr: []byte(fmt.Sprintf("panic: %v\n", r))}` to `protoOut`, flush `protoOut`, and terminate the worker loop returning `&errExitCode{code: 1}` (empty `msg`, so `main()` exits `1` cleanly without calling `os.Exit` inside `RunE`). The client (`internal/stdioexec`) then respawns a clean worker rather than reusing potentially corrupted process state.
8. **Malformed JSON / oversized line handling**:
   - On malformed JSON line: respond with `serveResponse{ID: 0, ExitCode: 2, Stderr: []byte(err.Error())}` (or fatal error if unreadable) and continue cleanly unless EOF/read error.
   - Enforce the 16 MiB line limit while reading from `protoIn` (drain to next `\n` if exceeded and respond with an error instead of unbounded allocation).
9. **Clean shutdown**:
   - On `io.EOF` from `protoIn` (with no trailing unread request), return `nil` from `RunE` so `main()` exits `0`.
   - Expose an internal helper (e.g., `runServeStdioLoop(protoIn io.Reader, protoOut io.Writer) error` or testable seam alongside subprocess tests) so both in-process unit tests (including panic containment) and real binary subprocess round-trip tests are clean and deterministic.

### 3. `os.Exit` Audit (`src/cmd/hop/` and `src/internal/`)

Audit all production code under `src/cmd/hop/` and `src/internal/` for direct `os.Exit`, `log.Fatal`, or `log.Panic` calls reachable from subcommands:

- Pre-audit scan confirms the **only** production `os.Exit` call is `src/cmd/hop/main.go:25` (`os.Exit(runWithPing(...))`), with zero `os.Exit`, `log.Fatal`, or `log.Panic` calls in any subcommand or `src/internal/` package.
- Re-verify during implementation and ensure `serve_stdio.go` itself introduces **zero** `os.Exit` calls (returning `&errExitCode{code: ...}` instead so `main()` remains the single `os.Exit` site).

### 4. Tests & Benchmark (`src/cmd/hop/serve_stdio_test.go`)

Add comprehensive tests (including subprocess tests exercising the compiled `hop` binary as well as targeted unit tests) verifying:

1. **Missing `--stdio` flag**: `hop serve` without `--stdio` exits with code `2` and stderr error message.
2. **Startup banner**: line 1 on stdout is valid JSON `{"protocol":1,"tool":"hop","version":"..."}` with `protocol == 1`, `tool == "hop"`, and `version` matching `main.version`.
3. **Round-trip commands over a single persistent worker process**:
   - `["--version"]` → `exit_code: 0`, stdout contains version string.
   - `["config", "where"]` → `exit_code: 0`, stdout equals `<tempHome>/.config/hop/hop.yaml\n`.
   - `["ls", "--json"]` against a temp `HOME` containing `.config/hop/hop.yaml` (note: `hop` uses `$HOME/.config/hop/hop.yaml` per `src/internal/config/resolve.go`, ignoring `XDG_CONFIG_HOME`) → `exit_code: 0`, valid JSON matching configured repos.
   - `["<repo>", "where"]` → `exit_code: 0`, exact resolved path.
   - `["--shim-plan", "<repo>", "git", "status"]` → `exit_code: 0`, `RUN_IN_PARENT\n<path>\n`.
   - `dir` switching (`req.Dir` pointing to a temp dir, verified with relative path argument like `hop add . --print` or cwd restoration check) and `dir` error (`req.Dir` pointing to nonexistent path → `exit_code: 1`).
   - `env_unset` (e.g. unsetting `HOP_WRAPPER` for a single request restores it afterward; verifying `HOP_WRAPPER=1` suppresses hint on request 1 while `env_unset: ["HOP_WRAPPER"]` emits the hint on request 2 and request 3 sees `HOP_WRAPPER=1` restored!).
   - `stdin_b64` forwarding (e.g. `rm <name>` consent prompt or stdin round-trip).
   - Exit-code parity across all `hop` codes:
     - `0`: success (`config where`, `ls --json`)
     - `1`: application error (e.g. `ls --unknown-flag`, or `config print` with missing `hop.yaml`)
     - `2`: usage error (e.g. `shell-init` with missing shell, `shell-init fish`, `--all` with no action, `rm --stale foo`)
     - `3`: no-TTY / consent refusal (e.g. `rm <name>` with no `--yes` and no TTY)
     - `130`: `errFzfCancelled` (unit test via `translateExit` / seam)
   - Recursive `serve` rejection: `["serve", "--stdio"]` and `["serve"]` → `exit_code: 2`, stderr contains `"serve cannot be invoked recursively"`, and worker stays alive for subsequent requests!
   - Large stdout payload (>128 KiB, e.g. large `hop.yaml` via `config print` or `ls --json`) passes cleanly without pipe deadlock or truncation below 16 MiB.
   - Panic containment: a panicking request emits `exit_code: 1` with panic message on stderr, flushes, and causes the worker loop to exit with code `1`.
   - Clean shutdown: closing stdin (EOF) exits the worker cleanly with exit code `0`.
4. **Hidden-surface guards**:
   - `hop --help` does NOT contain `serve`.
   - `hop help-dump` JSON does NOT contain `serve` in `root.commands`.
   - `TestHopBinaryLinksNoNetworkCode` continues to pass (`net/http` and `crypto/tls` remain unlinked).
5. **Steady-state benchmark** (`BenchmarkServeStdioRoundTrip`): measures steady-state `config where` / `ls --json` round-trip over the persistent pipe (target <1 ms per call).
6. Full suite passes under `go test -race ./...` in `src/`.

## Affected Memory

- `cli/subcommands`: (modify) Document hidden `hop serve --stdio` NDJSON v1 worker subcommand in the Inventory table and note its wire contract and hidden-surface exclusion alongside `help-dump` and `--shim-plan`.
- `architecture/package-layout`: (modify) Add `serve_stdio.go` (and `serve_stdio_test.go`) to the `src/cmd/hop/` tree and document its cobra wiring and per-request isolation alongside `help_dump.go` and `shim_plan.go`.

## Impact

- **Modified files**:
  - `src/cmd/hop/root.go` — add `newServeCmd()` to `newRootCmd().AddCommand(...)`.
- **New files**:
  - `src/cmd/hop/serve_stdio.go` — hidden `serve --stdio` command and NDJSON v1 worker loop.
  - `src/cmd/hop/serve_stdio_test.go` — round-trip, exit-code parity, isolation, panic, hidden-surface, and benchmark tests.
- **Dependencies**: Zero new Go module dependencies (stdlib + existing `cobra` only).
- **Backward compatibility**: 100% additive; no changes to any visible subcommand, flag, help text, `help-dump` output, exit codes, or config resolution.
- **PR Evidence**: Internal IPC worker — no observable change to user-facing CLI output; PR will include `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change` plus Go benchmark latency numbers.

## Open Questions

None — all protocol, framing, isolation, and compatibility decisions are locked in `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Implement hidden `hop serve --stdio` conforming verbatim to the Frozen NDJSON v1 contract (banner `{"protocol":1,"tool":"hop","version":version}`, 16 MiB line/capture caps, base64 `[]byte` payloads, sequential execution, `--stdio` required or exit 2) | Locked in plan § Decisions Already Taken and § Frozen Contract | S:95 R:80 A:95 D:95 |
| 2 | Certain | Map request execution errors through `translateExit(err)` and mirror `main.go`'s pre-cobra `--shim-plan` check inside `serve --stdio` | Locked in plan H1 §2 (preserve `0`/`1`/`2`/`3`/`130` verbatim) and Frozen Contract §6.6 (exact `main()` parity) | S:90 R:90 A:95 D:90 |
| 3 | Certain | Isolate `hop.yaml` in tests via `HOME` (`$HOME/.config/hop/hop.yaml`) rather than `XDG_CONFIG_HOME` | `src/internal/config/resolve.go` deliberately uses fixed `$HOME/.config/hop/hop.yaml` per `shll standards config-home`; existing `writeReposFixture` uses `t.Setenv("HOME", ...)` | S:85 R:95 A:100 D:95 |
| 4 | Certain | Keep `serve --stdio` strictly stateless per request (no worker-internal caching) | Locked in plan § Decisions ("Defer worker-internal caching") and required by Constitution Principle II (No Database) | S:95 R:90 A:95 D:95 |
| 5 | Certain | Implement NDJSON v1 protocol standalone using Go stdlib only (no new module dependency, no `net/http` or `crypto/tls`) | Locked in plan § Decisions (zero `GOPROXY` release gates) and pinned by `TestHopBinaryLinksNoNetworkCode` | S:95 R:95 A:100 D:95 |
| 6 | Certain | Declare `serve` with `Hidden: true` so it is excluded from `--help`, `help-dump`, and tab completion | Required by Frozen Contract §1 and `shll standards help-dump`; Constitution VI satisfied as internal IPC matching `help-dump` precedent | S:90 R:90 A:95 D:90 |
| 7 | Certain | On recovered panic inside a request, flush the `exit_code: 1` error response and return `&errExitCode{code: 1}` (empty msg) so `main()` exits 1 without any `os.Exit` inside `RunE` | Satisfies Frozen Contract §6.7 (no `os.Exit` inside `RunE`) and §6.8 (flush panic response and exit worker with code 1) | S:80 R:90 A:90 D:85 |
| 8 | Certain | Leave `runWithPing` (`telemetry.go`) unchanged for `hop serve --stdio` | Runs once at worker startup, writes nothing to stdout (stderr notice is TTY-only, skipped on daemon pipes), preserving NDJSON framing without adding telemetry surface | S:70 R:90 A:85 D:80 |

8 assumptions (8 certain, 0 confident, 0 tentative, 0 unresolved).
