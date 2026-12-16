# Intake: Delegate `hop update` to `shll` and Publish `checksums.txt`

**Change**: 261216-cxyg-delegate-update-to-shll-and-checksums
**Created**: 2026-12-16

## Origin

> Execute step U6 (Flip hop update to delegate up to shll update hop + upload checksums.txt in .github/workflows/release.yml) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md. Read the whole plan first (Decisions and Rules bind you), then implement only the U6 Brief.

One-shot invocation derived from the multi-repo rollout plan `26-12-16-fast-host-link-and-direct-install.md` (Wave 4, Step **U6**) and governed by the toolkit's published `update` standard (`shll standards update`, binding per `fab/project/constitution.md` § Toolkit Standards).

Key plan decisions binding this change (do not reopen):
- **`<tool> update` delegation direction is flipped:** `shll` owns direct GitHub Release binary downloads, SHA256 verification, atomic `rename(2)` swaps into `${XDG_DATA_HOME:-$HOME/.local/share}/shll/`, and legacy Homebrew cleanup. Each sub-tool's standalone `<tool> update` delegates **up** to `shll update <tool>`.
- **Scope is strictly U6 (`hop` repo only):** flip `hop update` to delegate up to `shll update hop` (retaining `/Cellar/` Homebrew fallback when `shll` is absent, dev-build manual hint, and `--skip-brew-update` compatibility flag) + generate and upload `checksums.txt` in `.github/workflows/release.yml`.

## Why

1. **Direct, Brew-free upgrades across the HexoKit toolkit:** `shll` has moved to Option 2 direct GitHub Release downloads (`~/.local/share/shll/bin`, atomic swaps, parallel HTTP with retries, SHA256 verification, legacy Homebrew keg cleanup). Today `hop update` checks only for `/Cellar/` and shells out to `brew update`/`brew info`/`brew upgrade`, which means:
   - A `shll`-installed `hop` binary (living under `~/.local/share/shll/libexec/hop/<ver>/hop` via `bin/hop`) hits the non-Homebrew branch and refuses to update.
   - A legacy Homebrew-installed `hop` binary on a machine that already has `shll` stays stuck on slow Homebrew upgrades instead of migrating cleanly via `shll update hop`.
2. **Fail-closed SHA256 verification for direct downloads:** `shll`'s direct installer verifies every release tarball against GitHub Release API `digest` metadata first and falls back to `checksums.txt` when API metadata is unavailable or rate-limited (`versions.json` fallback). Missing digests fail closed. `.github/workflows/release.yml` currently publishes only `dist/*.tar.gz` without `checksums.txt`.
3. **Toolkit standard conformance:** Constitution § Toolkit Standards binds `hop` to `shll standards update`, which requires both `shll update hop` delegation and `checksums.txt` release publication.

## What Changes

### 1. `src/internal/proc` — Add `LookPath` helper (Constitution Principle I)

Constitution Principle I prohibits importing `os/exec` outside `internal/proc`. Add a thin wrapper in `src/internal/proc/proc.go`:

```go
// LookPath searches PATH for an executable named file.
// Returns ErrNotFound when the binary is not on PATH.
func LookPath(file string) (string, error) {
	path, err := exec.LookPath(file)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	return path, nil
}
```

Add unit tests in `src/internal/proc/proc_test.go` covering found binary and missing binary (`errors.Is(err, ErrNotFound)`).

### 2. `src/internal/update` — Flip `hop update` to delegate up to `shll update hop`

Update `src/internal/update/update.go` while keeping all subprocess execution inside `internal/proc` and preserving the existing package-level test-seam pattern:

