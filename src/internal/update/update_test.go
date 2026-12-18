package update

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sahil87/hop/internal/proc"
)

func saveUpdateSeams(t *testing.T) {
	t.Helper()
	origShllManaged := shllManagedCheck
	origBrewInstalled := brewInstalledCheck
	origShllLookPath := shllLookPath
	origShllForeground := shllRunForeground
	origBrewRun := brewRun
	origBrewForeground := brewRunForeground
	t.Cleanup(func() {
		shllManagedCheck = origShllManaged
		brewInstalledCheck = origBrewInstalled
		shllLookPath = origShllLookPath
		shllRunForeground = origShllForeground
		brewRun = origBrewRun
		brewRunForeground = origBrewForeground
	})
}

func TestNormalizeVersion(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"v0.0.3", "0.0.3"},
		{"0.0.3", "0.0.3"},
		{"", ""},
		{"v", ""},
		{"vvv1.0.0", "vv1.0.0"}, // only one leading "v" is stripped
	}
	for _, c := range cases {
		if got := normalizeVersion(c.in); got != c.want {
			t.Errorf("normalizeVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestIsShllPath(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		shllHome string
		want     bool
	}{
		{
			name: "standard libexec target",
			path: "/home/u/.local/share/shll/libexec/hop/0.1.0/hop",
			want: true,
		},
		{
			name: "standard bin symlink",
			path: "/home/u/.local/share/shll/bin/hop",
			want: true,
		},
		{
			name:     "custom SHLL_HOME libexec",
			path:     "/tmp/custom-home/libexec/hop/0.1.0/hop",
			shllHome: "/tmp/custom-home",
			want:     true,
		},
		{
			name:     "custom SHLL_HOME bin with trailing slash",
			path:     "/tmp/custom-home/bin/hop",
			shllHome: "/tmp/custom-home/",
			want:     true,
		},
		{
			name:     "custom SHLL_HOME does not match sibling prefix",
			path:     "/tmp/custom-home-other/bin/hop",
			shllHome: "/tmp/custom-home",
			want:     false,
		},
		{
			name: "homebrew cellar",
			path: "/opt/homebrew/Cellar/hop/0.1.0/bin/hop",
			want: false,
		},
		{
			name: "dev build",
			path: "/home/u/code/hop/bin/hop",
			want: false,
		},
		{
			name: "unrelated directory mentioning shll in filename",
			path: "/tmp/not-shll-bin/hop",
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isShllPath(tc.path, tc.shllHome); got != tc.want {
				t.Errorf("isShllPath(%q, %q) = %v, want %v", tc.path, tc.shllHome, got, tc.want)
			}
		})
	}
}

// TestRunDevBuildDegradesCleanly confirms that when the running binary is
// neither shll-managed nor Homebrew-installed, Run prints manual-update
// guidance to out and returns nil without invoking shll or brew.
func TestRunDevBuildDegradesCleanly(t *testing.T) {
	if isShllManaged() || isBrewInstalled() {
		t.Skip("test binary appears managed; dev-build code path not exercised")
	}
	saveUpdateSeams(t)
	shllLookPath = func() (string, error) {
		t.Fatal("shllLookPath must not be called for a dev build")
		return "", nil
	}
	shllRunForeground = func(context.Context, string, string, ...string) (int, error) {
		t.Fatal("shllRunForeground must not be called for a dev build")
		return 0, nil
	}
	brewRun = func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("brewRun must not be called for a dev build")
		return nil, nil
	}

	var stdout, stderr bytes.Buffer
	if err := Run("v0.0.3", false, &stdout, &stderr); err != nil {
		t.Fatalf("Run on dev build returned err: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"v0.0.3 was not installed via shll or Homebrew",
		"https://shll.ai/install",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected stdout to contain %q, got:\n%s", want, out)
		}
	}
	for _, forbidden := range []string{"brew install", "sahil87/tap"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("expected stdout not to contain %q, got:\n%s", forbidden, out)
		}
	}
	if got := stderr.String(); got != "" {
		t.Errorf("expected empty stderr, got: %q", got)
	}
}

