package adapter

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type failingJSONLWriter struct {
	writeErr     error
	writeByteErr error
}

func (w failingJSONLWriter) Write(p []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return len(p), nil
}
func (w failingJSONLWriter) WriteByte(byte) error { return w.writeByteErr }
func (w failingJSONLWriter) Flush() error         { return nil }

func TestVerifyExecutableIOErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exe")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	reset := func() { adapterStat, adapterOpen, adapterCopy = os.Stat, os.Open, io.Copy }
	t.Cleanup(reset)
	r := &Runner{config: Config{Executable: path, ExpectedSHA256: strings.Repeat("0", 64)}}
	boom := errors.New("boom")
	adapterOpen = func(string) (*os.File, error) { return nil, boom }
	if err := r.verifyExecutable(); err == nil {
		t.Fatal("expected open error")
	}
	reset()
	adapterCopy = func(io.Writer, io.Reader) (int64, error) { return 0, boom }
	if err := r.verifyExecutable(); err == nil {
		t.Fatal("expected copy error")
	}
	reset()
}

func TestRunSubprocessSetupAndWriteErrors(t *testing.T) {
	reset := func() {
		adapterStdinPipe = (*exec.Cmd).StdinPipe
		adapterStdoutPipe = (*exec.Cmd).StdoutPipe
		adapterStart = (*exec.Cmd).Start
		adapterNewJSONLWriter = newJSONLWriter
	}
	t.Cleanup(reset)
	boom := errors.New("boom")
	for _, test := range []struct {
		name string
		hook func()
	}{
		{"stdin", func() { adapterStdinPipe = func(*exec.Cmd) (io.WriteCloser, error) { return nil, boom } }},
		{"stdout", func() { adapterStdoutPipe = func(*exec.Cmd) (io.ReadCloser, error) { return nil, boom } }},
		{"start", func() { adapterStart = func(*exec.Cmd) error { return boom } }},
	} {
		t.Run(test.name, func(t *testing.T) {
			reset()
			test.hook()
			if _, err := testRunner(t, "echo", 64).Run(context.Background(), nil); !errors.Is(err, boom) {
				t.Fatalf("Run error = %v, want boom", err)
			}
		})
	}
	for _, test := range []failingJSONLWriter{{writeErr: boom}, {writeByteErr: boom}} {
		reset()
		adapterNewJSONLWriter = func(io.Writer) jsonlWriter { return test }
		if _, err := testRunner(t, "echo", 64).Run(context.Background(), []any{"request"}); !errors.Is(err, boom) {
			t.Fatalf("Run error = %v, want boom", err)
		}
	}
}

func TestRunnerRejectsBoundaryOversizedResponse(t *testing.T) {
	runner := testRunner(t, "boundary-large", 64)
	runner.config.MaxMessageBytes = 16
	if _, err := runner.Run(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "response exceeds") {
		t.Fatalf("Run error = %v, want response limit error", err)
	}
}
