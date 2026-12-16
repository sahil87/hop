// Package update implements `hop update` — self-upgrade by delegating up to
// `shll update hop`, with a standalone Homebrew fallback for `/Cellar/`
// installs on hosts without `shll`, and a manual-update hint for dev builds.
//
// All subprocess invocations and PATH lookups route through internal/proc per
// Constitution Principle I (no direct os/exec outside internal/proc). The brew
// formula is referenced by its fully-qualified name (sahil87/tap/hop) to avoid
// a name collision with the Homebrew core `hop` cask.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sahil87/hop/internal/proc"
)

const (
	toolName    = "hop"
	shllBinName = "shll"
	shllHomeEnv = "SHLL_HOME"

	// brewFormula is the fully-qualified tap formula. The fully-qualified form
	// disambiguates against the `hop` cask (an HWP document viewer) that would
	// otherwise shadow it on `brew info hop`.
	brewFormula = "sahil87/tap/hop"
)

// Timeout policy follows the shll update standard's brew-handling clause:
// never SIGKILL a package-manager subprocess mid-transaction, never impose a
// short hard timeout on `brew upgrade`. Hence there is NO upgrade timeout at
// all (the foreground `brew upgrade` runs unbounded — the user watches brew's
// own progress and can Ctrl-C), and the bounded calls below cancel gracefully
// via proc.RunGraceful (SIGTERM + grace, never SIGKILL-first).
const (
	// brewUpdateTimeout bounds the captured `brew update --quiet` refresh. It
	// has no visible progress, so an unbounded hang would look like a frozen
	// `hop update` — but brew update mutates tap git state, so the bound is
	// generous and enforced gracefully, not a short hard kill.
	brewUpdateTimeout = 10 * time.Minute
	// brewInfoTimeout bounds the read-only `brew info --json=v2` query. Not a
	// mutation, so a short bound is fine; it rides the same graceful path for
	// consistency (SIGTERM first costs nothing).
	brewInfoTimeout = 30 * time.Second
)

// ExitError indicates a delegated update subprocess ran and exited non-zero.
// Callers in cmd/hop translate this to an exit-code sentinel so `shll`'s exact
// exit status is preserved without printing a duplicate error line.
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("update subprocess exited with code %d", e.Code)
}

// Test seams. These unexported package-level indirections exist so tests can
// observe which subprocesses are invoked (and force install-origin / PATH
// branches) without refactoring internal/proc. In production they default to
// the real internal/proc calls and install checks, so behavior — including
// Constitution Principle I's explicit-argument-slice convention — is
// identical. Tests swap these out and restore them via t.Cleanup/defer.
var (
	shllManagedCheck   = isShllManaged
	brewInstalledCheck = isBrewInstalled
	shllLookPath       = func() (string, error) {
		return proc.LookPath(shllBinName)
	}
	shllRunForeground = func(ctx context.Context, dir, name string, args ...string) (int, error) {
		return proc.RunForeground(ctx, dir, name, args...)
	}
	// brewRun routes the captured brew calls (`brew update`, `brew info`)
	// through proc.RunGraceful so a context cancellation delivers SIGTERM +
	// grace instead of the exec.CommandContext default SIGKILL — brew must
	// never be hard-killed mid-transaction (shll update standard).
	brewRun = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return proc.RunGraceful(ctx, name, args...)
	}
	brewRunForeground = func(ctx context.Context, dir, name string, args ...string) (int, error) {
		return proc.RunForeground(ctx, dir, name, args...)
	}
)

// Run self-updates the hop binary.
//
// Dispatch order (per shll standards update):
//  1. Neither shll-managed nor Homebrew-installed (dev build): print manual
//     upgrade guidance to out and return nil (exit 0).
//  2. Managed install (shll-managed or /Cellar/ Homebrew) with `shll` on PATH:
//     delegate up to `shll update hop` with inherited stdio, returning its exit
//     code (*ExitError on non-zero). skipBrewUpdate is a silent no-op here.
//  3. Homebrew-installed (/Cellar/) without `shll` on PATH: fall back to the
//     standalone Homebrew upgrade path, honoring skipBrewUpdate.
//  4. shll-managed (not /Cellar/) without `shll` on PATH: print an actionable
//     hint to errOut and return proc.ErrNotFound.
//
// out and errOut receive only the WRAPPER messages this package emits.
// Subprocess stdout/stderr from `shll` and `brew` is intentionally owned by
// internal/proc (inherited stdio for foreground commands; os.Stderr for
// captured brew calls).
func Run(currentVersion string, skipBrewUpdate bool, out, errOut io.Writer) error {
	shllManaged := shllManagedCheck()
	brewInstalled := brewInstalledCheck()

	if !shllManaged && !brewInstalled {
		fmt.Fprintf(out, "hop %s was not installed via shll or Homebrew.\n", currentVersion)
		fmt.Fprintln(out, "Update manually, or install via shll (https://shll.ai/install) or Homebrew (brew install "+brewFormula+").")
		return nil
	}

	shllPath, err := shllLookPath()
	if err == nil {
		return runShllUpdate(shllPath)
	}

	if brewInstalled {
		return runBrewFallback(currentVersion, skipBrewUpdate, out, errOut)
	}

	if errors.Is(err, proc.ErrNotFound) {
		fmt.Fprintln(errOut, "hop update: shll not found on PATH (required to update a shll-managed install).")
		return err
	}
	return fmt.Errorf("could not locate shll: %w", err)
}