func TestRunDelegatesToShll(t *testing.T) {
	t.Run("shll-managed exit 0", func(t *testing.T) {
		saveUpdateSeams(t)
		shllManagedCheck = func() bool { return true }
		brewInstalledCheck = func() bool { return false }
		shllLookPath = func() (string, error) { return "/usr/local/bin/shll", nil }

		var gotName string
		var gotArgs []string
		shllRunForeground = func(ctx context.Context, dir, name string, args ...string) (int, error) {
			if _, hasDeadline := ctx.Deadline(); hasDeadline {
				t.Errorf("expected no deadline on foreground shll update")
			}
			if dir != "" {
				t.Errorf("expected empty dir, got %q", dir)
			}
			gotName = name
			gotArgs = args
			return 0, nil
		}
		brewRun = func(context.Context, string, ...string) ([]byte, error) {
			t.Fatal("brewRun must not be called when delegating to shll")
			return nil, nil
		}

		var stdout, stderr bytes.Buffer
		if err := Run("v0.1.0", false, &stdout, &stderr); err != nil {
			t.Fatalf("Run returned err: %v", err)
		}
		if gotName != "/usr/local/bin/shll" || strings.Join(gotArgs, " ") != "update hop" {
			t.Fatalf("expected '/usr/local/bin/shll update hop', got %q %v", gotName, gotArgs)
		}
	})

	t.Run("shll-managed skipBrewUpdate is no-op and non-zero exit propagates", func(t *testing.T) {
		saveUpdateSeams(t)
		shllManagedCheck = func() bool { return true }
		brewInstalledCheck = func() bool { return false }
		shllLookPath = func() (string, error) { return "/opt/shll/bin/shll", nil }

		var gotArgs []string
		shllRunForeground = func(_ context.Context, _, _ string, args ...string) (int, error) {
			gotArgs = args
			return 2, nil
		}
		brewRun = func(context.Context, string, ...string) ([]byte, error) {
			t.Fatal("brewRun must not be called when delegating to shll")
			return nil, nil
		}

		var stdout, stderr bytes.Buffer
		err := Run("v0.1.0", true, &stdout, &stderr)
		var exitErr *ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("expected *ExitError, got %T (%v)", err, err)
		}
		if exitErr.Code != 2 {
			t.Fatalf("expected exit code 2, got %d", exitErr.Code)
		}
		if strings.Join(gotArgs, " ") != "update hop" {
			t.Fatalf("expected args [update hop], got %v", gotArgs)
		}
	})

	t.Run("brew-installed migrates via shll when shll is on PATH", func(t *testing.T) {
		saveUpdateSeams(t)
		shllManagedCheck = func() bool { return false }
		brewInstalledCheck = func() bool { return true }
		shllLookPath = func() (string, error) { return "/home/u/.local/share/shll/bin/shll", nil }

		var invoked string
		shllRunForeground = func(_ context.Context, _, name string, args ...string) (int, error) {
			invoked = name + " " + strings.Join(args, " ")
			return 0, nil
		}
		brewRun = func(context.Context, string, ...string) ([]byte, error) {
			t.Fatal("brewRun must not be called when shll is available to migrate")
			return nil, nil
		}
		brewRunForeground = func(context.Context, string, string, ...string) (int, error) {
			t.Fatal("brewRunForeground must not be called when shll is available to migrate")
			return 0, nil
		}

		var stdout, stderr bytes.Buffer
		if err := Run("v0.1.0", false, &stdout, &stderr); err != nil {
			t.Fatalf("Run returned err: %v", err)
		}
		if invoked != "/home/u/.local/share/shll/bin/shll update hop" {
			t.Fatalf("expected shll delegation, got %q", invoked)
		}
	})

	t.Run("shll-managed with shll missing prints hint and returns ErrNotFound", func(t *testing.T) {
		saveUpdateSeams(t)
		shllManagedCheck = func() bool { return true }
		brewInstalledCheck = func() bool { return false }
		shllLookPath = func() (string, error) { return "", proc.ErrNotFound }
		brewRun = func(context.Context, string, ...string) ([]byte, error) {
			t.Fatal("brewRun must not be called for a shll-managed install")
			return nil, nil
		}

		var stdout, stderr bytes.Buffer
		err := Run("v0.1.0", false, &stdout, &stderr)
		if !errors.Is(err, proc.ErrNotFound) {
			t.Fatalf("expected proc.ErrNotFound, got %v", err)
		}
		if !strings.Contains(stderr.String(), "shll not found on PATH") {
			t.Fatalf("expected missing-shll hint on stderr, got: %q", stderr.String())
		}
	})
}

