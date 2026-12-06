# Intake: Shared Telemetry Ping

**Change**: 261206-ht42-add-telemetry-ping
**Created**: 2026-12-06

## Origin

Adopted from the branch `telemetry-ping` (no PR yet; renamed to `261206-ht42-add-telemetry-ping` on adoption). The code was authored off-pipeline and is being brought in via `/fab-adopt`.

The work was a one-shot brief, summarised:

> Add the shared telemetry ping to the `hop` CLI. Every tool in the HexoKit toolkit reports, at most once per UTC day it is used, that it ran: its name, version, the machine's OS and CPU type, how it was installed, and a random ID shared by the tools on that machine. The rules live in one Go library that each tool imports (`github.com/sahil87/shll/src/telemetry` v0.1.0). In `main`, start the ping with tool name exactly `hop` and the ldflags-stamped version, and call `Wait` on every path that ends the process, behind one small function a test can drive. Look for invocations another program makes on the user's behalf that are not use of the tool (hop is driven through a shell wrapper and shells call it for completion). A person jumping to a directory through the wrapper does count; when unsure, count it. Make no other behaviour change; the binary's stdout contract with its shell wrapper must not change. Amend constitution Principle II with one narrow carve-out. Add a short Telemetry note to the README. Measure the binary size before and after.

The maintainer was not available for the intake checkpoint; the orchestrating session confirmed the facts in the brief on his behalf, and the pipeline continued without a prompt.

## Why

**The problem.** The toolkit has no way to know whether its tools are used at all, on what platforms, or at which versions. The other toolkit tools are adopting one shared, anonymous, once-a-day usage ping, with public numbers at https://telemetry.hexokit.com. Without hop reporting, hop is the blank row on that page, and decisions about platform support and deprecation are made blind for it.

**Why a shared library, not hop's own code.** Every rule that matters to a user lives in one place and is identical across tools: at most one ping per tool per UTC day; nothing from a development build, in CI, with `DO_NOT_TRACK` set, or after `shll telemetry disable`; nothing until 24 hours after a one-time notice on a terminal; a compiled-in endpoint; a fixed payload pinned by a contract test. hop reimplementing any of that would be a second copy that can drift (Constitution IV, toolkit principle 7). So hop contributes exactly three facts: its tool name, its version, and the words that were typed.

**What hop has to decide itself.** The library cannot see hop's grammar. hop is driven through a shell function that first runs `command hop --shim-plan "$@"` for every invocation. For a jump (`hop webapp`) or a tool-form run (`hop webapp git status`) that hidden call is the only time the binary runs, so it has to count. For housekeeping re-run through the shim (`hop shell-init zsh` when an rc file is re-sourced in a live shell, `hop --help`, `hop update`) it must not count. The library's housekeeping check looks at the first argument, which on that path is always `--shim-plan`, so without help from hop it would count every one of them.

**If we don't do it.** hop stays uncounted, or counts shell start-up as use.

## What Changes

### 1. `main` runs every invocation through `runWithPing` (`src/cmd/hop/main.go`, `src/cmd/hop/telemetry.go`)

New file `src/cmd/hop/telemetry.go`:

```go
const telemetryTool = "hop"

func runWithPing(osArgs []string, run func() int) int {
	ping := telemetry.Start(telemetryTool, version, pingArgs(osArgs))
	code := run()
	ping.Wait()
	return code
}
```

`main` builds the root command as before, then calls `os.Exit(runWithPing(os.Args, func() int { ... }))`. The closure holds the two paths that used to call `os.Exit` themselves: the pre-cobra `--shim-plan` path returns `runShimPlan(os.Stdout, os.Stderr, rest)`, and the cobra path returns `translateExit(err)` or `0`. Both now return their code, so `Wait` runs on every path that ends the process. `Start` returns at once; `Wait` holds the process at most 300 ms, and only when a ping is actually in flight.

`version` is the existing package variable stamped by `-ldflags "-X main.version=..."`. The release workflow stamps the tag (`vX.Y.Z`), which the library accepts; `dev` and `git describe` forms such as `v0.2.7-3-g4c55a96` are development builds and send nothing.

### 2. Which invocations count: `pingArgs` (`src/cmd/hop/telemetry.go`, `src/cmd/hop/shim_plan.go`)

`pingArgs(osArgs)` returns the words the library classifies the invocation by, or `nil` when hop has already decided the invocation is use. The words are the process's own arguments on a direct call, and the words after `--shim-plan` (found with the existing `extractShimPlan`) on a shim call, because those are what the user typed at the shim. hop's `-v` is first rewritten to `--version`, the only spelling of the version probe the library knows. Then, following hop's grammar:

