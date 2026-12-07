package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sahil87/shll/src/telemetry/telemetrytest"
)

// releaseVersion is the shape scripts/release.sh stamps into main.version (a
// tag, leading v included). Only an x.y.z version makes the sender eligible.
const releaseVersion = "v1.2.3"

// pingDay is a fixed clock for the sender, so "same day" and "next day" do not
// depend on when the suite runs.
var pingDay = time.Date(2026, time.March, 10, 12, 0, 0, 0, time.UTC)

// pingCollector is a local stand-in for the telemetry collector. It answers
// 204 like the real one and remembers only which tool each ping named.
type pingCollector struct {
	mu    sync.Mutex
	tools []string
}

func (c *pingCollector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tool string `json:"tool"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	c.mu.Lock()
	c.tools = append(c.tools, body.Tool)
	c.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (c *pingCollector) count() int {
	return len(c.named())
}

// named returns the tool name each received ping carried, in arrival order.
func (c *pingCollector) named() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.tools...)
}

// isolatePings points the sender at a local collector for the rest of the test
// with the clock at pingDay, and stamps main.version. telemetrytest.Isolate
// gives the sender a temporary HOME and clears CI and DO_NOT_TRACK (CI sets
// CI=true, which would otherwise switch the sender off), so nothing here can
// reach the real collector or the developer's real state.
func isolatePings(t *testing.T, stamped string) *pingCollector {
	t.Helper()
	collector := &pingCollector{}
	server := httptest.NewServer(collector)
	t.Cleanup(server.Close)

	// The clock moves before Isolate: Isolate records the one-time notice as
	// shown relative to the sender's clock.
	setPingClock(t, pingDay)
	telemetrytest.Isolate(t, server.URL)

	previous := version
	version = stamped
	t.Cleanup(func() { version = previous })
	return collector
}

func setPingClock(t *testing.T, now time.Time) {
	t.Helper()
	telemetrytest.SetNow(t, func() time.Time { return now })
}

// invoke drives hop's own wiring function the way main does, with a stand-in
// for the command, and reports whether the command ran.
func invoke(t *testing.T, exitCode int, args ...string) {
	t.Helper()
	ran := 0
	got := runWithPing(append([]string{"hop"}, args...), func() int {
		ran++
		return exitCode
	})
	if ran != 1 {
		t.Fatalf("hop %v: command ran %d times, want exactly once", args, ran)
	}
	if got != exitCode {
		t.Fatalf("hop %v: exit code = %d, want the command's %d", args, got, exitCode)
	}
}

func TestPingReleaseBuildSendsOncePerDay(t *testing.T) {
	collector := isolatePings(t, releaseVersion)

	invoke(t, 0, "ls")
	if got := collector.named(); !reflect.DeepEqual(got, []string{"hop"}) {
		t.Fatalf("first run of the day: pings named %q, want exactly one from %q", got, "hop")
	}

	invoke(t, 0, "ls")
	if got := collector.count(); got != 1 {
		t.Fatalf("second run the same day: %d pings in total, want still 1", got)
	}

	setPingClock(t, pingDay.Add(24*time.Hour))
	invoke(t, 0, "ls")
	if got := collector.count(); got != 2 {
		t.Fatalf("first run of the next day: %d pings in total, want 2", got)
	}
}

func TestPingSendsNothing(t *testing.T) {
	tests := []struct {
		name       string
		version    string
		doNotTrack string
		args       []string
	}{
		{name: "DO_NOT_TRACK=1", version: releaseVersion, doNotTrack: "1", args: []string{"ls"}},
		{name: "unstamped development build", version: "dev", args: []string{"ls"}},
		{name: "git-describe development build", version: "v0.2.7-3-g4c55a96", args: []string{"ls"}},
		{name: "shell-init", version: releaseVersion, args: []string{"shell-init", "zsh"}},
		{name: "tab completion", version: releaseVersion, args: []string{"__complete", "web"}},
		{name: "help flag", version: releaseVersion, args: []string{"ls", "--help"}},
		{name: "version flag", version: releaseVersion, args: []string{"--version"}},
		{name: "version shorthand", version: releaseVersion, args: []string{"-v"}},
		// The root command answers -v with the version wherever it comes.
		{name: "version shorthand after a root flag", version: releaseVersion, args: []string{"--all", "-v"}},
		{name: "version shorthand after a selection's verb", version: releaseVersion, args: []string{"webapp", "where", "-v"}},
		{name: "skill bundle", version: releaseVersion, args: []string{"skill"}},
		{name: "help for a verb after a selection", version: releaseVersion, args: []string{"webapp", "where", "--help"}},
		// The shim asks for a plan before every command, housekeeping included.
		{name: "shell-init through the shim", version: releaseVersion, args: []string{"--shim-plan", "shell-init", "zsh"}},
		{name: "help through the shim", version: releaseVersion, args: []string{"--shim-plan", "--help"}},
		{name: "subcommand help through the shim", version: releaseVersion, args: []string{"--shim-plan", "ls", "-h"}},
		{name: "update through the shim", version: releaseVersion, args: []string{"--shim-plan", "update"}},
		{name: "version shorthand through the shim", version: releaseVersion, args: []string{"--shim-plan", "-v"}},
		{name: "version shorthand after a selection's verb, through the shim", version: releaseVersion, args: []string{"--shim-plan", "webapp", "where", "-v"}},
		{name: "skill bundle through the shim", version: releaseVersion, args: []string{"--shim-plan", "skill"}},
		// `where` after a selection is passed through to the binary, which
		// answers --help with hop's own help.
		{name: "help for a verb after a selection, through the shim", version: releaseVersion, args: []string{"--shim-plan", "webapp", "where", "--help"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			collector := isolatePings(t, tt.version)
			if tt.doNotTrack != "" {
				t.Setenv("DO_NOT_TRACK", tt.doNotTrack)
			}
			invoke(t, 0, tt.args...)
			if got := collector.count(); got != 0 {
				t.Fatalf("hop %v: %d pings, want none", tt.args, got)
			}
		})
	}
}

// TestPingCountsUse pins the invocations that ARE use of hop, above all the
// ones the shell shim makes on a person's behalf. For a jump or a tool-form run
// the --shim-plan call is the only time the binary runs.
func TestPingCountsUse(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "direct: path of a selection", args: []string{"webapp", "where"}},
		// A selection is a repo name, whatever it spells: "version" comes first
		// here, where the library would read it as its housekeeping verb.
		{name: "direct: a selection spelled like a housekeeping verb", args: []string{"version", "where"}},
		{name: "jump to a selection spelled like a housekeeping verb", args: []string{"--shim-plan", "version"}},
		{name: "tool-form in a selection spelled like a housekeeping verb", args: []string{"--shim-plan", "version", "git", "status"}},
		{name: "path of a selection, through the shim", args: []string{"--shim-plan", "webapp", "where"}},
		{name: "tool-form whose command takes -v", args: []string{"--shim-plan", "webapp", "grep", "-v", "TODO"}},
		{name: "bare picker", args: []string{"--shim-plan"}},
		{name: "jump to a repo", args: []string{"--shim-plan", "webapp"}},
		{name: "tool-form", args: []string{"--shim-plan", "webapp", "git", "status"}},
		{name: "tool-form whose command takes -h", args: []string{"--shim-plan", "webapp", "ls", "-h"}},
		{name: "batch verb over every repo", args: []string{"--shim-plan", "--all", "pull"}},
		{name: "management subcommand", args: []string{"--shim-plan", "ls"}},
		// No subcommand has a -v flag, so this is a usage error and not a
		// version probe. It counts like any other mistyped command.
		{name: "direct: -v after a subcommand", args: []string{"ls", "-v"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			collector := isolatePings(t, releaseVersion)
			invoke(t, 0, tt.args...)
			if got := collector.count(); got != 1 {
				t.Fatalf("hop %v: %d pings, want 1", tt.args, got)
			}
		})
	}
}

// TestPingLeavesTheExitCodeAlone covers the paths that end the process with a
// non-zero code: the wrapper hands back whatever the command returned.
func TestPingLeavesTheExitCodeAlone(t *testing.T) {
	for _, code := range []int{0, 1, 2, 3, 130} {
		isolatePings(t, releaseVersion)
		invoke(t, code, "webapp", "where")
	}
}

func TestPingArgs(t *testing.T) {
	tests := []struct {
		name   string
		osArgs []string
		want   []string
	}{
		{name: "no argv at all", osArgs: nil, want: nil},
		{name: "bare hop", osArgs: []string{"hop"}, want: []string{}},
		{name: "a subcommand keeps its words", osArgs: []string{"hop", "ls", "--json"}, want: []string{"ls", "--json"}},
		{name: "a completion entrypoint keeps its words", osArgs: []string{"hop", "__complete", "web"}, want: []string{"__complete", "web"}},
		{name: "a leading -v is left to the library", osArgs: []string{"hop", "-v"}, want: []string{"-v"}},
		{name: "-v after a root flag is spelled out", osArgs: []string{"hop", "--all", "-v"}, want: []string{"--all", "--version"}},
		{name: "-v after -- is left alone", osArgs: []string{"hop", "--all", "--", "-v"}, want: []string{"--all", "--", "-v"}},
		{name: "-v after a subcommand is left alone", osArgs: []string{"hop", "ls", "-v"}, want: []string{"ls", "-v"}},
		{name: "skill keeps its words", osArgs: []string{"hop", "skill"}, want: []string{"skill"}},
		{name: "direct: -v after a selection's verb is spelled out", osArgs: []string{"hop", "webapp", "where", "-v"}, want: []string{selectionWord, "where", "--version"}},
		{name: "direct: -v right after a selection is spelled out", osArgs: []string{"hop", "webapp", "-v"}, want: []string{selectionWord, "--version"}},
		{name: "direct: the selection is replaced, its action kept", osArgs: []string{"hop", "webapp", "ls", "-h"}, want: []string{selectionWord, "ls", "-h"}},
		{name: "direct: a selection alone", osArgs: []string{"hop", "version"}, want: []string{selectionWord}},
		{name: "shim: the words the user typed", osArgs: []string{"hop", "--shim-plan", "shell-init", "zsh"}, want: []string{"shell-init", "zsh"}},
		{name: "shim: bare hop", osArgs: []string{"hop", "--shim-plan"}, want: []string{}},
		{name: "shim: a leading -v is left to the library", osArgs: []string{"hop", "--shim-plan", "-v"}, want: []string{"-v"}},
		{name: "shim: skill keeps its words", osArgs: []string{"hop", "--shim-plan", "skill"}, want: []string{"skill"}},
		{name: "shim: -v after a verb the binary runs is spelled out", osArgs: []string{"hop", "--shim-plan", "webapp", "where", "-v"}, want: []string{selectionWord, "where", "--version"}},
		{name: "shim: a jump is use", osArgs: []string{"hop", "--shim-plan", "webapp"}, want: nil},
		{name: "shim: cd is use", osArgs: []string{"hop", "--shim-plan", "webapp", "cd"}, want: nil},
		{name: "shim: tool-form is use", osArgs: []string{"hop", "--shim-plan", "webapp", "ls", "-h"}, want: nil},
		{name: "shim: a verb the binary runs keeps its words", osArgs: []string{"hop", "--shim-plan", "webapp", "where", "--help"}, want: []string{selectionWord, "where", "--help"}},
		{name: "shim: a batch verb keeps its words", osArgs: []string{"hop", "--shim-plan", "work", "sync"}, want: []string{selectionWord, "sync"}},
		{name: "shim: a subcommand keeps its flags", osArgs: []string{"hop", "--shim-plan", "ls", "--help"}, want: []string{"ls", "--help"}},
		{name: "shim: a leading flag keeps the rest", osArgs: []string{"hop", "--shim-plan", "--all", "pull"}, want: []string{"--all", "pull"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pingArgs(tt.osArgs); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("pingArgs(%q) = %q, want %q", tt.osArgs, got, tt.want)
			}
		})
	}
}

// TestHopBinaryLinksNoNetworkCode fails if the hop binary links an HTTP client
// or TLS again. hop makes no network request of its own, and since v0.2.0 the
// telemetry package it imports does not either: `shll telemetry flush` sends
// the ping from another process. The list is the binary's own dependencies,
// without the ones only tests pull in (this file imports net/http).
func TestHopBinaryLinksNoNetworkCode(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "./cmd/hop")
	cmd.Dir = "../.." // the test runs in src/cmd/hop; the module root is src/
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/hop: %v", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list -deps ./cmd/hop printed no packages")
	}
	for _, dep := range deps {
		if dep == "net/http" || dep == "crypto/tls" {
			t.Errorf("the hop binary links %s; it must link no network code", dep)
		}
	}
}
