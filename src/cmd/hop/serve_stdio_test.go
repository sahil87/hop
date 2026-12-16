package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const serveFixtureYAML = `repos:
  default:
    dir: /tmp/hop-serve-test
    urls:
      - git@github.com:sahil87/alpha.git
      - git@github.com:sahil87/beta.git
`

type stdioWorkerClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	stderr *bytes.Buffer
	banner serveBanner
}

func startStdioWorker(tb testing.TB, bin, home string, extraEnv ...string) *stdioWorkerClient {
	tb.Helper()
	cmd := exec.Command(bin, "serve", "--stdio")
	env := append(os.Environ(), "HOME="+home, "DO_NOT_TRACK=1")
	env = append(env, extraEnv...)
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		tb.Fatalf("StdinPipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		tb.Fatalf("StdoutPipe: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		tb.Fatalf("start hop serve --stdio: %v", err)
	}

	reader := bufio.NewReaderSize(stdout, protoReadBufSize)
	line, err := readBoundedLine(reader, maxProtoLineBytes)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		tb.Fatalf("read banner: %v (stderr: %s)", err, stderr.String())
	}

	var banner serveBanner
	if err := json.Unmarshal(bytes.TrimSpace(line), &banner); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		tb.Fatalf("unmarshal banner %q: %v", line, err)
	}

	return &stdioWorkerClient{
		cmd:    cmd,
		stdin:  stdin,
		reader: reader,
		stderr: &stderr,
		banner: banner,
	}
}

func (w *stdioWorkerClient) call(tb testing.TB, req serveRequest) serveResponse {
	tb.Helper()
	raw, err := json.Marshal(req)
	if err != nil {
		tb.Fatalf("marshal request: %v", err)
	}
	raw = append(raw, '\n')
	if _, err := w.stdin.Write(raw); err != nil {
		tb.Fatalf("write request %d: %v", req.ID, err)
	}
	line, err := readBoundedLine(w.reader, maxProtoLineBytes)
	if err != nil {
		tb.Fatalf("read response %d: %v (worker stderr: %s)", req.ID, err, w.stderr.String())
	}
	var resp serveResponse
	if err := json.Unmarshal(bytes.TrimSpace(line), &resp); err != nil {
		tb.Fatalf("unmarshal response %d (%q): %v", req.ID, line, err)
	}
	return resp
}

func (w *stdioWorkerClient) closeAndWait(tb testing.TB) {
	tb.Helper()
	if err := w.stdin.Close(); err != nil {
		tb.Fatalf("close stdin: %v", err)
	}
	if err := w.cmd.Wait(); err != nil {
		tb.Fatalf("worker exit on EOF: %v (stderr: %s)", err, w.stderr.String())
	}
}

func TestServeHiddenFromHelpAndHelpDump(t *testing.T) {
	stdout, _, err := runArgs(t, "--help")
	if err != nil {
		t.Fatalf("hop --help: %v", err)
	}
	if strings.Contains(stdout.String(), "serve") {
		t.Errorf("serve should be hidden from --help; got:\n%s", stdout.String())
	}

	_, doc := runHelpDump(t, "dev")
	if _, ok := findChild(doc.Root, "serve"); ok {
		t.Errorf("serve should be absent from help-dump root.commands")
	}
}

func TestServeRequiresStdioFlag(t *testing.T) {
	bin := buildBinary(t)
	cmd := exec.Command(bin, "serve")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatalf("hop serve without --stdio unexpectedly succeeded (stdout=%q)", stdout.String())
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
		t.Fatalf("hop serve without --stdio: got %v, want exit code 2 (stderr=%q)", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "--stdio") {
		t.Errorf("stderr = %q, want mention of --stdio", stderr.String())
	}
}

