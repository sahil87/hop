package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/spf13/cobra"
)

const (
	serveProtocolVersion = 1
	serveToolName        = "hop"
	protoReadBufSize     = 64 * 1024
	maxProtoLineBytes    = 16 * 1024 * 1024
	maxCaptureBytes      = 16 * 1024 * 1024
	recursiveServeErrMsg = "serve cannot be invoked recursively"
)

var errProtoLineTooLong = errors.New("request line exceeds 16 MiB limit")

type serveBanner struct {
	Protocol int    `json:"protocol"`
	Tool     string `json:"tool"`
	Version  string `json:"version"`
}

type serveRequest struct {
	ID        uint64   `json:"id"`
	Args      []string `json:"args"`
	Dir       string   `json:"dir,omitempty"`
	Stdin     []byte   `json:"stdin_b64,omitempty"`
	EnvUnset  []string `json:"env_unset,omitempty"`
	TimeoutMS int      `json:"timeout_ms,omitempty"`
}

type serveResponse struct {
	ID       uint64 `json:"id"`
	ExitCode int    `json:"exit_code"`
	Stdout   []byte `json:"stdout_b64,omitempty"`
	Stderr   []byte `json:"stderr_b64,omitempty"`
}

type serveExecFunc func(serveRequest) (resp serveResponse, panicked bool)

// newServeCmd returns the hidden `hop serve` subcommand implementing the frozen
// NDJSON v1 stdio worker protocol for persistent daemon IPC.
func newServeCmd() *cobra.Command {
	var stdio bool
	cmd := &cobra.Command{
		Use:           "serve",
		Short:         "run an NDJSON v1 stdio worker loop (hidden, for daemon IPC)",
		Hidden:        true,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !stdio {
				return &errExitCode{code: 2, msg: "hop serve: --stdio is required"}
			}
			return runServeStdio()
		},
	}
	cmd.Flags().BoolVar(&stdio, "stdio", false, "serve NDJSON v1 requests over stdin/stdout")
	return cmd
}

// runServeStdio isolates the NDJSON protocol streams from os.Stdout and drives
// the sequential request loop until EOF or an unrecovered request panic.
func runServeStdio() error {
	protoIn := os.Stdin
	protoOut := os.Stdout
	origErr := os.Stderr

	// Redirect os.Stdout away from the protocol pipe so stray writes outside a
	// request cannot corrupt NDJSON framing.
	os.Stdout = origErr
	defer func() {
		os.Stdin = protoIn
		os.Stdout = protoOut
		os.Stderr = origErr
	}()

	return serveStdioLoop(protoIn, protoOut, executeServeRequest)
}

// serveStdioLoop emits the protocol v1 startup banner, then reads and serves
// NDJSON requests sequentially until EOF. On a recovered request panic it
// flushes an exit_code=1 response and returns exit code 1 so the caller
// respawns a clean worker process.
func serveStdioLoop(protoIn io.Reader, protoOut io.Writer, execFn serveExecFunc) error {
	writer := bufio.NewWriter(protoOut)
	banner := serveBanner{
		Protocol: serveProtocolVersion,
		Tool:     serveToolName,
		Version:  version,
	}
	if err := writeNDJSON(writer, banner); err != nil {
		return err
	}

	reader := bufio.NewReaderSize(protoIn, protoReadBufSize)
	for {
		line, readErr := readBoundedLine(reader, maxProtoLineBytes)
		eof := errors.Is(readErr, io.EOF)
		if errors.Is(readErr, errProtoLineTooLong) {
			resp := serveResponse{ExitCode: 2, Stderr: []byte(readErr.Error() + "\n")}
			if err := writeNDJSON(writer, resp); err != nil {
				return err
			}
			continue
		}
		if readErr != nil && !eof {
			return readErr
		}

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			if eof {
				return nil
			}
			continue
		}

		panicked, err := handleServeLine(writer, trimmed, execFn)
		if err != nil {
			return err
		}
		if panicked {
			// Error response was already flushed; exit worker with code 1.
			return &errExitCode{code: 1}
		}
		if eof {
			return nil
		}
	}
}

func handleServeLine(writer *bufio.Writer, line []byte, execFn serveExecFunc) (panicked bool, err error) {
	var req serveRequest
	if err := json.Unmarshal(line, &req); err != nil {
		resp := serveResponse{
			ExitCode: 2,
			Stderr:   []byte(fmt.Sprintf("invalid request JSON: %v\n", err)),
		}
		return false, writeNDJSON(writer, resp)
	}
	if len(req.Args) > 0 && req.Args[0] == "serve" {
		resp := serveResponse{
			ID:       req.ID,
			ExitCode: 2,
			Stderr:   []byte(recursiveServeErrMsg + "\n"),
		}
		return false, writeNDJSON(writer, resp)
	}
	resp, panicked := execFn(req)
	resp.ID = req.ID
	if err := writeNDJSON(writer, resp); err != nil {
		return panicked, err
	}
	return panicked, nil
}

func writeNDJSON(w *bufio.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.WriteByte('\n'); err != nil {
		return err
	}
	return w.Flush()
}

// readBoundedLine reads one '\n'-terminated line from r while capping buffered
// bytes at limit. Lines exceeding limit are drained to the next '\n' (or EOF)
// without unbounded allocation and reported via errProtoLineTooLong.
func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > limit {
			if errors.Is(err, bufio.ErrBufferFull) {
				drainToNewline(r)
			}
			return nil, errProtoLineTooLong
		}
		buf = append(buf, chunk...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return buf, err
		}
	}
}

