package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stdout)
		return exitOK
	}
	if args[0] == "-h" || args[0] == "--help" {
		usage(stdout)
		return exitOK
	}
	if hasFlagPrefix(args[0]) {
		fmt.Fprintf(stderr, "sepia-bench: unknown flag %s\n", args[0])
		return exitUsage
	}
	cmd := args[0]
	rest := args[1:]
	var err error
	switch cmd {
	case "gen-corpus":
		err = cmdGenCorpus(rest, stdout, stderr)
	case "run":
		err = cmdRun(rest, stdout, stderr)
	case "query":
		err = cmdQuery(rest, stdout, stderr)
	case "compare":
		err = cmdCompare(rest, stdout, stderr)
	case "dump-chunks":
		err = cmdDumpChunks(rest, stdout, stderr)
	case "help":
		usage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "sepia-bench: unknown command %q\n", cmd)
		usage(stderr)
		return exitUsage
	}
	if err == nil {
		return exitOK
	}
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if errors.Is(err, errUsage) {
		fmt.Fprintf(stderr, "sepia-bench: %v\n", err)
		return exitUsage
	}
	fmt.Fprintf(stderr, "sepia-bench: %v\n", err)
	return exitFailure
}

var errUsage = errors.New("usage")

func usage(w io.Writer) {
	fmt.Fprintln(w, "sepia-bench")
	fmt.Fprintln(w, "commands: gen-corpus, run, query, compare, dump-chunks")
	fmt.Fprintln(w, "  gen-corpus --kind a|gap|mini --seed 42 --out DIR")
	fmt.Fprintln(w, "  run --arm a|b|c --corpus DIR --runs 3 --out DIR")
	fmt.Fprintln(w, "  query --arm a|b|c --suite golden --repeat N [--index DIR]")
	fmt.Fprintln(w, "  compare DIR [DIR ...] --out summary.md [--force]")
	fmt.Fprintln(w, "  dump-chunks --corpus DIR --out chunks.jsonl [--arm c]")
	fmt.Fprintln(w, "kind a writes a tiny stand-in unless SEPIA_BENCH_FULL=1.")
	fmt.Fprintln(w, "SEPIA_BENCH_TINY=1 forces tiny counts. kind mini is never the 40GB corpus-a.")
}

func hasFlagPrefix(s string) bool {
	return len(s) > 0 && s[0] == '-'
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}