func TestServeStdioRoundTripAndIsolation(t *testing.T) {
	bin := buildBinary(t)
	home := writeHopYamlHome(t, serveFixtureYAML)
	wantCfg := filepath.Join(home, ".config", "hop", "hop.yaml")

	w := startStdioWorker(t, bin, home, "HOP_WRAPPER=1")

	// 1. Startup banner
	if w.banner.Protocol != 1 || w.banner.Tool != "hop" || w.banner.Version == "" {
		t.Fatalf("unexpected banner: %+v", w.banner)
	}

	// 2. --version
	resp := w.call(t, serveRequest{ID: 1, Args: []string{"--version"}})
	if resp.ID != 1 || resp.ExitCode != 0 {
		t.Fatalf("--version: resp=%+v stderr=%q", resp, string(resp.Stderr))
	}
	if !strings.HasPrefix(string(resp.Stdout), "hop version ") {
		t.Errorf("--version stdout = %q, want prefix 'hop version '", string(resp.Stdout))
	}

	// 3. config where
	resp = w.call(t, serveRequest{ID: 2, Args: []string{"config", "where"}, TimeoutMS: 5000})
	if resp.ID != 2 || resp.ExitCode != 0 || strings.TrimSpace(string(resp.Stdout)) != wantCfg {
		t.Fatalf("config where: resp=%+v stdout=%q want=%q", resp, string(resp.Stdout), wantCfg)
	}

	// 4. ls --json
	resp = w.call(t, serveRequest{ID: 3, Args: []string{"ls", "--json"}})
	if resp.ID != 3 || resp.ExitCode != 0 {
		t.Fatalf("ls --json: resp=%+v stderr=%q", resp, string(resp.Stderr))
	}
	var reposOut []lsRepoJSON
	if err := json.Unmarshal(resp.Stdout, &reposOut); err != nil {
		t.Fatalf("unmarshal ls --json %q: %v", string(resp.Stdout), err)
	}
	if len(reposOut) != 2 || reposOut[0].Name != "alpha" || reposOut[1].Name != "beta" {
		t.Fatalf("ls --json repos = %+v, want [alpha beta]", reposOut)
	}

	// 5. <repo> where & --shim-plan parity
	resp = w.call(t, serveRequest{ID: 4, Args: []string{"alpha", "where"}})
	if resp.ExitCode != 0 || strings.TrimSpace(string(resp.Stdout)) != "/tmp/hop-serve-test/alpha" {
		t.Fatalf("alpha where: code=%d stdout=%q stderr=%q", resp.ExitCode, string(resp.Stdout), string(resp.Stderr))
	}
	resp = w.call(t, serveRequest{ID: 5, Args: []string{"--shim-plan", "alpha", "git", "status"}})
	if resp.ExitCode != 0 || string(resp.Stdout) != "RUN_IN_PARENT\n/tmp/hop-serve-test/alpha\n" {
		t.Fatalf("--shim-plan: code=%d stdout=%q stderr=%q", resp.ExitCode, string(resp.Stdout), string(resp.Stderr))
	}

	// 6. dir switching & bad dir error without leaking cwd
	subDir := t.TempDir()
	resp = w.call(t, serveRequest{ID: 6, Args: []string{"add", ".", "--print"}, Dir: subDir})
	if resp.ExitCode != 0 {
		t.Fatalf("add . --print in temp dir: code=%d stderr=%q", resp.ExitCode, string(resp.Stderr))
	}
	resp = w.call(t, serveRequest{ID: 7, Args: []string{"config", "where"}, Dir: filepath.Join(subDir, "does-not-exist")})
	if resp.ExitCode != 1 || len(resp.Stderr) == 0 {
		t.Fatalf("bad dir: code=%d stderr=%q, want code 1 with error", resp.ExitCode, string(resp.Stderr))
	}

	// 7. env_unset isolation & restoration (HOP_WRAPPER=1 suppresses bare-name hint)
	resp = w.call(t, serveRequest{ID: 8, Args: []string{"alpha"}})
	if resp.ExitCode != 2 || len(resp.Stderr) != 0 {
		t.Fatalf("with HOP_WRAPPER=1: code=%d stderr=%q, want code 2 empty stderr", resp.ExitCode, string(resp.Stderr))
	}
	resp = w.call(t, serveRequest{ID: 9, Args: []string{"alpha"}, EnvUnset: []string{"HOP_WRAPPER"}})
	if resp.ExitCode != 2 || !strings.Contains(string(resp.Stderr), "bare-name dispatch is shell-only") {
		t.Fatalf("with env_unset HOP_WRAPPER: code=%d stderr=%q", resp.ExitCode, string(resp.Stderr))
	}
	resp = w.call(t, serveRequest{ID: 10, Args: []string{"alpha"}})
	if resp.ExitCode != 2 || len(resp.Stderr) != 0 {
		t.Fatalf("after HOP_WRAPPER restore: code=%d stderr=%q, want code 2 empty stderr", resp.ExitCode, string(resp.Stderr))
	}

	// 8. Exit code parity: 1 (unknown flag), 2 (usage errors), 3 (no-TTY consent refusal)
	resp = w.call(t, serveRequest{ID: 11, Args: []string{"ls", "--bogus-flag"}})
	if resp.ExitCode != 1 || len(resp.Stderr) == 0 {
		t.Fatalf("unknown flag: code=%d stderr=%q, want code 1", resp.ExitCode, string(resp.Stderr))
	}
	for i, args := range [][]string{
		{"shell-init"},
		{"shell-init", "fish"},
		{"--all"},
		{"rm", "--stale", "alpha"},
	} {
		resp = w.call(t, serveRequest{ID: uint64(12 + i), Args: args})
		if resp.ExitCode != 2 || len(resp.Stderr) == 0 {
			t.Fatalf("args %v: code=%d stderr=%q, want code 2", args, resp.ExitCode, string(resp.Stderr))
		}
	}
	resp = w.call(t, serveRequest{ID: 16, Args: []string{"rm", "alpha"}})
	if resp.ExitCode != 3 || !strings.Contains(string(resp.Stderr), "consent required") {
		t.Fatalf("rm alpha no-TTY: code=%d stderr=%q, want code 3 consent required", resp.ExitCode, string(resp.Stderr))
	}

	// 9. Recursive serve rejection keeps worker alive
	for i, args := range [][]string{{"serve", "--stdio"}, {"serve"}} {
		resp = w.call(t, serveRequest{ID: uint64(17 + i), Args: args})
		if resp.ExitCode != 2 || !strings.Contains(string(resp.Stderr), recursiveServeErrMsg) {
			t.Fatalf("recursive %v: code=%d stderr=%q", args, resp.ExitCode, string(resp.Stderr))
		}
	}
	resp = w.call(t, serveRequest{ID: 19, Args: []string{"config", "where"}})
	if resp.ExitCode != 0 || strings.TrimSpace(string(resp.Stdout)) != wantCfg {
		t.Fatalf("post-recursive config where: code=%d stdout=%q", resp.ExitCode, string(resp.Stdout))
	}

	// 10. Clean EOF shutdown exits 0
	w.closeAndWait(t)
}

