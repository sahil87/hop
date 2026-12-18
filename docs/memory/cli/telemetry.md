---
description: "The toolkit usage ping inside `hop`: `runWithPing` wraps every invocation and makes no network request (the shared telemetry library records the use locally and starts `shll telemetry flush`), `pingArgs` decides which typed words the library classifies (direct and `--shim-plan` calls, a non-leading root `-v` spelled out, selections by action), what counts as use, the library's files and the Constitution I and II exceptions, and how tests isolate the sender and pin the binary to no network code"
type: memory
---
# Telemetry

**Domain**: cli

## Overview

`hop` records that it was used, once per UTC day, through the toolkit's shared library `github.com/sahil87/shll/src/telemetry` (v0.2.0, standard library only). hop makes no network request. The library writes the use to a local file and starts `shll telemetry flush` in the background, and that command sends the ping. On a machine without `shll` (or a running HexoKit daemon, which sends recorded uses too) the use is recorded and never sent. hop's part is small: it says who is asking (tool name `hop`, the stamped `version`) and which words the user typed. The library decides everything else, and the payload and the collector's answers are in the [contract](https://github.com/shllai/shll-cli/blob/main/src/telemetry/contract-v1.md). The public numbers are at <https://telemetry.hexokit.com>. hop adds no command, flag, environment variable or config key for it.

## Requirements

### Requirement: One wrapper around every exit path

Every invocation goes through `runWithPing(osArgs, run)` in `src/cmd/hop/telemetry.go`. It calls `telemetry.Start("hop", version, pingArgs(osArgs))`, runs `run`, calls `Wait` on the returned handle, and returns the code `run` returned. `main` (`main.go`) builds the root command and sets `rootForCompletion` first, so `pingArgs` can ask whether a word is a subcommand. It then calls `os.Exit(runWithPing(os.Args, func() int {...}))`. The closure holds both ways a process ends: the pre-cobra `--shim-plan` path (`runShimPlan`) and the cobra path (`rootCmd.Execute` followed by `translateExit`). Both return their code, and `main` makes the single `os.Exit` call.

`Start` returns at once and makes no request. In a release build that is eligible it writes the use to `hop.json` in the library's state directory (the UTC day, hop's version and its install channel) and starts `shll telemetry flush` as a detached process: `shll` resolved on `PATH`, a fixed argument slice, no shell, input and output on the null device, its own session. The uploader is started at most once per day for hop, and again only after 15 minutes while a use is unsent. With no `shll` on `PATH` nothing is started. `Wait` has nothing to wait for outside tests and returns at once. The library writes nothing to stdout and returns no error, so stdout, the `--shim-plan` plan the shim reads, the `shell-init` script and every exit code are the same whether or not a use is recorded or sent.

#### Scenario: Exit code passes through
- **GIVEN** a command that returns exit code 3
- **WHEN** it runs under `runWithPing`
- **THEN** the command runs once and `runWithPing` returns 3

### Requirement: `pingArgs` chooses the words the library classifies

The library skips housekeeping by reading the arguments it receives: a first word of `shell-init`, `completion`, `__complete`, `__completeNoDesc`, `help-dump`, `help`, `version`, `update`, `skill` or `-v`, or any `--help`, `-h` or `--version` before a `--`. `pingArgs(osArgs)` (`osArgs[0]` is the binary name) returns the words the library receives, or `nil` when hop has already decided the invocation is use. An empty `osArgs` gives `nil`.

- **Source of the words.** A direct call uses `osArgs[1:]`. A call carrying `--shim-plan` (found by `extractShimPlan`) uses the words after the flag, which are what the user typed at the shell function. The shim runs `hop --shim-plan "$@"` before every command, so the call's own first argument is always `--shim-plan`.
- **As typed.** With no words, a completion entrypoint (`isCompletionToken`) or a subcommand (`isKnownSubcommand`, read from the live cobra tree), the words go to the library unchanged. `hop shell-init zsh`, `hop skill` and `hop update` stay housekeeping on both a direct call and a shim call. No subcommand has a `-v` flag, so `hop ls -v` is a usage error that reaches the library as typed and counts.
- **A root `-v` after the first word is spelled out.** Every other word list is parsed by the root command, to which cobra gives `-v` as a shorthand for `--version`, accepted anywhere before a `--`: `hop --all -v`, `hop webapp -v` and `hop webapp where -v` print the version. The library reads `-v` as the version probe only when it is the first word, so `spellOutVersionFlag` rewrites each later `-v` before a `--` to `--version` and leaves a leading one as typed.
- **A leading flag.** With a first word that starts with `-`, the words go to the library after that rewrite. `hop --help` and `hop -v` stay housekeeping on both a direct call and a shim call.
- **A selection whose action the shim carries out** (a bare jump, `cd`, tool-form such as `hop webapp ls -h`; on a shim call, anything whose action is empty or does not start with a binary verb): `pingArgs` returns `nil`, which counts. The `--shim-plan` call is the only time the binary runs for these, and a `-h` there belongs to the command the shim runs.
- **A selection whose action the binary parses** (`where`, `open`, a batch verb per `isBinaryVerb` in `shim_plan.go`, or any selection on a direct call): the library receives the placeholder `<selection>` followed by the action's words. `hop webapp where --help` and `hop webapp where -v` are housekeeping, `hop webapp where` is use, and a repo named `version` is never read as the library's `version` verb.

