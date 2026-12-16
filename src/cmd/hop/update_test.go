package main

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/sahil87/hop/internal/proc"
	"github.com/sahil87/hop/internal/update"
)

// TestUpdateCobraWiring asserts that `hop update` is registered, accepts no
// args, and reaches the internal/update.Run code path. We exploit the fact
// that `go test` binaries do not live under shll/ or /Cellar/, so the function
// short-circuits to the dev-build hint branch — exercising the cobra plumbing
// without hitting shll or brew.
//
// runArgs captures cmd.OutOrStdout() via SetOut, and update.Run writes its
// wrapper messages to the writer the cobra wrapper passes in (cmd.OutOrStdout()),
// so the captured buffer reflects the user-visible output.
func TestUpdateCobraWiring(t *testing.T) {
	stdout, _, err := runArgs(t, "update")
	if err != nil {
		t.Fatalf("hop update: %v", err)
	}
	if got := stdout.String(); !strings.Contains(got, "was not installed via shll or Homebrew") {
		t.Fatalf("expected non-managed hint in stdout, got:\n%s", got)
	}
}

// TestUpdatePropagatesSubprocessExitCode verifies that a non-zero *update.ExitError
// from `shll update hop` translates to &errExitCode{code: N} with an empty msg so
// translateExit returns shll's exact exit code without printing a duplicate error.
func TestUpdatePropagatesSubprocessExitCode(t *testing.T) {
	orig := updateRun
	t.Cleanup(func() { updateRun = orig })
	updateRun = func(string, bool, io.Writer, io.Writer) error {
		return &update.ExitError{Code: 42}
	}

	_, _, err := runArgs(t, "update")
	var withCode *errExitCode
	if !errors.As(err, &withCode) {
		t.Fatalf("expected *errExitCode, got %T (%v)", err, err)
	}
	if withCode.code != 42 || withCode.msg != "" {
		t.Fatalf("got errExitCode{code:%d, msg:%q}, want {42, \"\"}", withCode.code, withCode.msg)
	}
	if got := translateExit(err); got != 42 {
		t.Fatalf("translateExit = %d, want 42", got)
	}
}

// TestUpdateMapsErrNotFoundToSilent confirms proc.ErrNotFound becomes errSilent
// so translateExit exits 1 without printing a second message after internal/update's hint.
func TestUpdateMapsErrNotFoundToSilent(t *testing.T) {
	orig := updateRun
	t.Cleanup(func() { updateRun = orig })
	updateRun = func(string, bool, io.Writer, io.Writer) error {
		return proc.ErrNotFound
	}

	_, _, err := runArgs(t, "update")
	if !errors.Is(err, errSilent) {
		t.Fatalf("expected errSilent, got %v", err)
	}
}

// TestUpdateHelpAdvertisesSkipBrewUpdate pins the exact literal
// `--skip-brew-update` in `hop update --help` output — a frozen textual
// contract: shll discovers the flag via strings.Contains on the help text
// (shll update standard), so the substring must never drift.
func TestUpdateHelpAdvertisesSkipBrewUpdate(t *testing.T) {
	stdout, _, err := runArgs(t, "update", "--help")
	if err != nil {
		t.Fatalf("hop update --help: %v", err)
	}
	if !strings.Contains(stdout.String(), "--skip-brew-update") {
		t.Fatalf("expected literal `--skip-brew-update` in update --help, got:\n%s", stdout.String())
	}
}

func TestUpdateRejectsArgs(t *testing.T) {
	_, _, err := runArgs(t, "update", "extra")
	if err == nil {
		t.Fatalf("expected error from `update extra` (cobra.NoArgs)")
	}
}

func TestUpdateAppearsInHelp(t *testing.T) {
	stdout, _, err := runArgs(t, "--help")
	if err != nil {
		t.Fatalf("hop --help: %v", err)
	}
	// rootLong no longer carries per-subcommand cheat-sheet rows — `update`
	// is advertised by cobra's Available Commands section via its Short.
	if !strings.Contains(stdout.String(), "self-update the hop binary") {
		t.Fatalf("expected `update` Short in --help Available Commands, got:\n%s", stdout.String())
	}
}
