# Plan: Delegate `hop update` to `shll` and Publish `checksums.txt`

**Change**: 261216-cxyg-delegate-update-to-shll-and-checksums
**Intake**: `intake.md`

## Requirements

### Subprocess Boundary: `internal/proc`

#### R1: Centralized `PATH` Lookup via `internal/proc`
`src/internal/proc` SHALL expose `LookPath(file string) (string, error)` wrapping `exec.LookPath`, returning `ErrNotFound` when `exec.ErrNotFound` occurs, so no production package outside `internal/proc` imports `os/exec` (Constitution Principle I).

- **GIVEN** a binary that exists on `PATH` (e.g. `sh`)
- **WHEN** `proc.LookPath("sh")` is called
- **THEN** it returns the resolved path and a `nil` error

- **GIVEN** a binary name that does not exist on `PATH`
- **WHEN** `proc.LookPath("this-binary-does-not-exist-xyz123")` is called
- **THEN** it returns `""` and an error matching `errors.Is(err, proc.ErrNotFound)`

### CLI Update Delegation: `internal/update` and `cmd/hop`

#### R2: Delegate `hop update` to `shll update hop` with Homebrew Fallback and Dev-Build Degradation
`internal/update.Run` SHALL classify the running binary's install origin and dispatch updates according to `shll standards update`:

1. `isShllManaged()` SHALL inspect both `os.Executable()` and `filepath.EvalSymlinks` (slash-normalized) and return `true` when either path contains `/shll/libexec/` or `/shll/bin/`, or sits under `<filepath.Clean(SHLL_HOME)>/libexec/` or `<filepath.Clean(SHLL_HOME)>/bin/` when `SHLL_HOME` is non-empty.
2. `isBrewInstalled()` SHALL retain the existing `/Cellar/` substring check on the symlink-resolved executable path.
3. When the binary is neither `shll`-managed nor Homebrew-installed (dev build / hand-placed binary), `Run` SHALL print manual-update guidance naming both `shll` and Homebrew to `out` and return `nil` (exit `0`) without invoking `shll` or `brew`.
4. When the binary is `shll`-managed OR Homebrew-installed AND `shll` is found on `PATH` via `proc.LookPath("shll")`, `Run` SHALL invoke `proc.RunForeground(context.Background(), "", shllPath, "update", "hop")` (streaming stdio, prompt-free, unbounded foreground execution), treating `skipBrewUpdate` as a silent no-op. If `shll` exits `0`, `Run` returns `nil`; if `shll` exits non-zero with code `N`, `Run` SHALL return `*ExitError{Code: N}`; if exec fails, `Run` returns a wrapped error.
5. When `shll` is NOT on `PATH` AND the binary is Homebrew-installed (`/Cellar/`), `Run` SHALL execute the existing Homebrew fallback (`brew update --quiet` unless `skipBrewUpdate`, `brew info --json=v2 sahil87/tap/hop`, up-to-date short-circuit, unbounded foreground `brew upgrade sahil87/tap/hop`, graceful SIGTERM+grace timeout policy via `proc.RunGraceful`, missing-`brew` hint + `proc.ErrNotFound`).
6. When `shll` is NOT on `PATH` AND the binary is `shll`-managed (not `/Cellar/`), `Run` SHALL write an actionable stderr hint (`hop update: shll not found on PATH (required to update a shll-managed install).`) to `errOut` and return `proc.ErrNotFound`.

- **GIVEN** `hop` is `shll`-managed and `shll` is on `PATH`
- **WHEN** `update.Run("v0.1.0", false, out, errOut)` runs and `shll update hop` exits `0`
- **THEN** `shll update hop` is invoked in the foreground, `brew` is never invoked, and `Run` returns `nil`

- **GIVEN** `hop` is `shll`-managed and `shll` is on `PATH`
- **WHEN** `update.Run("v0.1.0", true, out, errOut)` runs and `shll update hop` exits `2`
- **THEN** `shll update hop` is invoked (`--skip-brew-update` is a no-op) and `Run` returns `*ExitError{Code: 2}`

- **GIVEN** `hop` is Homebrew-installed (`/Cellar/`) and `shll` is on `PATH`
- **WHEN** `update.Run("v0.1.0", false, out, errOut)` runs
- **THEN** `shll update hop` is invoked (migrating off Homebrew) and `brew` is never invoked

- **GIVEN** `hop` is Homebrew-installed (`/Cellar/`) and `shll` is NOT on `PATH`
- **WHEN** `update.Run("v0.1.0", true, out, errOut)` runs
- **THEN** the Homebrew fallback runs, skipping `brew update` and running `brew info` + unbounded `brew upgrade sahil87/tap/hop`

- **GIVEN** `hop` is `shll`-managed (not `/Cellar/`) and `shll` is NOT on `PATH`
- **WHEN** `update.Run("v0.1.0", false, out, errOut)` runs
- **THEN** `errOut` receives the missing-`shll` hint and `Run` returns `proc.ErrNotFound`

