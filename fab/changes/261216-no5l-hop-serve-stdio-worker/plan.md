# Plan: Add Hidden `hop serve --stdio` NDJSON v1 Worker

**Change**: 261216-no5l-hop-serve-stdio-worker
**Intake**: `intake.md`

## Requirements

### CLI: Hidden `hop serve --stdio` Subcommand

#### R1: Hidden subcommand registration and `--stdio` flag enforcement
`hop` MUST register a hidden Cobra subcommand `serve` (`Hidden: true`, `SilenceUsage: true`, `SilenceErrors: true`, `Args: cobra.NoArgs`) on `newRootCmd()` in `src/cmd/hop/root.go` with a `--stdio` boolean flag. Invoking `hop serve` without `--stdio` MUST return a usage error mapped to exit code `2`. The `serve` subcommand MUST NOT appear in `hop --help`, `hop help-dump` JSON output, or shell tab-completion subcommand collision filters.

- **GIVEN** the compiled `hop` binary
- **WHEN** `hop --help` or `hop help-dump` is executed
- **THEN** neither output includes `serve`
- **AND** existing `help-dump` envelope and filter tests pass unchanged

- **GIVEN** the compiled `hop` binary
- **WHEN** `hop serve` is executed without `--stdio`
- **THEN** stderr contains an actionable usage error naming `--stdio`
- **AND** the process exits with code `2`

### IPC: Frozen NDJSON v1 Wire Protocol

