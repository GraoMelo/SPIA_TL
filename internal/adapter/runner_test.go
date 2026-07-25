package adapter

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRunnerJSONLAndLimitedStderr(t *testing.T) {
	runner := testRunner(t, "echo", 12)
	result, err := runner.Run(context.Background(), []any{map[string]string{"value": "one"}, map[string]int{"value": 2}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Messages) != 2 || string(result.Messages[0]) != `{"value":"one"}` {
		t.Fatalf("unexpected messages: %q", result.Messages)
	}
	if len(result.Stderr) != 12 || !result.StderrTruncated {
		t.Fatalf("stderr was not capped: len=%d truncated=%v", len(result.Stderr), result.StderrTruncated)
	}
}

func TestRunnerTimeoutAndHashMismatch(t *testing.T) {
	runner := testRunner(t, "sleep", 64)
	start := time.Now()
	_, err := runner.Run(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 3*time.Second {
		t.Fatalf("expected prompt timeout, got %v after %v", err, time.Since(start))
	}

	executable, _ := os.Executable()
	bad, err := New(Config{Executable: executable, ExpectedSHA256: strings.Repeat("0", 64), Args: []string{"-test.run=TestRunnerHelperProcess", "--", "echo"}, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Run(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected hash mismatch, got %v", err)
	}
}

func TestRunnerRejectsOversizedRequest(t *testing.T) {
	runner := testRunner(t, "echo", 64)
	runner.config.MaxMessageBytes = 8
	if _, err := runner.Run(context.Background(), []any{strings.Repeat("x", 20)}); err == nil || !strings.Contains(err.Error(), "message limit") {
		t.Fatalf("expected message limit error, got %v", err)
	}
}

func TestRunnerRejectsMalformedResponses(t *testing.T) {
	for _, mode := range []string{"empty", "invalid", "large"} {
		t.Run(mode, func(t *testing.T) {
			runner := testRunner(t, mode, 64)
			runner.config.MaxMessageBytes = 16
			if _, err := runner.Run(context.Background(), nil); err == nil {
				t.Fatal("expected response error")
			}
		})
	}
}

func TestRunnerRequestMarshalAndChildFailure(t *testing.T) {
	runner := testRunner(t, "echo", 64)
	if _, err := runner.Run(context.Background(), []any{make(chan int)}); err == nil || !strings.Contains(err.Error(), "encode request 0") {
		t.Fatalf("marshal error = %v", err)
	}
	runner = testRunner(t, "fail", 64)
	if _, err := runner.Run(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "adapter failed") {
		t.Fatalf("child failure = %v", err)
	}
}

func testRunner(t *testing.T, mode string, stderrLimit int) *Runner {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(content)
	timeout := 150 * time.Millisecond
	if mode != "sleep" {
		timeout = 5 * time.Second
	}
	runner, err := New(Config{
		Executable: executable, ExpectedSHA256: hex.EncodeToString(hash[:]),
		Args: []string{"-test.run=TestRunnerHelperProcess", "--", mode}, Timeout: timeout,
		MaxMessageBytes: 1024, MaxStderrBytes: stderrLimit,
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestRunnerHelperProcess(t *testing.T) {
	if len(os.Args) < 2 {
		return
	}
	mode := os.Args[len(os.Args)-1]
	switch mode {
	case "echo":
		_, _ = fmt.Fprint(os.Stderr, strings.Repeat("diagnostic", 20))
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			fmt.Println(scanner.Text())
		}
	case "sleep":
		time.Sleep(10 * time.Second)
	case "empty":
		fmt.Fprintln(os.Stdout)
	case "invalid":
		fmt.Fprintln(os.Stdout, "not json")
	case "large":
		fmt.Fprintln(os.Stdout, `"`+strings.Repeat("x", 32)+`"`)
	case "boundary-large":
		fmt.Fprintln(os.Stdout, `"`+strings.Repeat("x", 15)+`"`)
	case "fail":
		fmt.Fprintln(os.Stderr, "failed")
		os.Exit(7)
	default:
		return
	}
	os.Exit(0)
}