1. **Install-origin detection:**
   - Add `isShllManaged() bool` backed by a pure testable helper `isShllPath(path, shllHome string) bool`:
     - Inspects both `self, err := os.Executable()` and `real, _ := filepath.EvalSymlinks(self)` (normalized with `filepath.ToSlash`), because `shll/bin/hop` is a symlink into `shll/libexec/hop/<ver>/hop`.
     - Returns `true` if either path contains `"/shll/libexec/"` or `"/shll/bin/"`, OR if `shllHome` (`os.Getenv("SHLL_HOME")`) is non-empty and the path sits under `<cleaned shllHome>/libexec/` or `<cleaned shllHome>/bin/`.
   - Retain `isBrewInstalled() bool` (`filepath.EvalSymlinks(os.Executable())` contains `"/Cellar/"`).
   - Expose swappable package-level test seams:
     - `shllManagedCheck = isShllManaged`
     - `brewInstalledCheck = isBrewInstalled`
     - `shllLookPath = func() (string, error) { return proc.LookPath("shll") }`
     - `shllRunForeground = func(ctx context.Context, dir, name string, args ...string) (int, error) { return proc.RunForeground(ctx, dir, name, args...) }`
     - Keep `brewRun` and `brewRunForeground` seams unchanged for the Homebrew fallback path.

2. **Typed subprocess exit-code error:**
   - Export `ExitError` so `internal/update` stays decoupled from cobra/`main` sentinels while enabling exact exit-code passthrough:
     ```go
     // ExitError indicates a delegated update subprocess ran and exited non-zero.
     type ExitError struct {
     	Code int
     }

     func (e *ExitError) Error() string {
     	return fmt.Sprintf("update subprocess exited with code %d", e.Code)
     }
     ```

3. **Dispatch order in `Run(currentVersion string, skipBrewUpdate bool, out, errOut io.Writer) error`:**
   - Evaluate `shllManaged := shllManagedCheck()` and `brewInstalled := brewInstalledCheck()`.
   - **Case A — Dev build / hand-placed binary (`!shllManaged && !brewInstalled`):**
     - Print manual-update guidance to `out` and return `nil` (exit `0`), invoking neither `shll` nor `brew`:
       ```
       hop <currentVersion> was not installed via shll or Homebrew.
       Update manually, or install via shll (https://shll.ai/install) or Homebrew (brew install sahil87/tap/hop).
       ```
   - **Case B — Managed install (`shllManaged || brewInstalled`) AND `shll` found on `PATH` (`shllPath, err := shllLookPath(); err == nil`):**
     - Applies to **both** `shll`-managed binaries and `/Cellar/` Homebrew binaries (so `shll update hop` migrates legacy Homebrew installs to direct installs).
     - Execute `code, err := shllRunForeground(context.Background(), "", shllPath, "update", "hop")` — streams stdio cleanly, prompt-free, unbounded foreground execution.
     - `skipBrewUpdate` is a silent no-op on this path.
     - If `err != nil`: return `fmt.Errorf("shll update failed: %w", err)`.
     - If `code != 0`: return `&ExitError{Code: code}`.
     - If `code == 0`: return `nil`.
   - **Case C — `shll` NOT on `PATH` AND `brewInstalled` (`/Cellar/`):**
     - Execute the **exact existing Homebrew fallback**:
       - Print `Current version:` / `Checking for updates...`
       - If `!skipBrewUpdate`: `brew update --quiet` via `brewRun` (`proc.RunGraceful`, `brewUpdateTimeout = 10 * time.Minute`)
       - `brew info --json=v2 sahil87/tap/hop` via `brewRun` (`proc.RunGraceful`, `brewInfoTimeout = 30 * time.Second`)
       - Up-to-date short-circuit (`normalizeVersion`)
       - Unbounded foreground `brew upgrade sahil87/tap/hop` via `brewRunForeground` (`context.Background()`)
       - Missing `brew` prints `hop update: brew not found on PATH.` to `errOut` and returns `proc.ErrNotFound`.
   - **Case D — `shll` NOT on `PATH` AND `shllManaged` (`!brewInstalled`):**
     - Write `hop update: shll not found on PATH (required to update a shll-managed install).` to `errOut` and return `proc.ErrNotFound`.