#### Scenario: Housekeeping through the shim
- **GIVEN** a shell with the shim
- **WHEN** the user types `hop shell-init zsh`
- **THEN** the `--shim-plan` call is classified by `shell-init zsh` and records nothing

#### Scenario: A jump is use
- **GIVEN** a shell with the shim and a repo `webapp`
- **WHEN** the user types `hop webapp`
- **THEN** `pingArgs` returns `nil` and the call counts

### Requirement: What counts as use

Use is any invocation the rules above do not classify as housekeeping: jumps, `cd`, tool-form runs, `where`, `open`, the batch verbs, `ls`, `add`, `rm`, `clone` and `config`. `hop skill` is not use. The `shell-init` script installs no prompt hook, so nothing calls the binary on every prompt and a use cannot be recorded by a shell merely being open.

## What the library decides

hop passes these on and does not duplicate them (see the library README for the full table):

- At most one ping per tool per UTC day. A use that cannot be sent on its own UTC day is dropped.
- Who sends: `shll telemetry flush`, or the HexoKit daemon. A machine with neither, or with a `shll` too old to know `telemetry flush`, is not counted.
- Nothing from a development build. Only an exact `X.Y.Z` or `vX.Y.Z` stamp is a release; `dev` and `git describe` forms with a suffix such as `v0.2.7-3-g4c55a96` are development builds (see [build/local](/build/local.md)).
- Nothing when `CI` is set, when `DO_NOT_TRACK` is set to anything but `0`, or after `shll telemetry disable`.
- A one-time notice on stderr, printed by the first eligible run on a machine only when stderr is a terminal; nothing is recorded or sent until 24 hours after the notice was first shown. A process without a terminal on stderr never shows the notice, so an agent or script alone never starts the 24-hour clock. HexoKit's UI can also record the notice.

## Files, the uploader process and the Constitution exceptions

The library keeps `~/.config/shll/telemetry.json` (install ID and opt-out) and small files under `~/.local/state/shll/telemetry/` (or `$XDG_STATE_HOME/shll/telemetry/`): one per tool (`hop.json`: the last day sent and, until it is sent, the use recorded today) and `notice.json`. Each has a `.lock` sidecar, and the config file also has a `.disabled` sidecar. Constitution Principle II (version 1.4.0) carries a carve-out for exactly these files: they belong to the library, no `hop` command reads or writes them to decide what it does, stdout and exit codes do not depend on them, the one thing that does is the library's one-time notice on stderr, and the carve-out is not to be widened or used as precedent.

Constitution Principle I carries the second exception, for the one process hop's own code does not start. The library starts `shll telemetry flush` with `exec.Command`, outside `internal/proc`: an explicit, fixed argument slice, no shell, nothing from the user or `hop.yaml` in it, input and output on the null device, detached in its own session so that it outlives `hop`. It has no context or timeout from hop, and the child bounds its own run. hop does not wait for it or read from it. Every process hop's own code starts still goes through `internal/proc` (see [architecture/wrapper-boundaries](/architecture/wrapper-boundaries.md)), and the exception is not precedent for any other detached process.

## No telemetry surface of its own

hop has no `telemetry` subcommand, flag, environment variable or config key. The opt-outs are `shll telemetry disable` and `DO_NOT_TRACK=1`, both handled by the library. The README's `## Telemetry` section tells users that hop makes no network request, what it records and what `shll telemetry flush` sends, that nothing is recorded or sent for 24 hours after the notice, and how to turn it off.

## Tests