- **No words, a leading flag, a subcommand, or a completion entrypoint**: the words are passed as typed. The library's own list then skips `shell-init`, `completion`, `__complete`, `__completeNoDesc`, `help-dump`, `help`, `version`, `update`, and anything with `--help`, `-h` or `--version`. So `hop --shim-plan shell-init zsh` is housekeeping.
- **A selection whose action the shim carries out** (shim call; no action, `cd`, or tool-form such as `hop webapp ls -h`): `nil`, which counts. The `--shim-plan` call is the only run of the binary, and a `-h` there belongs to the command the shim runs.
- **A selection whose action the binary parses itself** (`where`, `open`, a batch verb per the new `isBinaryVerb` helper in `shim_plan.go`, or anything on a direct call): the action's words are passed with the selection replaced by the placeholder `<selection>`. `hop webapp where --help` therefore stays a request for hop's help, and a repo whose name is a housekeeping word (`hop version where`) is not mistaken for one.

`isBinaryVerb` is the predicate `classifySingular` already used inline (`where`, `open`, or a batch verb), lifted into a function so both callers share it. The classifier's behaviour is unchanged.

Checked and found to need nothing: the emitted `shell-init` script installs no prompt hook (`precmd`, `chpwd`, `PROMPT_COMMAND`); it defines `hop()`, `h()` and the cobra completion, whose only calls to the binary are `--shim-plan`, the passthrough re-run, and `__complete`.