func drainToNewline(r *bufio.Reader) {
	for {
		_, err := r.ReadSlice('\n')
		if !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
	}
}

func executeServeRequest(req serveRequest) (serveResponse, bool) {
	resp := serveResponse{ID: req.ID}

	restoreEnv := applyEnvUnset(req.EnvUnset)
	defer restoreEnv()

	restoreDir, err := applyWorkDir(req.Dir)
	if err != nil {
		resp.ExitCode = 1
		resp.Stderr = []byte(err.Error() + "\n")
		return resp, false
	}
	defer restoreDir()

	capture, err := startStdioCapture(req.Stdin)
	if err != nil {
		resp.ExitCode = 1
		resp.Stderr = []byte(fmt.Sprintf("hop serve: stdio capture: %v\n", err))
		return resp, false
	}

	ctx := context.Background()
	if req.TimeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond)
		defer cancel()
	}

	exitCode, panicked, panicVal := runCapturedCommand(ctx, req.Args, req.Stdin, capture.outW, capture.errW)
	stdout, stderr := capture.finish()

	if panicked {
		stderr = append(stderr, []byte(fmt.Sprintf("panic: %v\n", panicVal))...)
		resp.ExitCode = 1
		resp.Stdout = stdout
		resp.Stderr = stderr
		return resp, true
	}

	resp.ExitCode = exitCode
	resp.Stdout = stdout
	resp.Stderr = stderr
	return resp, false
}

func runCapturedCommand(ctx context.Context, args []string, stdinData []byte, outW, errW *os.File) (exitCode int, panicked bool, panicVal any) {
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			panicVal = r
			exitCode = 1
		}
	}()
	return dispatchServeCommand(ctx, args, stdinData, outW, errW), false, nil
}

func dispatchServeCommand(ctx context.Context, args []string, stdinData []byte, outW, errW *os.File) int {
	// Cobra treats SetArgs(nil) as "read os.Args[1:]"; always pass a non-nil slice.
	if args == nil {
		args = []string{}
	}

	reqRoot := newRootCmd()
	reqRoot.Version = version
	prevRoot := rootForCompletion
	rootForCompletion = reqRoot
	defer func() { rootForCompletion = prevRoot }()

	if rest, ok := extractShimPlan(append([]string{"hop"}, args...)); ok {
		return runShimPlan(outW, errW, rest)
	}

	reqRoot.SetArgs(args)
	reqRoot.SetIn(bytes.NewReader(stdinData))
	reqRoot.SetOut(outW)
	reqRoot.SetErr(errW)
	reqRoot.SetContext(ctx)

	if err := reqRoot.ExecuteContext(ctx); err != nil {
		return translateExit(err)
	}
	return 0
}

type savedEnvVar struct {
	name    string
	val     string
	existed bool
}

func applyEnvUnset(names []string) func() {
	if len(names) == 0 {
		return func() {}
	}
	saved := make([]savedEnvVar, 0, len(names))
	for _, name := range names {
		val, existed := os.LookupEnv(name)
		saved = append(saved, savedEnvVar{name: name, val: val, existed: existed})
		_ = os.Unsetenv(name)
	}
	return func() {
		for i := len(saved) - 1; i >= 0; i-- {
			s := saved[i]
			if s.existed {
				_ = os.Setenv(s.name, s.val)
			} else {
				_ = os.Unsetenv(s.name)
			}
		}
	}
}

func applyWorkDir(dir string) (func(), error) {
	if dir == "" {
		return func() {}, nil
	}
	origDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if err := os.Chdir(dir); err != nil {
		return nil, err
	}
	return func() {
		_ = os.Chdir(origDir)
	}, nil
}

type stdioCapture struct {
	origIn  *os.File
	origOut *os.File
	origErr *os.File
	inR     *os.File
	outW    *os.File
	errW    *os.File
	wg      sync.WaitGroup
	outBuf  []byte
	errBuf  []byte
}

func closeFiles(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

func startStdioCapture(stdinData []byte) (*stdioCapture, error) {
	outR, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		closeFiles(outR, outW)
		return nil, err
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		closeFiles(outR, outW, errR, errW)
		return nil, err
	}

	c := &stdioCapture{
		origIn: os.Stdin, origOut: os.Stdout, origErr: os.Stderr,
		inR: inR, outW: outW, errW: errW,
	}
	os.Stdin, os.Stdout, os.Stderr = inR, outW, errW

	if len(stdinData) == 0 {
		_ = inW.Close()
	} else {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			defer inW.Close()
			_, _ = inW.Write(stdinData)
		}()
	}

	c.wg.Add(2)
	go func() { defer c.wg.Done(); c.outBuf = drainPipeCapped(outR, maxCaptureBytes) }()
	go func() { defer c.wg.Done(); c.errBuf = drainPipeCapped(errR, maxCaptureBytes) }()
	return c, nil
}

func (c *stdioCapture) finish() (stdout, stderr []byte) {
	os.Stdin = c.origIn
	os.Stdout = c.origOut
	os.Stderr = c.origErr

	_ = c.outW.Close()
	_ = c.errW.Close()
	_ = c.inR.Close()

	c.wg.Wait()
	return c.outBuf, c.errBuf
}

// drainPipeCapped reads up to limit bytes from r and discards any excess so the
// writer side can never deadlock on a full OS pipe buffer.
func drainPipeCapped(r *os.File, limit int) []byte {
	defer r.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, io.LimitReader(r, int64(limit)))
	_, _ = io.Copy(io.Discard, r)
	if buf.Len() == 0 {
		return nil
	}
	return buf.Bytes()
}
