package gen

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPayloadSizeTinyUnchanged(t *testing.T) {
	t.Setenv("SEPIA_BENCH_FULL", "")
	t.Setenv("SEPIA_BENCH_TINY", "1")
	dir := t.TempDir()
	if err := Generate(KindMini, 42, dir); err != nil {
		t.Fatal(err)
	}
	n := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Base(path) == "MANIFEST.json" {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		if st.Size() >= 1024 {
			t.Errorf("%s size=%d want < 1KiB", path, st.Size())
		}
		n++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no content files")
	}
	if payloadSize("log", false) >= 1024 {
		t.Fatalf("tiny payloadSize=%d", payloadSize("log", false))
	}
}

func TestPlannedCorpusBytesFullA(t *testing.T) {
	t.Setenv("SEPIA_BENCH_FULL", "1")
	t.Setenv("SEPIA_BENCH_TINY", "")
	if CountFor(KindA) != 50000 {
		t.Fatalf("CountFor(a)=%d", CountFor(KindA))
	}
	got := PlannedCorpusBytes(KindA)
	lo, hi := int64(38)<<30, int64(42)<<30
	if got < lo || got > hi {
		t.Fatalf("PlannedCorpusBytes=%d want [%d, %d]", got, lo, hi)
	}
	if PlannedCorpusBytes(KindMini) >= lo {
		t.Fatal("kind mini must not plan a 40GB corpus")
	}
}

func TestFullPayloadDeterministicSmallN(t *testing.T) {
	a := padBlock(42, 3)
	b := padBlock(42, 3)
	if !bytes.Equal(a, b) {
		t.Fatal("padBlock not deterministic")
	}
	if bytes.Equal(padBlock(42, 3), padBlock(42, 4)) {
		t.Fatal("padBlock ignores i")
	}
	if bytes.Equal(padBlock(1, 3), padBlock(2, 3)) {
		t.Fatal("padBlock ignores seed")
	}
	dir := t.TempDir()
	p1 := filepath.Join(dir, "one.log")
	p2 := filepath.Join(dir, "two.log")
	_, hdr := filePayload(42, 0, "log")
	block := padBlock(42, 0)
	size := payloadSize("log", true)
	mt := fileMTime(42, 0)
	if err := writePaddedFile(p1, hdr, block, size, mt); err != nil {
		t.Fatal(err)
	}
	if err := writePaddedFile(p2, hdr, block, size, mt); err != nil {
		t.Fatal(err)
	}
	b1, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(p2)
	if err != nil {
		t.Fatal(err)
	}
	if SHA256Bytes(b1) != SHA256Bytes(b2) {
		t.Fatal("padded file hash mismatch")
	}
	if len(b1) != size {
		t.Fatalf("size=%d want=%d", len(b1), size)
	}
	if !bytes.HasPrefix(b1, []byte(hdr)) {
		t.Fatal("missing log header")
	}
	if !bytes.Contains(b1, []byte("CVE-2026-0000")) {
		t.Fatal("missing CVE token")
	}
}

func TestFileKindMixFull(t *testing.T) {
	const n = 50000
	var logN, officeN, pdfN, scanN int
	for i := 0; i < n; i++ {
		switch fileKind(i, n) {
		case "log":
			logN++
		case "office":
			officeN++
		case "pdf":
			pdfN++
		case "scan":
			scanN++
		default:
			t.Fatalf("unexpected kind %q at i=%d", fileKind(i, n), i)
		}
	}
	if logN != 30000 || officeN != 12500 || pdfN != 5000 || scanN != 2500 {
		t.Fatalf("mix log=%d office=%d pdf=%d scan=%d", logN, officeN, pdfN, scanN)
	}
}