func TestServeStdioLargePayload(t *testing.T) {
	bin := buildBinary(t)
	var b strings.Builder
	b.WriteString("# large config payload\n")
	padLine := "# " + strings.Repeat("x", 1000) + "\n"
	for i := 0; i < 160; i++ {
		b.WriteString(padLine)
	}
	b.WriteString(serveFixtureYAML)
	want := b.String()
	if len(want) <= 128*1024 {
		t.Fatalf("fixture too small: %d bytes", len(want))
	}

	home := writeHopYamlHome(t, want)
	w := startStdioWorker(t, bin, home)
	resp := w.call(t, serveRequest{ID: 1, Args: []string{"config", "print"}})
	if resp.ExitCode != 0 {
		t.Fatalf("config print large: code=%d stderr=%q", resp.ExitCode, string(resp.Stderr))
	}
	if string(resp.Stdout) != want {
		t.Fatalf("large payload mismatch: got %d bytes, want %d bytes", len(resp.Stdout), len(want))
	}
	w.closeAndWait(t)
}

func TestServeStdioStdinExit130AndNilArgs(t *testing.T) {
	writeReposFixture(t, serveFixtureYAML)

	// 1. stdin_b64 forwarded to `hop rm alpha` consent prompt (isTTY=true in TestMain)
	resp, panicked := executeServeRequest(serveRequest{
		ID:    1,
		Args:  []string{"rm", "alpha"},
		Stdin: []byte("n\n"),
	})
	if panicked || resp.ExitCode != 0 {
		t.Fatalf("rm alpha decline: panicked=%v code=%d stderr=%q", panicked, resp.ExitCode, string(resp.Stderr))
	}
	if !strings.Contains(string(resp.Stderr), "aborted: no changes written") {
		t.Errorf("rm alpha decline stderr = %q, want aborted message", string(resp.Stderr))
	}

	// 2. errFzfCancelled → exit code 130
	prevPick := pickResolve
	pickResolve = func(ctx context.Context, lines []string, query string) (string, error) {
		return "", errFzfCancelled
	}
	t.Cleanup(func() { pickResolve = prevPick })

	resp, panicked = executeServeRequest(serveRequest{ID: 2, Args: []string{"zzz", "where"}})
	if panicked || resp.ExitCode != 130 {
		t.Fatalf("fzf cancel: panicked=%v code=%d stderr=%q, want 130", panicked, resp.ExitCode, string(resp.Stderr))
	}

	// 3. nil Args runs bare picker (exit 130 via seam), NOT os.Args[1:]
	resp, panicked = executeServeRequest(serveRequest{ID: 3, Args: nil})
	if panicked || resp.ExitCode != 130 {
		t.Fatalf("nil args: panicked=%v code=%d stderr=%q, want 130", panicked, resp.ExitCode, string(resp.Stderr))
	}
}