// TestRunSkipBrewUpdate verifies the --skip-brew-update semantics on the
// standalone Homebrew fallback path (brew-installed, shll NOT on PATH).
func TestRunSkipBrewUpdate(t *testing.T) {
	var recorded []string
	const brewInfoJSON = `{"formulae":[{"versions":{"stable":"0.0.2"}}]}`

	setup := func(t *testing.T) {
		t.Helper()
		recorded = nil
		saveUpdateSeams(t)

		shllManagedCheck = func() bool { return false }
		brewInstalledCheck = func() bool { return true }
		shllLookPath = func() (string, error) { return "", proc.ErrNotFound }
		brewRun = func(_ context.Context, name string, args ...string) ([]byte, error) {
			recorded = append(recorded, strings.TrimSpace(name+" "+strings.Join(args, " ")))
			return []byte(brewInfoJSON), nil
		}
		brewRunForeground = func(_ context.Context, _, name string, args ...string) (int, error) {
			recorded = append(recorded, strings.TrimSpace(name+" "+strings.Join(args, " ")))
			return 0, nil
		}
	}

	hasPrefix := func(invocations []string, prefix string) bool {
		for _, inv := range invocations {
			if strings.HasPrefix(inv, prefix) {
				return true
			}
		}
		return false
	}

	// Skip path: brew update omitted, brew upgrade still runs.
	t.Run("skip", func(t *testing.T) {
		setup(t)
		var stdout, stderr bytes.Buffer
		if err := Run("v0.0.1", true, &stdout, &stderr); err != nil {
			t.Fatalf("Run(skip) returned err: %v", err)
		}
		if hasPrefix(recorded, "brew update") {
			t.Errorf("with skipBrewUpdate=true, expected NO 'brew update' invocation, got: %v", recorded)
		}
		if !hasPrefix(recorded, "brew upgrade") {
			t.Errorf("with skipBrewUpdate=true, expected a 'brew upgrade' invocation, got: %v", recorded)
		}
	})

	// Default path (regression guard): both brew update and brew upgrade run.
	t.Run("default", func(t *testing.T) {
		setup(t)
		var stdout, stderr bytes.Buffer
		if err := Run("v0.0.1", false, &stdout, &stderr); err != nil {
			t.Fatalf("Run(default) returned err: %v", err)
		}
		if !hasPrefix(recorded, "brew update") {
			t.Errorf("with skipBrewUpdate=false, expected a 'brew update' invocation, got: %v", recorded)
		}
		if !hasPrefix(recorded, "brew upgrade") {
			t.Errorf("with skipBrewUpdate=false, expected a 'brew upgrade' invocation, got: %v", recorded)
		}
	})
}

// TestRunBrewTimeoutPolicy pins the shll update standard's brew-handling
// clause on the Homebrew fallback path: no deadline on foreground `brew upgrade`,
// generous graceful bound on `brew update`, and short bound on `brew info`.
func TestRunBrewTimeoutPolicy(t *testing.T) {
	const brewInfoJSON = `{"formulae":[{"versions":{"stable":"0.0.2"}}]}`

	ctxByInvocation := map[string]context.Context{}

	saveUpdateSeams(t)
	shllManagedCheck = func() bool { return false }
	brewInstalledCheck = func() bool { return true }
	shllLookPath = func() (string, error) { return "", proc.ErrNotFound }
	brewRun = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		ctxByInvocation[strings.TrimSpace(name+" "+strings.Join(args, " "))] = ctx
		return []byte(brewInfoJSON), nil
	}
	brewRunForeground = func(ctx context.Context, _, name string, args ...string) (int, error) {
		ctxByInvocation[strings.TrimSpace(name+" "+strings.Join(args, " "))] = ctx
		return 0, nil
	}

	var stdout, stderr bytes.Buffer
	if err := Run("v0.0.1", false, &stdout, &stderr); err != nil {
		t.Fatalf("Run returned err: %v", err)
	}

	// MUST: no deadline on the foreground `brew upgrade`.
	upgradeCtx, ok := ctxByInvocation["brew upgrade sahil87/tap/hop"]
	if !ok {
		t.Fatalf("no `brew upgrade` invocation recorded; got: %v", keysOf(ctxByInvocation))
	}
	if d, has := upgradeCtx.Deadline(); has {
		t.Errorf("expected NO deadline on the `brew upgrade` context, got deadline %v", d)
	}

	// Generous graceful bound on the captured `brew update`.
	updateCtx, ok := ctxByInvocation["brew update --quiet"]
	if !ok {
		t.Fatalf("no `brew update` invocation recorded; got: %v", keysOf(ctxByInvocation))
	}
	deadline, has := updateCtx.Deadline()
	if !has {
		t.Fatalf("expected a deadline on the `brew update` context (bounded, graceful)")
	}
	if remaining := time.Until(deadline); remaining < 5*time.Minute {
		t.Errorf("expected a GENEROUS `brew update` bound (>=~10m), got ~%v remaining", remaining)
	}

	// Read-only `brew info` stays bounded.
	infoCtx, ok := ctxByInvocation["brew info --json=v2 sahil87/tap/hop"]
	if !ok {
		t.Fatalf("no `brew info` invocation recorded; got: %v", keysOf(ctxByInvocation))
	}
	if _, has := infoCtx.Deadline(); !has {
		t.Errorf("expected a deadline on the read-only `brew info` context")
	}
}

func keysOf(m map[string]context.Context) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestInstallChecksReturnBool(t *testing.T) {
	_ = isShllManaged()
	_ = isBrewInstalled()
}
