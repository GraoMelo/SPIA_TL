package main

import (
	"context"
	"os"
	"testing"
)

func TestMainUsesRunExitCode(t *testing.T) {
	originalArgs, originalExit, originalNotify := os.Args, exit, notifyContext
	t.Cleanup(func() {
		os.Args, exit, notifyContext = originalArgs, originalExit, originalNotify
	})
	var code int
	exit = func(value int) { code = value }
	os.Args = []string{"sepia-cli", "unknown"}
	main()
	if code != exitUsage {
		t.Fatalf("exit code = %d", code)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	notifyContext = func(context.Context, ...os.Signal) (context.Context, context.CancelFunc) { return ctx, func() {} }
	os.Args = []string{"sepia-cli", "analyze-operation", "--manifest", "missing"}
	main()
	if code != exitCancelled {
		t.Fatalf("cancelled exit code = %d", code)
	}
}

func TestRunUsageAndCancelledFailure(t *testing.T) {
	if code := run(context.Background(), nil, discard{}, discard{}); code != exitUsage {
		t.Fatalf("empty run = %d", code)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if code := run(ctx, []string{"analyze-operation", "--manifest", "missing"}, discard{}, discard{}); code != exitCancelled {
		t.Fatalf("cancelled run = %d", code)
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
