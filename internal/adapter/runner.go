// Package adapter implements a small, shared subprocess boundary.
//
// Runner does not invoke a shell, verifies the executable immediately before
// starting it, limits JSONL messages and stderr, and kills the direct child on
// cancellation. The standard library cannot portably kill an entire process
// tree, sandbox the child, or eliminate the verify/exec TOCTOU window. Callers
// should therefore use a dedicated, non-writable executable and must not treat
// Runner as an operating-system sandbox.
package adapter

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	adapterStat           = os.Stat
	adapterOpen           = os.Open
	adapterCopy           = io.Copy
	adapterStdinPipe      = (*exec.Cmd).StdinPipe
	adapterStdoutPipe     = (*exec.Cmd).StdoutPipe
	adapterStart          = (*exec.Cmd).Start
	adapterNewJSONLWriter = newJSONLWriter
)

type jsonlWriter interface {
	Write([]byte) (int, error)
	WriteByte(byte) error
	Flush() error
}

func newJSONLWriter(writer io.Writer) jsonlWriter { return bufio.NewWriter(writer) }

const (
	defaultMaxMessage = 1 << 20
	defaultMaxStderr  = 64 << 10
)

type Config struct {
	Executable      string
	ExpectedSHA256  string
	Args            []string
	Timeout         time.Duration
	MaxMessageBytes int
	MaxStderrBytes  int
}

type Runner struct{ config Config }

type Result struct {
	Messages        []json.RawMessage
	Stderr          []byte
	StderrTruncated bool
}

func New(config Config) (*Runner, error) {
	if config.Executable == "" {
		return nil, errors.New("adapter executable is required")
	}
	config.ExpectedSHA256 = strings.ToLower(strings.TrimSpace(config.ExpectedSHA256))
	if len(config.ExpectedSHA256) != sha256.Size*2 {
		return nil, errors.New("expected executable SHA-256 must contain 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(config.ExpectedSHA256); err != nil {
		return nil, fmt.Errorf("invalid executable SHA-256: %w", err)
	}
	if config.Timeout <= 0 {
		return nil, errors.New("adapter timeout must be positive")
	}
	if config.MaxMessageBytes == 0 {
		config.MaxMessageBytes = defaultMaxMessage
	}
	if config.MaxStderrBytes == 0 {
		config.MaxStderrBytes = defaultMaxStderr
	}
	if config.MaxMessageBytes < 1 || config.MaxStderrBytes < 1 {
		return nil, errors.New("adapter limits must be positive")
	}
	config.Args = append([]string(nil), config.Args...)
	return &Runner{config: config}, nil
}

// Run sends one JSON value per line and accepts only JSON values on stdout.
// stderr is always drained separately and is returned only for diagnostics.
func (r *Runner) Run(ctx context.Context, requests []any) (Result, error) {
	if err := r.verifyExecutable(); err != nil {
		return Result{}, err
	}
	lines := make([][]byte, len(requests))
	for i, request := range requests {
		line, err := json.Marshal(request)
		if err != nil {
			return Result{}, fmt.Errorf("encode request %d: %w", i, err)
		}
		if len(line) > r.config.MaxMessageBytes {
			return Result{}, fmt.Errorf("request %d exceeds %d-byte message limit", i, r.config.MaxMessageBytes)
		}
		lines[i] = line
	}

	runCtx, cancel := context.WithTimeout(ctx, r.config.Timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, r.config.Executable, r.config.Args...)
	stdin, err := adapterStdinPipe(cmd)
	if err != nil {
		return Result{}, fmt.Errorf("open adapter stdin: %w", err)
	}
	stdout, err := adapterStdoutPipe(cmd)
	if err != nil {
		return Result{}, fmt.Errorf("open adapter stdout: %w", err)
	}
	stderr := &limitedBuffer{limit: r.config.MaxStderrBytes}
	cmd.Stderr = stderr
	if err := adapterStart(cmd); err != nil {
		return Result{}, fmt.Errorf("start adapter: %w", err)
	}

	writeDone := make(chan error, 1)
	go func() {
		defer stdin.Close()
		writer := adapterNewJSONLWriter(stdin)
		for _, line := range lines {
			if _, err := writer.Write(line); err != nil {
				writeDone <- err
				return
			}
			if err := writer.WriteByte('\n'); err != nil {
				writeDone <- err
				return
			}
		}
		writeDone <- writer.Flush()
	}()

	var result Result
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, min(64<<10, r.config.MaxMessageBytes+2)), r.config.MaxMessageBytes+2)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(line) == 0 {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return result, errors.New("adapter emitted an empty JSONL message")
		}
		if len(line) > r.config.MaxMessageBytes {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return result, fmt.Errorf("adapter response exceeds %d-byte message limit", r.config.MaxMessageBytes)
		}
		if !json.Valid(line) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return result, errors.New("adapter emitted invalid JSON")
		}
		result.Messages = append(result.Messages, json.RawMessage(line))
	}
	if err := scanner.Err(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return result, fmt.Errorf("read adapter stdout (message may exceed limit): %w", err)
	}
	waitErr := cmd.Wait()
	writeErr := <-writeDone
	result.Stderr, result.StderrTruncated = stderr.snapshot()
	if runCtx.Err() != nil {
		return result, fmt.Errorf("adapter cancelled or timed out: %w", runCtx.Err())
	}
	if writeErr != nil && !errors.Is(writeErr, os.ErrClosed) {
		return result, fmt.Errorf("write adapter stdin: %w", writeErr)
	}
	if waitErr != nil {
		return result, fmt.Errorf("adapter failed: %w: %s", waitErr, strings.TrimSpace(string(result.Stderr)))
	}
	return result, nil
}

func (r *Runner) verifyExecutable() error {
	info, err := adapterStat(r.config.Executable)
	if err != nil {
		return fmt.Errorf("inspect adapter executable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("adapter executable is not a regular file")
	}
	file, err := adapterOpen(r.config.Executable)
	if err != nil {
		return fmt.Errorf("open adapter executable: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := adapterCopy(hash, file); err != nil {
		return fmt.Errorf("hash adapter executable: %w", err)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != r.config.ExpectedSHA256 {
		return fmt.Errorf("adapter executable SHA-256 mismatch: got %s", actual)
	}
	return nil
}

type limitedBuffer struct {
	mu        sync.Mutex
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		_, _ = b.buffer.Write(p[:min(remaining, len(p))])
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

func (b *limitedBuffer) snapshot() ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buffer.Bytes()...), b.truncated
}
