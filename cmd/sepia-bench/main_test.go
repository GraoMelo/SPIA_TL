package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/testdata/gen"
)

func TestRunNoArgs(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run(nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(out.String(), "sepia-bench") {
		t.Fatalf("out=%q", out.String())
	}
}

func TestRunHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if code := run([]string{"help"}, &out, &errBuf); code != 0 {
		t.Fatalf("code=%d", code)
	}
}

func TestRunBadFlag(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-nope"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"nope"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestRunCommandMissing(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"run", "-arm", "c", "-corpus", "mini"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("code=%d err=%s", code, errBuf.String())
	}
}

func TestCLIGenRunQueryCompare(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	t.Setenv("SEPIA_BENCH_FULL", "")
	root := t.TempDir()
	corpus := filepath.Join(root, "mini")
	outA := filepath.Join(root, "arm-a")
	outB := filepath.Join(root, "arm-b")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "mini", "--seed", "42", "--out", corpus}, &stdout, &stderr); code != 0 {
		t.Fatalf("gen-corpus code=%d err=%s", code, stderr.String())
	}
	if code := run([]string{"run", "--arm", "c", "--corpus", corpus, "--runs", "3", "--out", outA}, &stdout, &stderr); code != 0 {
		t.Fatalf("run c code=%d err=%s", code, stderr.String())
	}
	if code := run([]string{"run", "--arm", "c", "--corpus", corpus, "--runs", "2", "--out", outB, "--profile"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run c profile code=%d err=%s", code, stderr.String())
	}
	qpath := filepath.Join(root, "query.json")
	if code := run([]string{"query", "--arm", "a", "--suite", "golden", "--repeat", "2", "--out", qpath}, &stdout, &stderr); code != 0 {
		t.Fatalf("query code=%d err=%s", code, stderr.String())
	}
	sum := filepath.Join(root, "summary.md")
	if code := run([]string{"compare", outA, outB, "--out", sum}, &stdout, &stderr); code != 0 {
		t.Fatalf("compare code=%d err=%s", code, stderr.String())
	}
	if _, err := os.Stat(sum); err != nil {
		t.Fatal(err)
	}
}

func TestGenCorpusUsage(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"gen-corpus"}, &out, &errBuf); code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestQueryBadSuite(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"query", "--arm", "a", "--suite", "nope"}, &out, &errBuf); code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestCompareUsage(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"compare", "onlyone", "--out", "x.md"}, &out, &errBuf); code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestGenGapCLI(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	dir := t.TempDir()
	var out, errBuf bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "gap", "--seed", "42", "--out", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf.String())
	}
	if err := gen.CheckGroundTruth(dir); err != nil {
		t.Fatal(err)
	}
}

func TestDumpChunksTiny(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	dir := t.TempDir()
	corpus := filepath.Join(dir, "c")
	out := filepath.Join(dir, "chunks.jsonl")
	var buf, errBuf bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "mini", "--seed", "42", "--out", corpus}, &buf, &errBuf); code != 0 {
		t.Fatalf("gen code=%d err=%s", code, errBuf.String())
	}
	buf.Reset()
	errBuf.Reset()
	if code := run([]string{"dump-chunks", "--corpus", corpus, "--out", out}, &buf, &errBuf); code != 0 {
		t.Fatalf("dump code=%d err=%s out=%s", code, errBuf.String(), buf.String())
	}
	if !strings.Contains(buf.String(), "sha256=") {
		t.Fatalf("out=%q", buf.String())
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}
