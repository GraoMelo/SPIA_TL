package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/testdata/golden"
)

func TestFingerprintEnvOverrides(t *testing.T) {
	t.Setenv("SEPIA_BENCH_CPU", "cpu-x")
	t.Setenv("SEPIA_BENCH_RAM_GB", "32")
	t.Setenv("SEPIA_BENCH_DISK", "nvme")
	t.Setenv("SEPIA_BENCH_OS", "windows 11 26100")
	t.Setenv("SEPIA_BENCH_KERNEL", "26100")
	m := CollectMachine()
	if m.CPUModel != "cpu-x" || m.RAMGB != 32 || m.Disk != "nvme" {
		t.Fatalf("%+v", m)
	}
	if m.OS != "windows 11 26100" || m.Kernel != "26100" {
		t.Fatalf("%+v", m)
	}
	t.Setenv("SEPIA_BENCH_RAM_GB", "nope")
	if ramGB() != 0 {
		t.Fatal(ramGB())
	}
}

func TestRunNotDir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	code := run([]string{"run", "--arm", "c", "--corpus", f, "--out", t.TempDir()}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("code=%d err=%s", code, errBuf.String())
	}
}

func TestRunZeroRuns(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"run", "--arm", "a", "--corpus", t.TempDir(), "--runs", "0", "--out", t.TempDir()}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestQueryRepeatAndArm(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"query", "--arm", "a", "--repeat", "0"}, &out, &errBuf); code != 2 {
		t.Fatalf("repeat code=%d", code)
	}
	if code := run([]string{"query", "--suite", "golden"}, &out, &errBuf); code != 2 {
		t.Fatalf("arm code=%d", code)
	}
}

func TestCompareNoOut(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"compare", "a", "b"}, &out, &errBuf); code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestCompareEmptyDir(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	var out, errBuf bytes.Buffer
	if code := run([]string{"compare", a, b, "--out", filepath.Join(t.TempDir(), "s.md")}, &out, &errBuf); code != 1 {
		t.Fatalf("code=%d err=%s", code, errBuf.String())
	}
}

func TestLoadDirReportsFallback(t *testing.T) {
	dir := t.TempDir()
	r := Report{HardwareFingerprint: "z", Arm: "c"}
	if err := writeReportJSON(filepath.Join(dir, "other.json"), r); err != nil {
		t.Fatal(err)
	}
	got, err := loadDirReports(dir)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestLastNonWarmup(t *testing.T) {
	if lastNonWarmup(nil).Arm != "" {
		t.Fatal("empty")
	}
	g := []Report{{Arm: "a", Warmup: true}}
	if lastNonWarmup(g).Arm != "a" {
		t.Fatal("warmup only")
	}
}

func TestRecallNegativeK(t *testing.T) {
	if RecallAtK([]string{"a"}, []string{"a"}, -1) != 0 {
		t.Fatal("neg k")
	}
	if MRRAtK([]string{"a"}, []string{"a"}, -1) != 0 {
		t.Fatal("mrr neg")
	}
}

func TestRunHelpFlag(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"run", "-h"}, &out, &errBuf); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf.String())
	}
}

func TestGenCorpusUnknownKind(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "z", "--out", t.TempDir()}, &out, &errBuf); code != 1 {
		t.Fatalf("code=%d", code)
	}
}

func TestUniqueFingerprintsSkipEmpty(t *testing.T) {
	got := uniqueFingerprints([][]Report{{{Arm: "a"}}, {{HardwareFingerprint: "x"}}})
	if len(got) != 1 || got[0] != "x" {
		t.Fatalf("%v", got)
	}
}

func TestEvalGoldenAndSyntheticHits(t *testing.T) {
	q := golden.Query{ID: "q-1", Class: "exact_term", Query: "x", Relevant: []string{"d1"}}
	qm, lat, err := evalGolden([]golden.Query{q}, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if qm.RecallAt10 != 1 || qm.RecallAt1Exact != 1 {
		t.Fatalf("%+v", qm)
	}
	if len(lat) != 1 {
		t.Fatal(lat)
	}
	sem := golden.Query{ID: "q-2", Class: "semantic", Query: "y", Relevant: []string{"d1"}}
	hits := syntheticHits(sem, 10)
	if hits[0] == "d1" {
		t.Fatal("semantic should not keep relevant at rank 1")
	}
	if RecallAtK([]string{"a"}, []string{"a", "a"}, 10) != 1 {
		t.Fatal("dup hits")
	}
}
