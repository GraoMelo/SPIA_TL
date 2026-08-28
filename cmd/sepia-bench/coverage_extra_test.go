package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFirstNonEmptyCases(t *testing.T) {
	if got := firstNonEmpty("", "b", "c"); got != "b" {
		t.Fatalf("got %q", got)
	}
	if got := firstNonEmpty("a", "b"); got != "a" {
		t.Fatalf("got %q", got)
	}
	if got := firstNonEmpty("", "", ""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestHashWalkMissingDir(t *testing.T) {
	if _, _, err := hashWalk(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error")
	}
}

func TestMaybeStartProfileOnAndOff(t *testing.T) {
	stop, err := maybeStartProfile(runOpts{out: t.TempDir(), profile: true})
	if err != nil {
		t.Fatal(err)
	}
	if stop == nil {
		t.Fatal("nil stop")
	}
	stop()
	noStop, err := maybeStartProfile(runOpts{out: t.TempDir()})
	if err != nil || noStop != nil {
		t.Fatalf("noStop non-nil=%v err=%v", noStop != nil, err)
	}
}

func TestReportWriteLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "r.json")
	r := Report{Arm: "c", RunIndex: 2, Ingest: IngestMetrics{FilesPerSec: 3.14, CorpusBytes: 7}}
	if err := writeReportJSON(path, r); err != nil {
		t.Fatal(err)
	}
	got, err := loadReport(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Arm != "c" || got.Ingest.FilesPerSec != 3.14 {
		t.Fatalf("%+v", got)
	}
}

func TestLoadReportErrors(t *testing.T) {
	if _, err := loadReport(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("expected missing error")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadReport(bad); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestValidateRunEdges(t *testing.T) {
	if err := validateRun(runOpts{arm: "z", corpus: "x", out: "y", runs: 1}); err == nil {
		t.Fatal("expected invalid arm")
	}
	if err := validateRun(runOpts{arm: "a", corpus: "", out: "y", runs: 1}); err == nil {
		t.Fatal("expected missing corpus")
	}
	if err := validateRun(runOpts{arm: "a", corpus: "x", out: "y", runs: 0}); err == nil {
		t.Fatal("expected bad runs")
	}
}

func TestReorderArgsPositionals(t *testing.T) {
	got := reorderArgs([]string{"--arm", "c", "run"})
	if len(got) != 3 || got[0] != "--arm" || got[1] != "c" || got[2] != "run" {
		t.Fatalf("%v", got)
	}
	got2 := reorderArgs([]string{"--", "--arm", "c"})
	if len(got2) != 2 || got2[0] != "--arm" {
		t.Fatalf("%v", got2)
	}
}

func TestCompareBadDir(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"compare", filepath.Join(t.TempDir(), "nope")}, &out, &errBuf); code == 0 {
		t.Fatalf("expected failure, out=%s", out.String())
	}
}