// runShllUpdate delegates the upgrade up to `shll update hop` in the foreground
// with inherited stdio so shll's progress and diagnostics stream directly.
func runShllUpdate(shllPath string) error {
	code, err := shllRunForeground(context.Background(), "", shllPath, "update", toolName)
	if err != nil {
		return fmt.Errorf("shll update failed: %w", err)
	}
	if code != 0 {
		return &ExitError{Code: code}
	}
	return nil
}

// runBrewFallback upgrades a standalone /Cellar/ Homebrew install when `shll`
// is absent from PATH.
func runBrewFallback(currentVersion string, skipBrewUpdate bool, out, errOut io.Writer) error {
	fmt.Fprintf(out, "Current version: %s\n", currentVersion)
	fmt.Fprintln(out, "Checking for updates...")

	if !skipBrewUpdate {
		ctx, cancel := context.WithTimeout(context.Background(), brewUpdateTimeout)
		_, err := brewRun(ctx, "brew", "update", "--quiet")
		cancel()
		if err != nil {
			if errors.Is(err, proc.ErrNotFound) {
				fmt.Fprintln(errOut, "hop update: brew not found on PATH.")
				return err
			}
			return fmt.Errorf("brew update failed: %w", err)
		}
	}

	latest, err := brewLatestVersion()
	if err != nil {
		if errors.Is(err, proc.ErrNotFound) {
			fmt.Fprintln(errOut, "hop update: brew not found on PATH.")
			return err
		}
		return fmt.Errorf("could not determine latest version: %w", err)
	}

	if normalizeVersion(latest) == normalizeVersion(currentVersion) {
		fmt.Fprintf(out, "Already up to date (%s).\n", currentVersion)
		return nil
	}

	fmt.Fprintf(out, "Updating %s → v%s...\n", currentVersion, normalizeVersion(latest))

	// No deadline on `brew upgrade` — deliberately. It runs foreground with
	// inherited stdio, so the user watches brew's own progress and can Ctrl-C
	// (user-initiated SIGINT, which brew handles). A wrapper-imposed deadline
	// would SIGKILL brew mid-transaction (the exec.CommandContext default),
	// which can corrupt the keg between `brew unlink` and `brew link` — the
	// exact incident the shll update standard's brew-handling clause bans.
	code, err := brewRunForeground(context.Background(), "", "brew", "upgrade", brewFormula)
	if err != nil {
		if errors.Is(err, proc.ErrNotFound) {
			fmt.Fprintln(errOut, "hop update: brew not found on PATH.")
			return err
		}
		return fmt.Errorf("brew upgrade failed: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("brew upgrade exited with code %d", code)
	}

	fmt.Fprintf(out, "Updated to v%s.\n", normalizeVersion(latest))
	return nil
}

// brewLatestVersion queries Homebrew for the latest stable version of the
// tap formula. Returns the bare version string (e.g. "0.0.3") with no `v`
// prefix — that's how brew reports it in `versions.stable`.
func brewLatestVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), brewInfoTimeout)
	defer cancel()
	out, err := brewRun(ctx, "brew", "info", "--json=v2", brewFormula)
	if err != nil {
		return "", err
	}
	var info struct {
		Formulae []struct {
			Versions struct {
				Stable string `json:"stable"`
			} `json:"versions"`
		} `json:"formulae"`
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return "", err
	}
	if len(info.Formulae) == 0 || info.Formulae[0].Versions.Stable == "" {
		return "", errors.New("no stable version found in brew info output")
	}
	return info.Formulae[0].Versions.Stable, nil
}

// isShllManaged checks whether the running binary is managed by shll (either
// via its raw entrypoint path under shll/bin or its symlink target under
// shll/libexec, including custom SHLL_HOME locations).
func isShllManaged() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	shllHome := os.Getenv(shllHomeEnv)
	if isShllPath(self, shllHome) {
		return true
	}
	real, err := filepath.EvalSymlinks(self)
	if err != nil {
		return false
	}
	return isShllPath(real, shllHome)
}

// isShllPath reports whether path lies inside a shll-managed bin/ or libexec/
// tree (standard .../shll/{bin,libexec}/... or $SHLL_HOME/{bin,libexec}/...).
func isShllPath(path, shllHome string) bool {
	slash := filepath.ToSlash(filepath.Clean(path))
	if strings.Contains(slash, "/shll/libexec/") || strings.Contains(slash, "/shll/bin/") {
		return true
	}
	if shllHome != "" {
		home := filepath.ToSlash(filepath.Clean(shllHome))
		if strings.HasPrefix(slash, home+"/libexec/") || strings.HasPrefix(slash, home+"/bin/") {
			return true
		}
	}
	return false
}

// isBrewInstalled checks whether the running binary lives under a Cellar
// directory, which is the canonical signature of a Homebrew install. The
// symlink at /opt/homebrew/bin/hop (or /usr/local/bin/hop on Intel) resolves
// through to .../Cellar/hop/<version>/bin/hop.
func isBrewInstalled() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(self)
	if err != nil {
		return false
	}
	return strings.Contains(real, "/Cellar/")
}

// normalizeVersion strips a single leading "v" so we can compare the binary's
// `git describe`-derived version (e.g. "v0.0.3") against brew's bare report
// ("0.0.3"). It does NOT do semver parsing — string equality after normalize
// is sufficient because both sides come from the same canonical source (the
// release tag).
func normalizeVersion(v string) string {
	return strings.TrimPrefix(v, "v")
}