`src/cmd/hop/telemetry_test.go` drives `runWithPing` with a stand-in command rather than a built binary. Each test calls `telemetrytest.Isolate` with a local `httptest` server, which points the sender at that server, gives it a temporary `HOME` (and an empty `XDG_STATE_HOME`), clears `CI` and `DO_NOT_TRACK`, and records the notice as shown long enough ago for sending to be on. Under `Isolate` the upload runs inside the test's own process, so the server sees the ping with no `shll` on `PATH`, and `Wait` gives that upload up to 300 ms. `telemetrytest.SetNow` fixes the sender's clock and is called before `Isolate`, because `Isolate` dates the notice from the sender's clock. `main.version` is stamped per test and restored on cleanup, so no test reaches the real collector or the developer's state. The tests cover one ping per day for a release version with the tool name `hop`; nothing with `DO_NOT_TRACK=1`, from development builds, or for housekeeping reached directly or through the shim, `skill` included; use through the shim; `-v` (leading, after `--all`, after `webapp where`) and `webapp where --help` as housekeeping; `ls -v` and a selection spelled `version` as use; the exit code and single execution of the command; and a table over `pingArgs`.

`TestHopBinaryLinksNoNetworkCode` runs `go list -deps ./cmd/hop` from the module root and fails if the binary's dependencies include `net/http` or `crypto/tls`. The test file imports `net/http` for the local collector; the list leaves out what only tests import.

## Design Decisions

### One wrapper around both exit paths
**Decision**: `main` hands its two exit paths to `runWithPing` as a closure and calls `os.Exit` once with the result.
**Why**: `Start` and `Wait` must bracket every path that ends the process, and a single function is what the tests drive, so the tested wiring is the production wiring.
**Rejected**: Calling `ping.Wait()` before each `os.Exit` in `main`. A later exit path could forget it, and nothing could test it without running the binary.
*Introduced by*: 261206-ht42-add-telemetry-ping

### A `--shim-plan` call is classified by the words the user typed
**Decision**: `pingArgs` gives the library the words after `--shim-plan` instead of the call's own arguments.
**Why**: The shim runs `hop --shim-plan "$@"` before every command. For a jump or a tool-form run it is the only run of the binary, so it must be able to count; for housekeeping typed through the shim it must not. The library checks the first argument, which would always be `--shim-plan`.
**Rejected**: Never counting `--shim-plan` calls, which would miss every jump, the main thing hop is used for. Always counting them, which would count `hop shell-init zsh` each time an rc file is re-sourced in a live shell.
*Introduced by*: 261206-ht42-add-telemetry-ping

### A selection is classified by its action, never by its spelling
**Decision**: When the first word is a selection, `pingArgs` returns `nil` (use) if the shim carries out the action, and otherwise the action's words behind the placeholder `<selection>`.
**Why**: The words after a selection are either a command the shim runs in the repo, whose `-h` or `--version` is addressed to that command, or a verb the binary parses, where `--help` asks for hop's help. A repo can be called anything, so its name must not reach the library's first-word check.
**Rejected**: Passing every word as typed, which skips `hop webapp ls -h` and any jump to a repo called `version`. Passing only the selection, which counts `hop webapp where --help`.
*Introduced by*: 261206-ht42-add-telemetry-ping

### A root `-v` after the first word is spelled out as `--version`
**Decision**: For a word list the root command parses, `pingArgs` rewrites each `-v` after the first word to `--version`, stopping at `--`. A leading `-v` and a subcommand's words are passed as typed.
**Why**: Cobra gives the root command `-v` as a shorthand for `--version` and accepts it anywhere among the root's words, so `hop --all -v` and `hop webapp where -v` print the version. The library skips `--version` anywhere but `-v` only as the first word, because after a verb `-v` can be that verb's own flag.
**Rejected**: Leaving every `-v` to the library, which counts `hop webapp where -v` as use. Rewriting after a subcommand too, which hides `hop ls -v`, a usage error, from the count while every other mistyped command counts.
*Introduced by*: 261206-ht42-add-telemetry-ping; narrowed to non-leading root words with library v0.2.0

### hop adds no telemetry surface of its own
**Decision**: No subcommand, flag, environment variable or config key. The opt-out is `shll telemetry disable` or `DO_NOT_TRACK=1`, both handled by the library.
**Why**: Constitution III and VI, and one opt-out for the whole toolkit is the point of the shared library.
**Rejected**: A `hop telemetry` subcommand, which would duplicate `shll telemetry` and give two places to look.
*Introduced by*: 261206-ht42-add-telemetry-ping

## Cross-references

- Architecture of `main`, `shim_plan.go` and the dependency: [architecture/package-layout](/architecture/package-layout.md)
- The `--shim-plan` protocol and exit codes: [cli/subcommands](/cli/subcommands.md)
- Release versus development stamps: [build/local](/build/local.md)
- Agents and scripts without a terminal: [cli/agent-non-interactive-usage](/cli/agent-non-interactive-usage.md)