func TestServeStdioPanicContainment(t *testing.T) {
	writeReposFixture(t, serveFixtureYAML)

	prevPick := pickResolve
	pickResolve = func(ctx context.Context, lines []string, query string) (string, error) {
		panic("boom in picker")
	}
	t.Cleanup(func() { pickResolve = prevPick })

	var inBuf bytes.Buffer
	writeReq := func(req serveRequest) {
		raw, _ := json.Marshal(req)
		inBuf.Write(raw)
		inBuf.WriteByte('\n')
	}
	writeReq(serveRequest{ID: 1, Args: []string{"config", "where"}})
	writeReq(serveRequest{ID: 2, Args: []string{"zzz", "where"}})
	writeReq(serveRequest{ID: 3, Args: []string{"config", "where"}})

	var outBuf bytes.Buffer
	err := serveStdioLoop(&inBuf, &outBuf, executeServeRequest)

	var exitErr *errExitCode
	if !errors.As(err, &exitErr) || exitErr.code != 1 {
		t.Fatalf("serveStdioLoop err = %v, want *errExitCode{code: 1}", err)
	}

	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	// Banner + resp 1 + panic resp 2 (resp 3 must NOT be processed).
	if len(lines) != 3 {
		t.Fatalf("expected 3 NDJSON lines (banner + req1 + panic req2), got %d:\n%s", len(lines), outBuf.String())
	}

	var r1, r2 serveResponse
	if err := json.Unmarshal([]byte(lines[1]), &r1); err != nil {
		t.Fatalf("unmarshal r1: %v", err)
	}
	if r1.ID != 1 || r1.ExitCode != 0 {
		t.Fatalf("r1 = %+v, want id=1 exit=0", r1)
	}
	if err := json.Unmarshal([]byte(lines[2]), &r2); err != nil {
		t.Fatalf("unmarshal r2: %v", err)
	}
	if r2.ID != 2 || r2.ExitCode != 1 || !strings.Contains(string(r2.Stderr), "panic: boom in picker") {
		t.Fatalf("r2 = %+v stderr=%q, want id=2 exit=1 panic message", r2, string(r2.Stderr))
	}
}

func TestServeStdioMalformedAndBoundedLines(t *testing.T) {
	// 1. readBoundedLine rejects overlong lines and drains cleanly to the next line.
	input := strings.Repeat("a", 200) + "\nok\n"
	r := bufio.NewReaderSize(strings.NewReader(input), 32)
	if _, err := readBoundedLine(r, 100); !errors.Is(err, errProtoLineTooLong) {
		t.Fatalf("overlong line err = %v, want errProtoLineTooLong", err)
	}
	next, err := readBoundedLine(r, 100)
	if err != nil || string(next) != "ok\n" {
		t.Fatalf("line after overlong: next=%q err=%v, want 'ok\\n'", string(next), err)
	}

	// 2. Malformed JSON line yields exit_code=2 and loop continues for subsequent requests.
	var inBuf bytes.Buffer
	inBuf.WriteString("{not json\n")
	inBuf.WriteString(`{"id":7,"args":["config","where"]}` + "\n")

	var outBuf bytes.Buffer
	err = serveStdioLoop(&inBuf, &outBuf, func(req serveRequest) (serveResponse, bool) {
		return serveResponse{ID: req.ID, ExitCode: 0, Stdout: []byte("ok\n")}, false
	})
	if err != nil {
		t.Fatalf("serveStdioLoop err = %v, want nil", err)
	}
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines (banner + bad + ok), got %d:\n%s", len(lines), outBuf.String())
	}
	var bad, ok serveResponse
	_ = json.Unmarshal([]byte(lines[1]), &bad)
	_ = json.Unmarshal([]byte(lines[2]), &ok)
	if bad.ExitCode != 2 || !strings.Contains(string(bad.Stderr), "invalid request JSON") {
		t.Fatalf("malformed resp = %+v stderr=%q, want exit 2", bad, string(bad.Stderr))
	}
	if ok.ID != 7 || ok.ExitCode != 0 || string(ok.Stdout) != "ok\n" {
		t.Fatalf("subsequent resp = %+v, want id=7 exit=0 stdout='ok\\n'", ok)
	}
}

func BenchmarkServeStdioRoundTrip(b *testing.B) {
	bin := filepath.Join(b.TempDir(), "hop")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	buildCmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/hop")
	buildCmd.Dir = "../.."
	if out, err := buildCmd.CombinedOutput(); err != nil {
		b.Fatalf("go build: %v\n%s", err, out)
	}

	home := b.TempDir()
	cfgPath := filepath.Join(home, ".config", "hop", "hop.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		b.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte(serveFixtureYAML), 0o644); err != nil {
		b.Fatalf("write hop.yaml: %v", err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{name: "config_where", args: []string{"config", "where"}},
		{name: "ls_json", args: []string{"ls", "--json"}},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			w := startStdioWorker(b, bin, home)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				resp := w.call(b, serveRequest{ID: uint64(i + 1), Args: tc.args})
				if resp.ExitCode != 0 {
					b.Fatalf("%s failed: code=%d stderr=%q", tc.name, resp.ExitCode, string(resp.Stderr))
				}
			}
			b.StopTimer()
			w.closeAndWait(b)
		})
	}
}