### 3. `src/cmd/hop/update.go` — Cobra wiring, flags, exit-code passthrough, and docs

- Update `Short` to `"self-update the hop binary"`.
- Retain `--skip-brew-update` bool flag verbatim (frozen textual contract in `hop update --help` for older `shll` binaries); update its flag usage text to clarify it is a no-op when delegating to `shll` and skips internal `brew update` on the Homebrew fallback path.
- In `RunE`:
  - If `var exitErr *update.ExitError; errors.As(err, &exitErr)`: return `&errExitCode{code: exitErr.Code}` (empty message — `shll` already wrote its stderr; `translateExit` exits with `shll`'s exact exit code).
  - Keep `if errors.Is(err, proc.ErrNotFound) { return errSilent }` (covers both missing `shll` on a shll-managed install and missing `brew` on Homebrew fallback).
- Update user-facing descriptions referencing `hop update`:
  - `src/cmd/hop/skill.md`: update the `hop update` table row to `Self-update via shll (or Homebrew fallback).`
  - `README.md`: update the upgrade sentence (around line 85) to describe `hop update` delegating to `shll update hop` with Homebrew fallback and dev-build hint.

### 4. `.github/workflows/release.yml` — Generate & upload `checksums.txt`

- At the end of the `Cross-compile` step (which runs with `working-directory: src` and builds into `../dist`), generate `checksums.txt` covering all four platform tarballs using deterministic C-locale ordering per `shll standards update`:
  ```bash
  (cd ../dist && LC_ALL=C sha256sum hop-*.tar.gz > checksums.txt)
  ```
- In the `Create GitHub Release` step (`softprops/action-gh-release`), attach `dist/checksums.txt` alongside `dist/*.tar.gz`:
  ```yaml
  - name: Create GitHub Release
    uses: softprops/action-gh-release@153bb8e04406b158c6c84fc1615b65b24149a1fe # v2
    with:
      tag_name: ${{ steps.version.outputs.tag }}
      files: |
        dist/*.tar.gz
        dist/checksums.txt
      generate_release_notes: true
      previous_tag: ${{ steps.release-base.outputs.base_tag }}
  ```
- Keep the existing `Update Homebrew tap` step unchanged.

### 5. Unit Tests

- `src/internal/proc/proc_test.go`: tests for `proc.LookPath` (found vs `ErrNotFound`).
- `src/internal/update/update_test.go`:
  - `isShllPath` table tests (`/shll/libexec/`, `/shll/bin/`, custom `SHLL_HOME`, `/Cellar/`, dev binary paths).
  - Delegation path: shll-managed + `shll` on PATH → invokes `shll update hop`, returns `nil` on exit 0, returns `*ExitError{Code: N}` on non-zero exit, `--skip-brew-update` is a no-op (still invokes `shll update hop`, never invokes `brew`).
  - Migration path: brew-installed (`/Cellar/`) + `shll` on PATH → delegates to `shll update hop` and does NOT invoke `brew`.
  - Fallback path: brew-installed (`/Cellar/`) + `shll` absent (`proc.ErrNotFound`) → runs Homebrew fallback, honoring `--skip-brew-update` and timeout policy (update existing `TestRunSkipBrewUpdate` and `TestRunBrewTimeoutPolicy` to stub `shllLookPath` → `proc.ErrNotFound` so they stay deterministic on machines where `shll` is installed).
  - Missing `shll` on shll-managed install: prints hint to `errOut`, returns `proc.ErrNotFound`.
  - Dev build (`!shllManaged && !brewInstalled`): prints manual-update hint naming `shll` and `Homebrew`, returns `nil`, invokes neither `shll` nor `brew`.
- `src/cmd/hop/update_test.go`:
  - Update `TestUpdateCobraWiring` to match `"was not installed via shll or Homebrew"`.
  - Keep `TestUpdateHelpAdvertisesSkipBrewUpdate` pinning `--skip-brew-update`.
  - Update `TestUpdateAppearsInHelp` to match `"self-update the hop binary"`.

## Affected Memory

- `cli/subcommands`: (modify) Update `hop update` table row, missing-binary hint table (`shll`), and `## hop update` section for `shll update hop` delegation, `isShllManaged` detection, Homebrew fallback when `shll` is absent, and dev-build degradation.
- `architecture/wrapper-boundaries`: (modify) Document `proc.LookPath` in `internal/proc` and the updated `internal/update` delegation + fallback architecture.
- `build/release-pipeline`: (modify) Document `dist/checksums.txt` generation in `Cross-compile` and attachment in `Create GitHub Release` (removing the "no separate `checksums.txt` is published" note in the runbook).

## Impact

- **Go packages touched:** `src/internal/proc`, `src/internal/update`, `src/cmd/hop`.
- **CI/Release workflow touched:** `.github/workflows/release.yml`.
- **Docs touched:** `src/cmd/hop/skill.md`, `README.md`, and memory files during hydrate.
- **No new Go module dependencies.** No config/schema (`hop.yaml`) changes. No shell-shim changes.

## Open Questions

None — all design decisions are locked by plan `26-12-16-fast-host-link-and-direct-install.md` (Step U6) and `shll standards update`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Flip `hop update` to delegate up to `shll update hop` for shll-managed and Homebrew-installed binaries when `shll` is on PATH, retain `/Cellar/` Homebrew fallback when `shll` is absent, print manual hint on dev builds, keep `--skip-brew-update` as a no-op compatibility flag, and publish `checksums.txt` in `.github/workflows/release.yml` | Explicitly specified in plan `26-12-16-fast-host-link-and-direct-install.md` (Step U6 + Decisions Already Taken) and mandated by `shll standards update` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Route `shll` PATH lookup via a new `proc.LookPath` helper and execution via `proc.RunForeground` inside `internal/proc` | Constitution Principle I forbids importing `os/exec` outside `internal/proc` | S:90 R:95 A:100 D:95 |
| 3 | Certain | Detect shll-managed installs by checking both `os.Executable()` and `filepath.EvalSymlinks` against `/shll/libexec/`, `/shll/bin/`, and (when set) `$SHLL_HOME/libexec/` or `$SHLL_HOME/bin/` | Matches `shll`'s Option 2 layout (`bin/hop` → `../libexec/hop/current/hop` plus `SHLL_HOME` test override) and the plan/standard's `shll/libexec` / `shll/bin` specification | S:80 R:90 A:85 D:85 |
| 4 | Confident | Propagate non-zero exit codes from `shll update hop` via a typed `update.ExitError{Code int}` mapped to `&errExitCode{code: exitErr.Code}` in `cmd/hop/update.go` | Keeps `internal/update` free of cobra/main sentinels while matching `cmd/hop/open.go`'s exact exit-code passthrough without duplicate stderr lines | S:65 R:85 A:80 D:75 |
| 5 | Confident | When a binary is shll-managed (`!brewInstalled`) and `shll` is not on PATH, write an actionable hint to `errOut` and return `proc.ErrNotFound` (mapped to `errSilent`, exit 1) | Mirrors the existing missing-`brew` error path in `internal/update` and fails clearly rather than silently succeeding | S:60 R:85 A:80 D:75 |
| 6 | Confident | Update `hop update`'s `Short` help string to `"self-update the hop binary"` and refresh `skill.md` / `README.md` descriptions while keeping the `Update Homebrew tap` workflow step intact | Accurately reflects both primary `shll` delegation and Homebrew fallback without leaving stale "via Homebrew" wording | S:60 R:95 A:80 D:70 |

6 assumptions (3 certain, 3 confident, 0 tentative, 0 unresolved).