Counted on purpose: `hop skill` (not on the library's housekeeping list; an agent reading the bundle is about to use hop), and a PASSTHROUGH command counted at its `--shim-plan` call (the direct re-run that follows finds the day already sent).

### 3. Tests through the wiring function (`src/cmd/hop/telemetry_test.go`)

All tests call `runWithPing` with a stand-in command and use `telemetrytest.Isolate(t, server.URL)` with a local `httptest` server, so nothing can reach the real collector and CI's `CI=true` does not switch the sender off. `telemetrytest.SetNow` fixes the clock.

- A release version (`v1.2.3`) pings once; a second run the same day sends nothing; the next day sends again; the ping names the tool `hop`.
- Nothing is sent with `DO_NOT_TRACK=1`, from `dev` or a `git describe` build, or for `shell-init zsh`, `__complete`, `--help`, `--version`, `-v`, `webapp where --help`, and the same housekeeping reached through `--shim-plan`.
- Use counts: bare picker, a jump, tool-form, tool-form whose command takes `-h` or `-v`, `--all pull`, a management subcommand, `webapp where` directly and through the shim, and a selection spelled `version`.
- The wrapper runs the command exactly once and hands back its exit code unchanged (0, 1, 2, 3, 130).
- `pingArgs` table test.

### 4. Dependency (`src/go.mod`, `src/go.sum`)

`github.com/sahil87/shll/src/telemetry v0.1.0` (standard library only, `go 1.21`; hop's `go 1.22` directive is unchanged). `telemetrytest` is imported from the test file only.

The library uses `net/http`, which hop did not link before. Measured with the release workflow's flags (`CGO_ENABLED=0 go build -ldflags "-X main.version=..." ./cmd/hop`, linux/amd64, go1.27.4): 8,186,004 bytes before, 14,397,193 bytes after (+6,211,189, +76%). Start-up of `hop --shim-plan ls` went from about 1.5 ms to about 1.8 ms. All four release targets build.

### 5. Constitution Principle II carve-out (`fab/project/constitution.md`)

Principle II ("No Database") forbids a cache file or persistent state store. The sender keeps `~/.config/shll/telemetry.json` and send markers under `~/.local/state/shll/telemetry/`. One paragraph is added under Principle II naming those files (with their `.lock` and `.disabled` sidecars), stating that no `hop` command reads or writes them to decide what it does, that stdout and exit codes are the same whether or not they exist and the only thing that depends on them is the library's one-time notice on stderr, and that the carve-out must not be widened or used as precedent. Version 1.2.1 to 1.3.0 (a new rule is a minor bump, as 1.1.0 to 1.2.0 was), Last Amended 2026-12-06.

### 6. README "Telemetry" section (`README.md`)

A short `## Telemetry` section between Gotchas and Reference: what is sent, what is not, the 24 hours after the toolkit's one-time notice (printed by the first tool run on a terminal, or shown in HexoKit's UI), that CI and builds without a release stamp send nothing, that `shll telemetry disable` or `DO_NOT_TRACK=1` turns it off, and absolute links to https://telemetry.hexokit.com and the contract (`https://github.com/sahil87/shll/blob/main/src/telemetry/contract-v1.md`).

### Checked against the constitution, code-quality and code-review rules

- **I Security First**: no process execution is added.
- **II No Database**: amended, section 5.
- **III Convention Over Configuration**: hop adds no flag, env var or config key. `DO_NOT_TRACK`, `CI` and `XDG_STATE_HOME` are read by the library.
- **IV Wrap, Don't Reinvent**: the shared library is called; none of its rules are copied.
- **VI Minimal Surface Area**: no new subcommand or flag. The opt-out command lives in `shll`.
- **Test Integrity**: tests assert the brief's behaviour through production wiring; no production code exists only for a test (the `run func() int` parameter is how `main` passes its two exit paths).
- **Cross-Platform**: darwin and linux, arm64 and amd64, all build with `CGO_ENABLED=0`.
- **Toolkit Standards**: `readme-extraction` (new section is above any footer heading, links absolute, no images); `shell-init` (stdout stays eval-safe: the library never writes to stdout); `version` (the probe is housekeeping and returns before any file is read); `help-dump` and `update` unchanged; `config-home` (hop's own config path is untouched; the sender's state dir holds only droppable files, and its config file belongs to `shll`); `principles` 2 (the one-time notice goes to stderr) and 6 (the carve-out above); `pr-evidence` (handled at ship).
- **code-quality**: the tool name is a named constant; the new functions are small; existing `extractShimPlan` and `isKnownSubcommand` are reused; tests sit beside the code.
- **code-review**: no project-specific rules are defined.

## Affected Memory

- `cli/telemetry`: (new) the wiring (`runWithPing`, `pingArgs`), which invocations count and which do not, what the library decides, the files it keeps and the Principle II carve-out, the opt-outs, how the tests isolate the sender
- `architecture/package-layout`: (modify) `telemetry.go` and `telemetry_test.go` in the tree, the new dependency in the conventions table and the `go.mod` line, `main()` now exits through `runWithPing`
- `cli/subcommands`: (modify) the `--shim-plan` and `translateExit` exit paths now return their code to `runWithPing` instead of calling `os.Exit`
- `build/local`: (modify) the stamped version now also decides telemetry eligibility: only an exact `vX.Y.Z` or `X.Y.Z` stamp sends

## Impact

- `src/cmd/hop/main.go` (27 lines changed), `src/cmd/hop/telemetry.go` (new, about 100 lines), `src/cmd/hop/telemetry_test.go` (new, about 235 lines), `src/cmd/hop/shim_plan.go` (one predicate lifted into `isBinaryVerb`), `src/go.mod`, `src/go.sum`, `README.md`, `fab/project/constitution.md`.
- New runtime dependency and `net/http` in the binary: +6.2 MB on linux/amd64.
- Observable only in a release-stamped build: a one-time notice on stderr when stderr is a terminal, the sender's files under `~/.config/shll/` and `~/.local/state/shll/telemetry/`, and from 24 hours later at most one HTTPS request per UTC day. stdout and exit codes are unchanged in every build.
- No release is cut by this change. A release is what turns the ping on for users.

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Tool name is exactly `hop`; the version passed is the ldflags-stamped `main.version` | Stated in the brief; `hop` is on the contract's allowlist | S:95 R:90 A:95 D:95 |
| 2 | Certain | Both exit paths (`--shim-plan` and cobra) return their code to one wrapper, `runWithPing`, which is also what the tests drive | Stated in the brief; `main` had exactly two `os.Exit` sites | S:95 R:90 A:95 D:90 |
| 3 | Certain | A `--shim-plan` call is classified by the words after the flag, not by its own argv | The brief asks for wrapper plumbing to be found; for CD and RUN_IN_PARENT plans this call is the only run of the binary, and housekeeping re-run through the shim would otherwise count | S:80 R:85 A:85 D:75 |
| 4 | Confident | A selection is never classified by its spelling; an action the shim runs counts outright, and an action the binary parses is classified by its words | "When unsure, count it": `hop webapp ls -h` through the shim runs `ls -h` in the repo, which is use; `hop webapp where --help` prints hop's help, which is not | S:65 R:85 A:80 D:65 |
| 5 | Confident | `hop skill` counts as use | It is not on the library's housekeeping list and the brief says to count when unsure | S:60 R:90 A:70 D:65 |
| 6 | Certain | No new hop subcommand, flag, env var or config key | The library owns every rule and the opt-out lives in `shll`; Constitution III and VI | S:90 R:90 A:95 D:90 |
| 7 | Certain | Constitution goes to 1.3.0 (minor) with one paragraph under Principle II | The brief dictates the content; the size of the bump follows the 1.1.0 to 1.2.0 precedent for an added rule | S:85 R:90 A:80 D:75 |
| 8 | Confident | `docs/specs/` is not edited | Specs are human-curated design intent; no subcommand, flag, stdout or exit code changes | S:60 R:90 A:75 D:70 |
| 9 | Confident | The binary-size increase (+6.2 MB, +76%) is reported, not treated as a blocker | The brief asks for both numbers in the PR body; the cost comes from `net/http` inside the shared library and cannot be reduced from hop's side | S:75 R:80 A:60 D:70 |
| 10 | Confident | The README section sits between Gotchas and Reference | The README has no footer heading, so any position is inside the site slice; this keeps Reference last | S:60 R:95 A:80 D:70 |

10 assumptions (5 certain, 5 confident, 0 tentative, 0 unresolved).
