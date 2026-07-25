package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
)

const (
	exitOK        = 0
	exitFailure   = 1
	exitUsage     = 2
	exitCancelled = 130
)

var exit = os.Exit
var notifyContext = signal.NotifyContext

func main() {
	ctx, stop := notifyContext(context.Background(), os.Interrupt)
	defer stop()
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	if errors.Is(ctx.Err(), context.Canceled) && code == exitFailure {
		code = exitCancelled
	}
	exit(code)
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: sepia-cli <inspect|validate|inventory|analyze|analyze-operation|status|search|export|recover|resume> [flags]")
	fmt.Fprintln(w, "Use 'sepia-cli <command> -h' for command flags. Exit codes: 0 success, 1 operation error, 2 usage, 130 interrupted.")
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}
