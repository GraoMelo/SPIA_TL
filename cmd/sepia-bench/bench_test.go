package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFingerprintStable(t *testing.T) {
	a := Fingerprint(CollectMachine())
	b := Fingerprint(CollectMachine())
	if a != b {
		t.Fatalf("%s vs %s", a, b)
	}
	if a == "" {
		t.Fatal("empty fingerprint")
	}
	m := MachineInfo{CPUModel: "x", Cores: 8, RAMGB: 32, Disk: "nvme", OS: "windows 11 26100", Kernel: "26100"}
	if Fingerprint(m) != Fingerprint(m) {
		t.Fatal("injected fingerprint unstable")
	}
}

func TestCompareRejectsMixedFingerprints(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	writeMiniReport(t, a, "a", "fp-one")
	writeMiniReport(t, b, "b", "fp-two")
	_, err := compareGroups([][]Report{
		{{HardwareFingerprint: "fp-one", Arm: "a"}},
		{{HardwareFingerprint: "fp-two", Arm: "b"}},
	}, false)
	if err == nil {
		t.Fatal("expected mixed fingerprint error")
	}
	if !strings.Contains(err.Error(), "mixed hardware fingerprints") {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	code := run([]string{"compare", a, b, "--out", filepath.Join(root, "x.md")}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("code=%d err=%s", code, stderr.String())
	}
	sum := filepath.Join(root, "forced.md")
	code = run([]string{"compare", a, b, "--force", "--out", sum}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("force code=%d err=%s", code, stderr.String())
	}
	body, err := os.ReadFile(sum)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "WARNING: mixed hardware fingerprints") {
		t.Fatalf("missing warning: %s", body)
	}
}

func TestMetricsMedianAndIQR(t *testing.T) {
	got := Median([]float64{1, 2, 3, 4, 5})
	if got != 3 {
		t.Fatalf("median=%v", got)
	}
	iqr := IQR([]float64{1, 2, 3, 4, 5})
	if iqr != 2 {
		t.Fatalf("iqr=%v", iqr)
	}
	if Median(nil) != 0 || IQR(nil) != 0 {
		t.Fatal("empty")
	}
	if Median([]float64{9}) != 9 {
		t.Fatal("single")
	}
	if percentile([]float64{1, 2}, -1) != 1 {
		t.Fatal("clamp low")
	}
	if percentile([]float64{1, 2}, 2) != 2 {
		t.Fatal("clamp high")
	}
}

func TestRecallAtKComputation(t *testing.T) {
	if RecallAtK(nil, []string{"a"}, 10) != 1 {
		t.Fatal("zero relevant")
	}
	if RecallAtK([]string{"a", "b"}, []string{"a", "b"}, 10) != 1 {
		t.Fatal("all relevant")
	}
	got := RecallAtK([]string{"a", "b", "c"}, []string{"a"}, 10)
	if math.Abs(got-1.0/3.0) > 1e-9 {
		t.Fatalf("k>results got=%v", got)
	}
	if RecallAtK([]string{"a"}, []string{"x", "a"}, 0) != 0 {
		t.Fatal("k=0")
	}
	if MRRAtK([]string{"a"}, []string{"x", "a"}, 10) != 0.5 {
		t.Fatal("mrr")
	}
	if MRRAtK(nil, []string{"a"}, 10) != 1 {
		t.Fatal("mrr empty relevant")
	}
	if MRRAtK([]string{"a"}, []string{"x"}, 10) != 0 {
		t.Fatal("mrr miss")
	}
}

func TestReorderArgsAndBool(t *testing.T) {
	got := reorderArgs([]string{"dirA", "dirB", "--out", "s.md", "--force"})
	if strings.Join(got, " ") != "--out s.md --force dirA dirB" {
		t.Fatalf("%v", got)
	}
	if !isBoolFlag("--force") || isBoolFlag("--out") {
		t.Fatal("bool flags")
	}
}

func TestCorpusLocation(t *testing.T) {
	if corpusLocation("/mnt/c/x") == "" {
		t.Fatal("empty")
	}
}

func TestValidArm(t *testing.T) {
	if validArm("z") || !validArm("a") {
		t.Fatal("arm")
	}
}

func TestDropPageCache(t *testing.T) {
	if dropPageCache() == "" {
		t.Fatal("empty")
	}
}

func writeMiniReport(t *testing.T, dir, arm, fp string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := Report{
		HardwareFingerprint: fp,
		Arm:                 arm,
		Ingest:              IngestMetrics{FilesPerSec: 10, MBPerSec: 1, Files: 4},
		CorpusLocation:      "windows-native",
	}
	if err := writeReportJSON(filepath.Join(dir, "run-1.json"), r); err != nil {
		t.Fatal(err)
	}
	r.Warmup = false
	r.RunIndex = 2
	if err := writeReportJSON(filepath.Join(dir, "run-2.json"), r); err != nil {
		t.Fatal(err)
	}
}
