# Plan: Shared Telemetry Ping

**Change**: 261206-ht42-add-telemetry-ping
**Intake**: `intake.md`

> Adopted change — code authored off-pipeline. Apply was skipped; this plan is reverse-engineered from the branch diff to feed hydrate.

## Requirements

### Wiring in `main`

Every invocation of the binary goes through one function, `runWithPing(osArgs, run)` in `src/cmd/hop/telemetry.go`. It calls `telemetry.Start("hop", version, pingArgs(osArgs))`, runs the command, calls `Wait` on the returned handle, and returns the command's exit code. `main` passes it a closure holding both ways the process used to end: the pre-cobra `--shim-plan` path (`runShimPlan`) and the cobra path (`rootCmd.Execute` followed by `translateExit`). Each now returns its code, and `main` makes the single `os.Exit` call. The root command is still built before anything else, so `rootForCompletion` is set when `pingArgs` asks whether a word is a subcommand.

`Start` returns at once. `Wait` holds the process for at most 300 ms, and only when a ping is in flight. The library writes nothing to stdout, so the plan the shim reads from `hop --shim-plan` and the script `hop shell-init` emits are byte-for-byte what they were. Exit codes are passed through untouched.

The version is the existing `main.version` variable. A release build is stamped with the tag (`vX.Y.Z`); the library accepts the leading `v`. `dev` and `git describe` forms such as `v0.2.7-3-g4c55a96` are development builds and send nothing.

### What counts as use

The library skips housekeeping by looking at the arguments it is given: a first word of `shell-init`, `completion`, `__complete`, `__completeNoDesc`, `help-dump`, `help`, `version` or `update`, or any `--help`, `-h` or `--version` before a `--`. `pingArgs` decides which words it sees.

- The words are the process's own arguments on a direct call and the words after `--shim-plan` on a shim call, which are what the user typed at the shell function. hop's `-v` is rewritten to `--version` first, because the library only knows the long spelling.
- When there are no words, or the first is a flag, a subcommand or a completion entrypoint, the words go to the library as typed. `hop shell-init zsh`, `hop --help`, `hop -v` and `hop update` typed in a shell that has the shim stay housekeeping.
- When the first word is a selection and the shim carries out the action (a bare jump, `cd`, or tool-form such as `hop webapp ls -h`), `pingArgs` returns `nil`, which counts. For these the `--shim-plan` call is the only time the binary runs.
- When the first word is a selection and the binary parses the action itself (`where`, `open`, a batch verb, or any direct call), the action's words go to the library behind the placeholder `<selection>`. `hop webapp where --help` is housekeeping, `hop webapp where` is use, and a repo called `version` is not read as the library's `version` verb.

`isBinaryVerb` in `shim_plan.go` names the verbs the binary runs for a selection. `classifySingular` and `pingArgs` both use it.

`hop skill` counts as use. The `shell-init` script installs no prompt hook, so nothing calls the binary on every prompt.

### Tests

`src/cmd/hop/telemetry_test.go` drives `runWithPing` with a stand-in command. Every test calls `telemetrytest.Isolate` with a local `httptest` server, which gives the sender a temporary `HOME`, clears `CI` and `DO_NOT_TRACK`, and records the notice as already shown; `telemetrytest.SetNow` fixes the clock, and it is set before `Isolate` because `Isolate` dates the notice from the sender's clock. The tests cover: one ping per day for a release version and the tool name it carries; nothing with `DO_NOT_TRACK=1`, from development builds, or for housekeeping reached directly or through the shim; use through the shim; `-v` and `webapp where --help` as housekeeping; a selection spelled `version` as use; the exit code and single execution of the command; and the `pingArgs` table.

### Dependency and binary size

`src/go.mod` requires `github.com/sahil87/shll/src/telemetry v0.1.0`, a standard-library-only module. hop's `go 1.22` directive is unchanged. The library brings `net/http` into the binary: 8,186,004 bytes before and 14,397,193 bytes after on linux/amd64 with the release workflow's flags.

### Constitution

