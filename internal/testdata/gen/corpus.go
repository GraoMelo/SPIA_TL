package gen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	KindA    = "a"
	KindGap  = "gap"
	KindMini = "mini"
)

type Manifest struct {
	Kind       string `json:"kind"`
	Seed       int64  `json:"seed"`
	Files      int    `json:"files"`
	Tiny       bool   `json:"tiny"`
	TinyReason string `json:"tiny_reason,omitempty"`
}

func TinyRequested() bool {
	return os.Getenv("SEPIA_BENCH_TINY") == "1"
}

func FullRequested() bool {
	return os.Getenv("SEPIA_BENCH_FULL") == "1"
}

func Generate(kind string, seed int64, out string) error {
	if out == "" {
		return fmt.Errorf("gen: out is required")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	switch kind {
	case KindA, KindMini:
		return writePlain(kind, seed, out)
	case KindGap:
		return writeGap(seed, out)
	default:
		return fmt.Errorf("gen: unknown kind %q (want a, gap, mini)", kind)
	}
}

func CountFor(kind string) int {
	tiny := TinyRequested()
	full := FullRequested()
	switch kind {
	case KindMini:
		if tiny {
			return 16
		}
		return 500
	case KindA:
		if full {
			return 50000
		}
		return 16
	default:
		return 0
	}
}

func writePlain(kind string, seed int64, out string) error {
	n := CountFor(kind)
	if n <= 0 {
		return fmt.Errorf("gen: no file count for kind %q", kind)
	}
	if err := emitFiles(out, seed, n); err != nil {
		return err
	}
	m := Manifest{Kind: kind, Seed: seed, Files: n, Tiny: tinyStandIn(kind)}
	if m.Tiny {
		m.TinyReason = tinyReason(kind)
	}
	return writeJSON(filepath.Join(out, "MANIFEST.json"), m)
}

func tinyStandIn(kind string) bool {
	if TinyRequested() {
		return true
	}
	return kind == KindA && !FullRequested()
}

func tinyReason(kind string) string {
	if kind == KindA && !FullRequested() {
		return "kind a writes a tiny stand-in unless SEPIA_BENCH_FULL=1 (50000 files, not 40GB). SEPIA_BENCH_TINY=1 also forces tiny counts. kind mini is the CI corpus, never corpus-a."
	}
	return "SEPIA_BENCH_TINY=1"
}

func emitFiles(root string, seed int64, n int) error {
	for i := 0; i < n; i++ {
		rel, body := filePayload(seed, i, fileKind(i, n))
		if err := writeFile(filepath.Join(root, filepath.FromSlash(rel)), body, fileMTime(seed, i)); err != nil {
			return err
		}
	}
	return nil
}

func fileKind(i, n int) string {
	if n <= 0 {
		return "log"
	}
	p := i * 100 / n
	switch {
	case p < 60:
		return "log"
	case p < 85:
		return "office"
	case p < 95:
		return "pdf"
	default:
		return "scan"
	}
}

func filePayload(seed int64, i int, kind string) (string, string) {
	switch kind {
	case "office":
		return fmt.Sprintf("office/doc-%05d.bin", i), fmt.Sprintf("PK\x03\x04 seed=%d i=%d office\n", seed, i)
	case "pdf":
		return fmt.Sprintf("pdf/doc-%05d.pdf", i), fmt.Sprintf("%%PDF-1.4 seed=%d i=%d text\n", seed, i)
	case "scan":
		return fmt.Sprintf("pdf/scan-%05d.pdf", i), fmt.Sprintf("%%PDF-SCAN seed=%d i=%d\n", seed, i)
	default:
		return fmt.Sprintf("logs/log-%05d.log", i), fmt.Sprintf("ts=%d seed=%d i=%d log line CVE-2026-%04d\n", 1_700_000_000+i, seed, i, i)
	}
}

func writeFile(path, content string, mtime time.Time) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Chtimes(path, mtime, mtime)
}

func fileMTime(seed int64, i int) time.Time {
	return time.Unix(1_700_000_000+seed+int64(i), 0).UTC()
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFile(path, string(data), time.Unix(1_700_000_000, 0).UTC())
}
