package gen

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGenCorpusDeterministic(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	t.Setenv("SEPIA_BENCH_FULL", "")
	a := t.TempDir()
	b := t.TempDir()
	if err := Generate(KindMini, 42, a); err != nil {
		t.Fatal(err)
	}
	if err := Generate(KindMini, 42, b); err != nil {
		t.Fatal(err)
	}
	ha, err := TreeHash(a)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := TreeHash(b)
	if err != nil {
		t.Fatal(err)
	}
	if ha != hb {
		t.Fatalf("hash mismatch: %s vs %s", ha, hb)
	}
	c := t.TempDir()
	if err := Generate(KindMini, 43, c); err != nil {
		t.Fatal(err)
	}
	hc, err := TreeHash(c)
	if err != nil {
		t.Fatal(err)
	}
	if hc == ha {
		t.Fatal("different seed produced same hash")
	}
}

func TestGenGapGroundTruthMatchesInjection(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	t.Setenv("SEPIA_BENCH_FULL", "")
	dir := t.TempDir()
	if err := Generate(KindGap, 42, dir); err != nil {
		t.Fatal(err)
	}
	if err := CheckGroundTruth(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ground-truth.json")); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateUnknownKind(t *testing.T) {
	if err := Generate("nope", 1, t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestGenerateRequiresOut(t *testing.T) {
	if err := Generate(KindMini, 1, ""); err == nil {
		t.Fatal("expected error")
	}
}

func TestGenerateKindATinyStandIn(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "")
	t.Setenv("SEPIA_BENCH_FULL", "")
	dir := t.TempDir()
	if err := Generate(KindA, 7, dir); err != nil {
		t.Fatal(err)
	}
	if CountFor(KindA) != 16 {
		t.Fatalf("tiny stand-in count=%d", CountFor(KindA))
	}
}

func TestVerifyExpectUnknown(t *testing.T) {
	if err := verifyExpect(t.TempDir(), Expect{Kind: "nope"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestFileKindEmpty(t *testing.T) {
	if fileKind(0, 0) != "log" {
		t.Fatal(fileKind(0, 0))
	}
}

func TestCountForFullAndGap(t *testing.T) {
	t.Setenv("SEPIA_BENCH_FULL", "1")
	t.Setenv("SEPIA_BENCH_TINY", "")
	if CountFor(KindA) != 50000 {
		t.Fatalf("full a=%d", CountFor(KindA))
	}
	if CountFor(KindGap) != 0 {
		t.Fatalf("gap count via CountFor=%d", CountFor(KindGap))
	}
	if gapFileCount() != 500 {
		t.Fatalf("gapFileCount=%d", gapFileCount())
	}
}

func TestCheckGroundTruthMissing(t *testing.T) {
	if err := CheckGroundTruth(t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestApplyGapPlanTooFew(t *testing.T) {
	_, err := applyGapPlan(t.TempDir(), 1, nil, planFor(false))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestTreeHashMissing(t *testing.T) {
	if _, err := TreeHash(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error")
	}
}

func TestVerifyExpectFailures(t *testing.T) {
	dir := t.TempDir()
	if err := verifyExpect(dir, Expect{Kind: "referenced_missing", Path: "missing.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := verifyExpect(dir, Expect{Kind: "referenced_missing", Path: "missing.txt", Witness: "no-witness"}); err == nil {
		t.Fatal("expected witness error")
	}
	if err := verifyExpect(dir, Expect{Kind: "mass_rename", Path: "nope", Original: "orig"}); err == nil {
		t.Fatal("expected mass_rename error")
	}
	if err := verifyExpect(dir, Expect{Kind: "log_cleared", Path: "nope"}); err == nil {
		t.Fatal("expected log error")
	}
	if err := verifyExpect(dir, Expect{Kind: "temporal_hole", Path: "nope"}); err == nil {
		t.Fatal("expected hole error")
	}
	if err := verifyExpect(dir, Expect{Kind: "hash_mismatch", Path: "nope"}); err == nil {
		t.Fatal("expected hash error")
	}
	p := filepath.Join(dir, "x.log")
	if err := os.WriteFile(p, []byte("no marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyExpect(dir, Expect{Kind: "log_cleared", Path: "x.log"}); err == nil {
		t.Fatal("expected 1102 error")
	}
	if err := verifyExpect(dir, Expect{Kind: "temporal_hole", Path: "x.log"}); err == nil {
		t.Fatal("expected HOLE error")
	}
	sum := SHA256Bytes([]byte("no marker"))
	if err := verifyExpect(dir, Expect{Kind: "hash_mismatch", Path: "x.log", WantSHA: sum}); err == nil {
		t.Fatal("expected not tampered")
	}
	orig := filepath.Join(dir, "orig.bin")
	if err := os.WriteFile(orig, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyExpect(dir, Expect{Kind: "mass_rename", Path: "missing.encrypted", Original: "orig.bin"}); err == nil {
		t.Fatal("expected original still present")
	}
	if err := os.WriteFile(filepath.Join(dir, "gone.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyExpect(dir, Expect{Kind: "referenced_missing", Path: "gone.txt"}); err == nil {
		t.Fatal("expected still present")
	}
}
