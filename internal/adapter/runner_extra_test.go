package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNew_ExecutableRequired(t *testing.T) {
	_, err := New(Config{
		ExpectedSHA256: strings.Repeat("0", 64),
		Timeout:        time.Second,
	})
	if err == nil || err.Error() != "adapter executable is required" {
		t.Fatalf("expected 'adapter executable is required', got %v", err)
	}
}

func TestNew_ExpectedSHA256WrongLength(t *testing.T) {
	_, err := New(Config{
		Executable:     "some-exe",
		ExpectedSHA256: "short",
		Timeout:        time.Second,
	})
	if err == nil || !strings.Contains(err.Error(), "must contain 64 hexadecimal characters") {
		t.Fatalf("expected length error, got %v", err)
	}
}

func TestNew_ExpectedSHA256InvalidHex(t *testing.T) {
	_, err := New(Config{
		Executable:     "some-exe",
		ExpectedSHA256: strings.Repeat("z", 64),
		Timeout:        time.Second,
	})
	if err == nil || !strings.Contains(err.Error(), "invalid executable SHA-256") {
		t.Fatalf("expected invalid hex error, got %v", err)
	}
}

func TestNew_TimeoutNotPositive(t *testing.T) {
	_, err := New(Config{
		Executable:     "some-exe",
		ExpectedSHA256: strings.Repeat("0", 64),
		Timeout:        0,
	})
	if err == nil || !strings.Contains(err.Error(), "timeout must be positive") {
		t.Fatalf("expected timeout error, got %v", err)
	}
}

func TestNew_NegativeMaxMessageBytes(t *testing.T) {
	_, err := New(Config{
		Executable:      "some-exe",
		ExpectedSHA256:  strings.Repeat("0", 64),
		Timeout:         time.Second,
		MaxMessageBytes: -1,
		MaxStderrBytes:  1,
	})
	if err == nil || !strings.Contains(err.Error(), "limits must be positive") {
		t.Fatalf("expected limits error, got %v", err)
	}
}

func TestNew_NegativeMaxStderrBytes(t *testing.T) {
	_, err := New(Config{
		Executable:      "some-exe",
		ExpectedSHA256:  strings.Repeat("0", 64),
		Timeout:         time.Second,
		MaxMessageBytes: 1,
		MaxStderrBytes:  -1,
	})
	if err == nil || !strings.Contains(err.Error(), "limits must be positive") {
		t.Fatalf("expected limits error, got %v", err)
	}
}

func TestVerifyExecutable_NonExistent(t *testing.T) {
	r := &Runner{config: Config{
		Executable:     filepath.Join(t.TempDir(), "nonexistent"),
		ExpectedSHA256: strings.Repeat("0", 64),
	}}
	err := r.verifyExecutable()
	if err == nil || !strings.Contains(err.Error(), "inspect adapter executable") {
		t.Fatalf("expected stat error, got %v", err)
	}
}

func TestVerifyExecutable_IsDirectory(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{config: Config{
		Executable:     dir,
		ExpectedSHA256: strings.Repeat("0", 64),
	}}
	err := r.verifyExecutable()
	if err == nil || !strings.Contains(err.Error(), "is not a regular file") {
		t.Fatalf("expected 'not a regular file' error, got %v", err)
	}
}

func TestVerifyExecutable_HashMismatch(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "testfile")
	if err := os.WriteFile(tmp, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Runner{config: Config{
		Executable:     tmp,
		ExpectedSHA256: strings.Repeat("0", 64),
	}}
	err := r.verifyExecutable()
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected hash mismatch error, got %v", err)
	}
}

func TestRun_NonExistentExecutable(t *testing.T) {
	r := &Runner{config: Config{
		Executable:      filepath.Join(t.TempDir(), "no-such-exe"),
		ExpectedSHA256:  strings.Repeat("0", 64),
		Timeout:         time.Second,
		MaxMessageBytes: 1024,
		MaxStderrBytes:  1024,
	}}
	_, err := r.Run(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "inspect adapter executable") {
		t.Fatalf("expected stat error from Run, got %v", err)
	}
}