Principle II gains one paragraph, the telemetry carve-out: the sender's files (`~/.config/shll/telemetry.json` and the markers under `~/.local/state/shll/telemetry/`, or `$XDG_STATE_HOME/shll/telemetry/`) with their `.lock` and `.disabled` sidecars, are the library's; no `hop` command reads or writes them to decide what it does; stdout and exit codes do not depend on them, and the one thing that does is the library's one-time notice on stderr; and the carve-out is not to be widened or used as precedent. The constitution is at 1.3.0, amended 2026-12-06.

### README

A `## Telemetry` section sits between Gotchas and Reference. It says what is sent and what is not, that nothing is sent for 24 hours after the toolkit's one-time notice (printed by the first tool run on a terminal, or shown in HexoKit's UI), that CI and builds without a release stamp send nothing, how to turn it off (`shll telemetry disable` or `DO_NOT_TRACK=1`), and links to the public numbers and the contract with absolute URLs.

### Design Decisions

#### One wrapper around both exit paths
**Decision**: `main` hands its two exit paths to `runWithPing` as a closure and calls `os.Exit` once with the result.
**Why**: `Wait` must run on every path that ends the process, and a single function is what the tests drive, so the tested wiring is the production wiring.
**Rejected**: Calling `ping.Wait()` before each `os.Exit` in `main`. A later exit path could forget it, and nothing could test it without running the binary.
*Introduced by*: 261206-ht42-add-telemetry-ping

#### A `--shim-plan` call is classified by the words the user typed
**Decision**: `pingArgs` gives the library the words after `--shim-plan` instead of the call's own arguments.
**Why**: The shim runs `hop --shim-plan "$@"` before every command. For a jump or a tool-form run it is the only run of the binary, so it must be able to count; for housekeeping typed through the shim it must not. The library checks the first argument, which would always be `--shim-plan`.
**Rejected**: Never counting `--shim-plan` calls, which would miss every jump, the main thing hop is used for. Always counting them, which would count `hop shell-init zsh` each time an rc file is re-sourced in a live shell.
*Introduced by*: 261206-ht42-add-telemetry-ping

#### A selection is classified by its action, never by its spelling
**Decision**: When the first word is a selection, `pingArgs` returns `nil` (use) if the shim carries out the action, and otherwise the action's words behind the placeholder `<selection>`.
**Why**: The words after a selection are either a command the shim runs in the repo, whose `-h` or `--version` is addressed to that command, or a verb the binary parses, where `--help` asks for hop's help. A repo can be called anything, so its name must not reach the library's first-word check.
**Rejected**: Passing every word as typed, which skips `hop webapp ls -h` and any jump to a repo called `version`. Passing only the selection, which counts `hop webapp where --help`.
*Introduced by*: 261206-ht42-add-telemetry-ping

#### `-v` is spelled out as `--version`
**Decision**: `pingArgs` rewrites `-v` to `--version` before the library sees the words, stopping at `--`.
**Why**: Cobra gives the root command `-v` as a shorthand for `--version`. The library skips `--version` as a version probe and does not know hop's shorthand.
**Rejected**: Leaving it, which counts `hop -v` as use.
*Introduced by*: 261206-ht42-add-telemetry-ping

#### hop adds no telemetry surface of its own
**Decision**: No subcommand, flag, environment variable or config key. The opt-out is `shll telemetry disable` or `DO_NOT_TRACK=1`, both handled by the library.
**Why**: Constitution III and VI, and one opt-out for the whole toolkit is the point of the shared library.
**Rejected**: A `hop telemetry` subcommand, which would duplicate `shll telemetry` and give two places to look.
*Introduced by*: 261206-ht42-add-telemetry-ping

## Tasks

- [x] Adopted: implementation authored outside the pipeline (see branch `261206-ht42-add-telemetry-ping`, formerly `telemetry-ping`).

## Acceptance

- [x] Adopted: code already authored; a diff-only review runs in this pipeline.

## Assumptions

0 assumptions.

## Deferred Findings

- should-fix — `src/cmd/hop/telemetry.go:94` — The `-v` rewrite ignores how Cobra parses the argument. `hop -v=true` prints the version but can send a ping. Conversely, in `hop clone --name -v <url>`, `-v` is the destination name, yet the rewrite suppresses the ping for the clone. Cover both cases through the direct and shim paths.