#### R2: Framing, stream isolation, and startup banner
Immediately on entry to `hop serve --stdio`, the worker MUST save original `os.Stdin` (`protoIn`) and `os.Stdout` (`protoOut`), redirect `os.Stdout` to `os.Stderr` (restored on exit), emit a single compact JSON banner line `{"protocol":1,"tool":"hop","version":"<version>"}\n` to `protoOut`, and flush before reading `protoIn`. Incoming lines MUST be read using `bufio.NewReaderSize(protoIn, 64*1024)` bounded at **16 MiB** per line (never `bufio.Scanner`'s 64 KiB default). EOF on `protoIn` MUST exit cleanly with code `0`.

- **GIVEN** a freshly spawned `hop serve --stdio` process
- **WHEN** the client reads line 1 of stdout before writing anything to stdin
- **THEN** line 1 parses as valid JSON with `protocol == 1`, `tool == "hop"`, and `version == main.version`
- **AND** closing stdin immediately causes the worker to exit with code `0`

#### R3: Sequential request execution, stdio capture, and environment/cwd/timeout isolation
For each NDJSON `Request` (`id`, `args`, `dir`, `stdin_b64`, `env_unset`, `timeout_ms`), the worker MUST execute one request at a time against a fresh `newRootCmd()` (with `Version = version` and `rootForCompletion` bound and restored) and emit a single compact NDJSON `Response` (`id`, `exit_code`, `stdout_b64`, `stderr_b64`) using Go `[]byte` base64 encoding:

1. **Recursive guard**: if `len(req.Args) > 0 && req.Args[0] == "serve"`, respond immediately with `exit_code: 2` and stderr containing `"serve cannot be invoked recursively"`, keeping the worker alive.
2. **Stdio capture**: capture stdout and stderr via `os.Pipe()` pairs with concurrent drain goroutines capped at **16 MiB** (draining excess to `io.Discard` so writers never deadlock) and feed `req.Stdin` via an `os.Pipe()` (or `os.DevNull` when empty), redirecting `os.Stdin`/`os.Stdout`/`os.Stderr` AND binding `cmd.SetIn`/`cmd.SetOut`/`cmd.SetErr`, restoring all three via `defer`.
3. **Working directory**: if `req.Dir != ""`, `os.Chdir(req.Dir)` (on error respond `exit_code: 1`, stderr `err.Error()`) and restore original cwd via `defer`.
4. **Environment unset**: for each name in `req.EnvUnset`, save `(old, existed := os.LookupEnv(name))`, call `os.Unsetenv(name)`, and restore via `defer`.
5. **Timeout context**: if `req.TimeoutMS > 0`, derive `context.WithTimeout(context.Background(), time.Duration(req.TimeoutMS)*time.Millisecond)` and pass it via `cmd.SetContext(ctx)` / `cmd.ExecuteContext(ctx)`.
6. **Non-nil args guard**: when `req.Args` is nil/empty, pass `[]string{}` to `cmd.SetArgs` so Cobra never falls back to `os.Args[1:]`.

- **GIVEN** a running `hop serve --stdio` worker with `HOP_WRAPPER=1` in its environment and a temp `$HOME/.config/hop/hop.yaml`
- **WHEN** the client sends sequential requests for `--version`, `config where`, `ls --json`, a request with `dir` set to a temp dir, a request with `env_unset: ["HOP_WRAPPER"]`, a request with `stdin_b64`, and a request with `args: ["serve", "--stdio"]`
- **THEN** each request returns the matching `id`, exact stdout/stderr bytes, and expected `exit_code`
- **AND** `dir` and `env_unset` mutations do not leak to subsequent requests
- **AND** recursive `serve` returns `exit_code: 2` without terminating the worker

#### R4: Exit-code parity (`translateExit`) and `--shim-plan` parity
Request execution MUST match `main.go`'s exact dispatch and exit-code mapping: pre-cobra `--shim-plan` requests MUST dispatch via `extractShimPlan` + `runShimPlan`, and Cobra command errors MUST be mapped via `translateExit(err)`, preserving exit codes `0`, `1`, `2`, `3`, and `130` verbatim (including stderr emitted by `translateExit` captured in `stderr_b64`).

- **GIVEN** a running `hop serve --stdio` worker
- **WHEN** requests trigger exit codes `0` (`config where`), `1` (`ls --unknown-flag` or missing `hop.yaml`), `2` (`shell-init` missing arg, `--all` with no action, `rm --stale foo`), `3` (`rm <name>` without `--yes` and no TTY), `130` (`errFzfCancelled`), and `--shim-plan <repo> git status`
- **THEN** every response's `exit_code` and `stderr_b64`/`stdout_b64` match direct CLI execution verbatim

#### R5: Panic containment and clean error recovery
If a panic occurs during per-request execution, the worker MUST recover the panic, close capture pipes cleanly, emit `{"id":<id>,"exit_code":1,"stderr_b64":"<panic msg>"}` to `protoOut`, flush `protoOut`, and terminate the worker process with exit code `1` (returning `&errExitCode{code: 1}` without calling `os.Exit` directly) so the client respawns a clean worker. Oversized (>16 MiB) or malformed JSON request lines MUST be rejected cleanly without panicking or OOMing the worker.

- **GIVEN** a request whose execution panics
- **WHEN** the worker executes that request
- **THEN** the client receives a valid NDJSON response with `id` matching the request, `exit_code: 1`, and the panic message in `stderr_b64`
- **AND** the worker loop exits with code `1` immediately afterward

### Architecture & Safety

#### R6: `os.Exit` audit and zero-network stdlib implementation
All production code in `src/cmd/hop/` and `src/internal/` MUST be audited so no subcommand `RunE` or internal helper calls `os.Exit`, `log.Fatal`, or `log.Panic` directly (`main.go` MUST remain the sole production `os.Exit` call site). `serve_stdio.go` MUST use only Go standard library packages plus existing `github.com/spf13/cobra`, linking neither `net/http` nor `crypto/tls` (`TestHopBinaryLinksNoNetworkCode` MUST pass).

- **GIVEN** the full `src/` tree after H1 changes
- **WHEN** auditing for `os.Exit`/`log.Fatal`/`log.Panic` and running `go test -race ./...`
- **THEN** `src/cmd/hop/main.go` is the only non-test `os.Exit` call
- **AND** `TestHopBinaryLinksNoNetworkCode` passes

#### R7: Verification suite and steady-state latency benchmark
`src/cmd/hop/serve_stdio_test.go` MUST verify all frozen-protocol behaviors (banner, `--stdio` guard, round-trips for `--version`/`config where`/`ls --json`/`<repo> where`/`--shim-plan`, `dir`, `env_unset`, `stdin_b64`, exit codes `0`/`1`/`2`/`3`/`130`, recursive `serve` rejection, >128 KiB stdout payload without pipe deadlock, malformed/oversized line handling, panic containment, EOF exit `0`, hidden from `--help` and `help-dump`) and include a Go benchmark proving <1 ms steady-state round-trip over the persistent pipe. All tests MUST pass under `go test -race ./...`.

- **GIVEN** `src/cmd/hop/serve_stdio_test.go`
- **WHEN** running `go test -race ./...` and `go test -bench=BenchmarkServeStdio -benchmem ./cmd/hop` inside `src/`
- **THEN** all tests pass with zero data races
- **AND** steady-state round-trip latency measures under 1 ms/op

### Non-Goals

- Worker-internal caching of `hop.yaml` or filesystem state — explicitly deferred by the plan and forbidden by Constitution Principle II (No Database).
- Client pooling (`internal/stdioexec`) or `hexokit` wiring — owned by wave-1 sibling unit `P1` in `hexokit`.
- Shared cross-repo Go module for the NDJSON protocol — explicitly rejected by the plan to avoid `GOPROXY` release gates.
- Changes to `telemetry.go` or `config.Resolve()` (`$HOME/.config/hop/hop.yaml` remains the fixed config path).

### Design Decisions

#### Standalone stdlib NDJSON v1 worker in `src/cmd/hop/serve_stdio.go`
**Decision**: Implement the frozen NDJSON v1 protocol directly in `src/cmd/hop/serve_stdio.go` using only Go standard library packages and `cobra`, with a testable internal runner helper (`serveStdioLoop`) alongside the `newServeCmd()` factory.
**Why**: Eliminates cross-repo Go module coupling across Wave 1 repos, preserves `TestHopBinaryLinksNoNetworkCode` (zero `net/http` or `crypto/tls`), keeps `main.go` as the single `os.Exit` site, and allows deterministic in-process unit tests for panic recovery and `errFzfCancelled` (`130`) in addition to real binary subprocess tests.
**Rejected**: Extracting a shared Go module in `shll` (adds release-gate coupling) or calling `os.Exit(1)` inside `serve_stdio.go` on panic (violates single-`os.Exit` invariant and makes panic containment untestable in-process).
*Introduced by*: 261216-no5l-hop-serve-stdio-worker

## Tasks

### Phase 2: Core Implementation

- [x] T001 Implement hidden `hop serve --stdio` NDJSON v1 worker (`newServeCmd`, startup banner, 16 MiB bounded line reader, `serveRequest`/`serveResponse` types, `os.Pipe` stdio capture with 16 MiB-capped concurrent drains, `dir`/`env_unset`/`timeout_ms` isolation, fresh `newRootCmd()` with `Version`, `rootForCompletion`, non-nil args guard, `--shim-plan` parity, `translateExit` mapping, recursive `serve` guard, panic containment, and clean EOF exit) in `src/cmd/hop/serve_stdio.go` and register `newServeCmd()` in `src/cmd/hop/root.go` <!-- R1, R2, R3, R4, R5 -->
- [x] T002 Audit `src/cmd/hop/` and `src/internal/` for `os.Exit`, `log.Fatal`, and `log.Panic` calls reachable from subcommands (converting any non-`main.go` production calls to error returns) and confirm `serve_stdio.go` uses zero `os.Exit` calls <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T003 Add comprehensive subprocess and unit tests plus steady-state round-trip benchmark in `src/cmd/hop/serve_stdio_test.go` covering missing `--stdio` (exit 2), startup banner, `--version`, `config where`, `ls --json` against temp `$HOME/.config/hop/hop.yaml`, `<repo> where`, `--shim-plan`, `dir`, `env_unset`, `stdin_b64`, exit codes `0`/`1`/`2`/`3`/`130`, recursive `serve` rejection, >128 KiB stdout payload, malformed/oversized line handling, panic containment, EOF exit `0`, and `--help`/`help-dump` exclusion <!-- R1, R2, R3, R4, R5, R7 -->
- [x] T004 Run `go test -race ./...` and `go test -bench=BenchmarkServeStdio -benchmem ./cmd/hop` in `src/` to verify zero races, `TestHopBinaryLinksNoNetworkCode`, `help-dump` tests, and <1 ms steady-state round-trip latency <!-- R1, R6, R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `hop serve --stdio` is registered as a hidden Cobra command (`Hidden: true`, `SilenceUsage: true`, `SilenceErrors: true`), rejects missing `--stdio` with exit code `2`, and is absent from `hop --help` and `hop help-dump` JSON
- [x] A-002 R2: `hop serve --stdio` redirects `os.Stdout` to `os.Stderr`, flushes startup banner `{"protocol":1,"tool":"hop","version":version}\n` before reading stdin, reads lines with a 64 KiB buffered reader bounded at 16 MiB, and exits `0` on EOF
- [x] A-003 R3: Requests execute sequentially against a fresh `newRootCmd()` with `os.Pipe()` stdio capture (concurrent 16 MiB-capped drain), `dir` chdir+restore, `env_unset` save+restore, `stdin_b64` forwarding, `timeout_ms` context binding, non-nil empty args guard, and recursive `serve` rejection (`exit_code: 2`)
- [x] A-004 R4: `--shim-plan` requests and Cobra command errors map through `runShimPlan` / `translateExit(err)`, preserving exit codes `0`, `1`, `2`, `3`, and `130` verbatim

### Behavioral Correctness

- [x] A-005 R5: A panic inside request execution is recovered, flushes an `exit_code: 1` NDJSON response with panic details on stderr, and exits the worker loop with code `1` (no direct `os.Exit` call)
- [x] A-006 R6: `src/cmd/hop/main.go` is the sole non-test `os.Exit` call across `src/cmd/hop/` and `src/internal/`, and `TestHopBinaryLinksNoNetworkCode` passes

### Scenario Coverage

- [x] A-007 R7: `src/cmd/hop/serve_stdio_test.go` passes under `go test -race ./...` covering `--version`, `config where`, `ls --json` (temp `$HOME`), exit codes `0`/`1`/`2`/`3`/`130`, `dir`, `env_unset`, `stdin_b64`, recursive `serve`, >128 KiB payload, panic containment, EOF exit `0`, hidden-surface guards, and steady-state benchmark (<1 ms/op)

### Edge Cases & Error Handling

- [x] A-008 R3: Failed `os.Chdir(req.Dir)` returns `exit_code: 1` with stderr error message and leaves worker cwd intact for subsequent requests
- [x] A-009 R5: Malformed JSON or oversized (>16 MiB) input lines are handled cleanly without panicking or exhausting memory

### Code Quality

- [x] A-010 Pattern consistency: `serve_stdio.go` and `serve_stdio_test.go` follow `src/cmd/hop/` factory (`newServeCmd()`), error (`*errExitCode`), and test conventions
- [x] A-011 No unnecessary duplication: Reuses existing `newRootCmd()`, `translateExit()`, `extractShimPlan()`, `runShimPlan()`, and `errExitCode` directly
- [x] A-012 Focused functions and named constants: Functions stay focused (no unnecessary >50-line god functions per `fab/project/code-quality.md`) and protocol constants (`serveProtocolVersion`, `maxProtoLineBytes`, `maxCaptureBytes`, `protoReadBufSize`) are named

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `src/cmd/hop/serve_stdio_test.go:404-422` — `BenchmarkServeStdioRoundTrip` duplicates binary build and `hop.yaml` setup from `buildBinary` / `writeHopYamlHome` (`src/cmd/hop/integration_test.go:16-46`); widening those helpers to `testing.TB` avoids the duplication.
- should-fix — `src/cmd/hop/serve_stdio_test.go:199-208` — The `dir` switching check asserts `ExitCode == 0` on `add . --print` without verifying `subDir` in stderr or confirming the original cwd is restored on the following request.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Export internal testable loop helper (`serveStdioLoop` with injectable `execFn`) in `serve_stdio.go` so panic recovery and `errFzfCancelled` (`130`) are unit-tested deterministically alongside compiled-binary subprocess tests | Matches `src/cmd/hop/` seam idiom (`isTTY`, `pickOne`, `listWorktrees`) without exposing new CLI flags or test-only subcommands | S:85 R:95 A:95 D:90 |
| 2 | Certain | Use `bufio.NewReaderSize(protoIn, 64*1024)` with custom `readBoundedLine(r, maxProtoLineBytes)` helper that reads via `ReadSlice('\n')` and drains overlong lines without allocating beyond 16 MiB | Satisfies Frozen Contract §2 (`ReadBytes('\n')`/bounded 16 MiB, never `bufio.Scanner`) while preventing OOM on adversarial >16 MiB lines | S:90 R:95 A:95 D:90 |
| 3 | Certain | Pass `reqRoot.SetArgs(args)` with `args := req.Args; if args == nil { args = []string{} }` so empty-args requests never re-read `os.Args[1:]` (`["serve", "--stdio"]`) | Known Cobra `SetArgs(nil)` fallback behavior; prevents infinite/misrouted dispatch on empty `args` | S:95 R:95 A:100 D:100 |

3 assumptions (3 certain, 0 confident, 0 tentative).