- **GIVEN** `hop` is a dev build (neither `shll`-managed nor `/Cellar/`)
- **WHEN** `update.Run("v0.1.0", false, out, errOut)` runs
- **THEN** `out` contains `"was not installed via shll or Homebrew"`, neither `shll` nor `brew` is invoked, and `Run` returns `nil`

#### R3: Cobra Wiring, Compatibility Flag, Exit-Code Passthrough, and User Docs
`cmd/hop/update.go` SHALL wire `hop update` so that:
- `Short` is `"self-update the hop binary"`.
- `--skip-brew-update` remains an accepted boolean flag whose literal name appears in `hop update --help` (frozen textual contract for older `shll` releases), with help text explaining it is a no-op when delegating to `shll` and skips internal `brew update` on the Homebrew fallback path.
- `*update.ExitError` returned by `update.Run` is translated to `&errExitCode{code: exitErr.Code}` (empty message, preserving `shll`'s exact exit code without duplicate stderr output).
- `proc.ErrNotFound` remains translated to `errSilent` (exit `1`).
- User-facing `hop update` descriptions in `src/cmd/hop/skill.md` and `README.md` reflect `shll` delegation with Homebrew fallback.

- **GIVEN** `hop update --help` is invoked
- **WHEN** stdout is inspected
- **THEN** `--skip-brew-update` appears verbatim in the output

- **GIVEN** `update.Run` returns `&update.ExitError{Code: 42}`
- **WHEN** `hop update` runs through `translateExit`
- **THEN** the process exit code is `42` and no duplicate error message is written to stderr

### Release Pipeline: `.github/workflows/release.yml`

#### R4: Generate and Upload `checksums.txt` on GitHub Releases
`.github/workflows/release.yml` SHALL generate `dist/checksums.txt` covering all four cross-compiled `hop-{os}-{arch}.tar.gz` tarballs with `LC_ALL=C sha256sum hop-*.tar.gz > checksums.txt` after the cross-compile loop and attach `dist/checksums.txt` alongside `dist/*.tar.gz` in the `Create GitHub Release` step (`softprops/action-gh-release`). The `Update Homebrew tap` step SHALL remain intact.

- **GIVEN** the `Cross-compile` step finishes building `hop-darwin-arm64.tar.gz`, `hop-darwin-amd64.tar.gz`, `hop-linux-arm64.tar.gz`, and `hop-linux-amd64.tar.gz` in `../dist`
- **WHEN** `(cd ../dist && LC_ALL=C sha256sum hop-*.tar.gz > checksums.txt)` runs
- **THEN** `dist/checksums.txt` contains four SHA256 lines for all four `hop-*.tar.gz` archives and `Create GitHub Release` uploads both `dist/*.tar.gz` and `dist/checksums.txt`

### Design Decisions

#### Typed `update.ExitError` for Delegated Exit-Code Passthrough
**Decision**: Export `ExitError{Code int}` in `internal/update` and map it to `&errExitCode{code: exitErr.Code}` in `cmd/hop/update.go`.
**Why**: Preserves the existing separation where `internal/update` stays free of cobra/`main` sentinels while satisfying `shll standards update`'s requirement to return `shll`'s exact exit code without printing a duplicate error message after `shll` already wrote to stderr.
**Rejected**: Returning `fmt.Errorf("shll update exited with code %d", code)` (collapses all non-zero exit codes to `1` and double-prints an error line on stderr).
*Introduced by*: 261216-cxyg-delegate-update-to-shll-and-checksums

#### Dual Raw + Symlink-Resolved Path Inspection for `isShllManaged`
**Decision**: Check both `os.Executable()` and `filepath.EvalSymlinks(self)` against `/shll/libexec/`, `/shll/bin/`, and (when `SHLL_HOME` is set) `$SHLL_HOME/libexec/` and `$SHLL_HOME/bin/`.
**Why**: `shll` installs `bin/hop` as a relative symlink into `libexec/hop/<ver>/hop` and supports `SHLL_HOME` overrides for tests and custom locations; inspecting both forms catches standard XDG installs, custom `SHLL_HOME` installs, and direct-in-`bin` placements without false positives on `/Cellar/` or dev builds.
**Rejected**: Checking only `filepath.EvalSymlinks` against a hardcoded `$HOME/.local/share/shll/` prefix (breaks under `XDG_DATA_HOME` or `SHLL_HOME` overrides).
*Introduced by*: 261216-cxyg-delegate-update-to-shll-and-checksums

## Tasks

### Phase 1: Subprocess Boundary

- [x] T001 Add `proc.LookPath` wrapper in `src/internal/proc/proc.go` and unit tests in `src/internal/proc/proc_test.go` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Implement `shll update hop` delegation, `isShllManaged` / `isShllPath`, `ExitError`, Homebrew fallback preservation, and dev-build hint in `src/internal/update/update.go` alongside comprehensive unit tests in `src/internal/update/update_test.go` <!-- R2 -->

### Phase 3: Integration & Release Workflow

- [x] T003 Update `src/cmd/hop/update.go`, `src/cmd/hop/update_test.go`, `src/cmd/hop/skill.md`, and `README.md` for `Short`, `--skip-brew-update` help text, `*update.ExitError` exit-code passthrough, and updated `hop update` docs <!-- R3 -->
- [x] T004 [P] Generate `dist/checksums.txt` in `Cross-compile` and attach it in `Create GitHub Release` in `.github/workflows/release.yml` <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `src/internal/proc/proc.go` exposes `LookPath(file string) (string, error)` mapping `exec.ErrNotFound` to `proc.ErrNotFound`, with passing unit tests in `src/internal/proc/proc_test.go`
- [x] A-002 R2: `src/internal/update/update.go` delegates `hop update` to `shll update hop` via `proc.RunForeground` when `shll` is on `PATH` and the binary is `shll`-managed or `/Cellar/` Homebrew-installed, keeps the `/Cellar/` Homebrew fallback when `shll` is absent, errors with hint + `proc.ErrNotFound` when `shll`-managed and `shll` is absent, and exits `0` with manual-update guidance for dev builds
- [x] A-003 R3: `src/cmd/hop/update.go` uses `Short: "self-update the hop binary"`, retains `--skip-brew-update` in `--help`, translates `*update.ExitError` to `&errExitCode{code}` without duplicate stderr, and `src/cmd/hop/skill.md` + `README.md` reflect the new update behavior
- [x] A-004 R4: `.github/workflows/release.yml` runs `(cd ../dist && LC_ALL=C sha256sum hop-*.tar.gz > checksums.txt)` after building all four tarballs and attaches `dist/checksums.txt` alongside `dist/*.tar.gz` in `softprops/action-gh-release`

### Behavioral Correctness

- [x] A-005 R2: Passing `--skip-brew-update` on the `shll` delegation path is a silent no-op (still runs `shll update hop`, never invokes `brew`), while on the `/Cellar/` Homebrew fallback path it still skips `brew update --quiet` and preserves the unbounded `brew upgrade` + graceful `brew update`/`brew info` timeout policy
- [x] A-006 R3: `hop update --help` continues to advertise the exact literal `--skip-brew-update` flag and `hop --help` shows the updated `Short` description

### Scenario Coverage

- [x] A-007 R2: Unit tests in `src/internal/update/update_test.go` cover `isShllPath` (standard `shll/libexec`, `shll/bin`, custom `SHLL_HOME`, `/Cellar/`, dev path), `shll`-managed delegation (exit 0 and non-zero `*ExitError`), Homebrew-to-`shll` migration, Homebrew fallback when `shll` absent, missing `shll` on `shll`-managed install, and dev-build no-op
- [x] A-008 R3: Full test suite (`go test ./...` under `src/`) passes with zero failures, including `cmd/hop/update_test.go` and `cmd/hop/help_dump_test.go`

### Edge Cases & Error Handling

- [x] A-009 R2: Non-zero exit code from `shll update hop` propagates intact through `*update.ExitError` and `translateExit`, and missing `shll` on a `shll`-managed install prints one stderr hint line and exits `1` without double-printing

### Code Quality

- [x] A-010 Pattern consistency: New code follows existing package-level test seams (`internal/update`), error handling (`internal/proc.ErrNotFound`, `cmd/hop.errExitCode`), and naming conventions
- [x] A-011 No unnecessary duplication: Existing `proc.RunForeground`, `proc.RunGraceful`, and Homebrew fallback logic are reused cleanly with focused functions (no god functions > 50 lines without clear reason, no magic strings without named constants)

### Security

- [x] A-012 R1: No production file outside `src/internal/proc/` imports `os/exec`; all subprocess invocations use explicit argument slices via `exec.CommandContext`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change retains the Homebrew fallback path, `--skip-brew-update` compatibility flag, and Homebrew tap release step per plan requirements without making existing code redundant.

## Deferred Findings

- scope — `docs/specs/cli-surface.md:29,371-400,448` — spec still describes `hop update` as Homebrew-only (`was not installed via Homebrew`); refresh via `/docs-hydrate-specs` after hydrate.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Route `shll` lookup and execution through `internal/proc` (`proc.LookPath` + `proc.RunForeground`) | Constitution Principle I forbids importing `os/exec` outside `internal/proc` | S:95 R:95 A:100 D:95 |
| 2 | Certain | Check both raw `os.Executable()` and `filepath.EvalSymlinks` against `/shll/libexec/`, `/shll/bin/`, and `$SHLL_HOME/{libexec,bin}/` | Handles symlinked `shll/bin/hop` → `shll/libexec/hop/<ver>/hop` and `SHLL_HOME` overrides cleanly | S:85 R:90 A:85 D:85 |
| 3 | Confident | Propagate non-zero `shll update hop` exit codes via exported `update.ExitError{Code int}` mapped to `&errExitCode{code}` in `cmd/hop/update.go` | Preserves `shll`'s exit code without duplicate stderr lines and keeps `internal/update` free of cobra/`main` sentinels | S:70 R:90 A:85 D:80 |

3 assumptions (2 certain, 1 confident, 0 tentative).
