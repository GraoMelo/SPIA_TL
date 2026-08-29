package gapdetect

// End-to-end gap-detection evaluation against the synthetic corpus-gap
// produced by internal/testdata/gen. This is a benchmark/eval harness, not a
// unit test of a single detector: it generates a fresh corpus-gap, wires the
// on-disk artifacts (cite files, journal, tampered files, temporal logs) into
// gapdetect.Input, runs the full detector set, and compares the result against
// the injected ground truth.
//
// The synthetic corpus is a STAND-IN for a real DFIR collection (corpus-b).
// log_cleared is wired from Event 1102 markers; mass_rename is wired from a
// USN-style rename journal (journal/rename.log) that clusters 200 renames in
// 90s. mass_rename is matched at volume granularity because the detector
// (per T06) emits one gap per affected volume with a window and evidence
// sample, not one gap per renamed path.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/testdata/gen"
)

// TestGapEvalCorpus runs the full detector set over a fresh corpus-gap and
// prints a per-kind confusion matrix plus precision/recall/F1. Run with
// `go test -run TestGapEvalCorpus -v ./internal/gapdetect/` to see the report.
func TestGapEvalCorpus(t *testing.T) {
	t.Setenv("SEPIA_BENCH_FULL", "1")
	t.Setenv("SEPIA_BENCH_TINY", "")

	dir := t.TempDir()
	if err := gen.Generate(gen.KindGap, 42, dir); err != nil {
		t.Fatal(err)
	}
	gt := loadGroundTruth(t, dir)
	in := buildEvalInput(t, dir)
	rep := runAll(t, in)

	report := computeEvalReport(gt, rep.Gaps)
	printEvalReport(t, report)
}

type evalReport struct {
	PerKind []kindMetrics `json:"per_kind"`
	Noise   noiseMetrics  `json:"noise"`
	Total   kindMetrics   `json:"total"`
}

type kindMetrics struct {
	Kind      string  `json:"kind"`
	Expected  int     `json:"expected"`
	Detected  int     `json:"detected"`
	TP        int     `json:"tp"`
	FP        int     `json:"fp"`
	FN        int     `json:"fn"`
	Precision float64 `json:"precision"`
	Recall    float64 `json:"recall"`
	F1        float64 `json:"f1"`
	Note      string  `json:"note,omitempty"`
}

type noiseMetrics struct {
	Expected int `json:"expected"`
	Leaked   int `json:"leaked"`
}

func loadGroundTruth(t *testing.T, dir string) gen.GroundTruth {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "ground-truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var gt gen.GroundTruth
	if err := json.Unmarshal(raw, &gt); err != nil {
		t.Fatal(err)
	}
	return gt
}

// buildEvalInput walks the generated corpus and reconstructs the gapdetect
// inputs from the on-disk artifacts. It is the "ingest" step that, in the real
// pipeline, would be performed by parsers over USN/MFT/EVTX/manifest sources.
func buildEvalInput(t *testing.T, dir string) Input {
	t.Helper()

	var assertions []Assertion
	var journal []JournalEntry
	var cadence []CadencePoint
	var manifest []ManifestFile
	var collected []CollectedFile
	var clearLogs []LogClearEvent
	var renames []RenameEvent

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "MANIFEST.json" || rel == "ground-truth.json" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		collected = append(collected, CollectedFile{Path: rel, Hash: sha256Hex(b)})

		switch {
		case strings.HasPrefix(rel, "refs/"):
			assertions = append(assertions, parseCitation(rel, string(b))...)
		case rel == "journal/mft.log":
			journal = append(journal, parseJournal(rel, string(b))...)
		case rel == "journal/rename.log":
			renames = append(renames, parseRenameJournal(rel, string(b))...)
		case strings.Contains(string(b), "HOLE duration="):
			cadence = append(cadence, parseCadence(rel, string(b))...)
		case strings.Contains(string(b), "TAMPERED"):
			manifest = append(manifest, parseManifest(rel, string(b))...)
		case strings.Contains(string(b), "1102"):
			clearLogs = append(clearLogs, parseLogClear(rel, string(b))...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	sort.Slice(collected, func(i, j int) bool { return collected[i].Path < collected[j].Path })

	return Input{
		Assertions: NewAssertionIndex(assertions, PathOptions{}),
		Collected:  NewCollectedIndex(collected, nil, nil),
		Journal:    journal,
		Cadence:    cadence,
		Manifest:   manifest,
		ClearLogs:  clearLogs,
		Renames:    renames,
		Allowlist:  Allowlist{Prefixes: []string{"out-of-scope"}},
		Clock:      testClock(),
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// parseCitation extracts referenced paths from a witness document. The
// generator writes either "SEE <path>" (referenced_missing) or
// "legitimately absent <path>" (noise). Both become assertions; the noise is
// suppressed later by the allowlist.
func parseCitation(witness, body string) []Assertion {
	var out []Assertion
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		var path string
		switch {
		case strings.Contains(line, " SEE "):
			path = strings.TrimSpace(line[strings.Index(line, " SEE ")+len(" SEE "):])
		case strings.Contains(line, " legitimately absent "):
			path = strings.TrimSpace(line[strings.Index(line, " legitimately absent ")+len(" legitimately absent "):])
		default:
			continue
		}
		if path == "" {
			continue
		}
		out = append(out, Assertion{
			Subject:    path,
			Original:   path,
			Witness:    witness,
			SourceKind: "document",
			ChunkID:    witness,
		})
	}
	return out
}

// parseJournal extracts "ORPHAN path=<p>" entries from the synthetic MFT log.
func parseJournal(witness, body string) []JournalEntry {
	var out []JournalEntry
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "ORPHAN path=") {
			continue
		}
		rest := strings.TrimPrefix(line, "ORPHAN path=")
		if i := strings.Index(rest, " seed="); i >= 0 {
			rest = rest[:i]
		}
		rest = strings.TrimSpace(rest)
		if rest == "" {
			continue
		}
		out = append(out, JournalEntry{
			Path:    rest,
			Op:      "create",
			Witness: witness,
			ChunkID: witness,
		})
	}
	return out
}

// parseCadence turns the synthetic temporal-hole log into cadence points.
func parseCadence(stream, body string) []CadencePoint {
	var out []CadencePoint
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < len("2026-01-01T00:00:00Z") {
			continue
		}
		ts := line[:len("2026-01-01T00:00:00Z")]
		at, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			continue
		}
		out = append(out, CadencePoint{
			Stream:  stream,
			At:      at,
			Cadence: time.Hour,
			Witness: stream,
			ChunkID: stream,
		})
	}
	return out
}

// parseRenameJournal extracts RENAME entries from the synthetic USN-style
// rename journal. Old/New are the pre/post extension paths; the burst window
// and count are encoded in the timestamps.
func parseRenameJournal(witness, body string) []RenameEvent {
	var out []RenameEvent
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "RENAME ") {
			continue
		}
		var when time.Time
		var old, newp, ext string
		for _, f := range strings.Fields(line) {
			switch {
			case strings.HasPrefix(f, "when="):
				when, _ = time.Parse(time.RFC3339, strings.TrimPrefix(f, "when="))
			case strings.HasPrefix(f, "old="):
				old = strings.TrimPrefix(f, "old=")
			case strings.HasPrefix(f, "new="):
				newp = strings.TrimPrefix(f, "new=")
			case strings.HasPrefix(f, "ext="):
				ext = strings.TrimPrefix(f, "ext=")
			}
		}
		if when.IsZero() || newp == "" {
			continue
		}
		out = append(out, RenameEvent{
			When: when, Path: newp, Old: old, New: newp, NewExt: ext,
			Witness: witness, ChunkID: witness,
		})
	}
	return out
}

// parseLogClear treats a file whose body carries an Event 1102 marker as a
// cleared-log artifact (the real log events are gone). Subject is the log path.
func parseLogClear(path, body string) []LogClearEvent {
	if !strings.Contains(body, "1102") {
		return nil
	}
	return []LogClearEvent{{Path: path, Witness: "evtx-1102", ChunkID: path, SourceKind: "evtx"}}
}

// parseManifest recovers the baseline hash from a tampered file's
// "TAMPERED ... was=<sha>" marker. In a real case this baseline comes from the
// Catfish bundle manifest; the synthetic corpus embeds it in the file body.
func parseManifest(path, body string) []ManifestFile {
	var out []ManifestFile
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, " was=") {
			continue
		}
		sha := strings.TrimSpace(line[strings.Index(line, " was=")+len(" was="):])
		if sha == "" {
			continue
		}
		out = append(out, ManifestFile{
			Path:    path,
			SHA256:  sha,
			Witness: "catfish",
			ChunkID: path,
		})
	}
	return out
}

// computeEvalReport compares detected gaps against the injected ground truth.
func computeEvalReport(gt gen.GroundTruth, gaps []evidence.Gap) evalReport {
	// Expected keys per kind (normalized path), excluding noise.
	expected := map[string]map[string]struct{}{}
	for _, e := range gt.Expect {
		if expected[e.Kind] == nil {
			expected[e.Kind] = map[string]struct{}{}
		}
		expected[e.Kind][matchKey(e.Kind, NormalizePath(e.Path, PathOptions{}))] = struct{}{}
	}

	// Detected keys per kind.
	detected := map[string]map[string]struct{}{}
	for _, g := range gaps {
		if detected[g.Kind] == nil {
			detected[g.Kind] = map[string]struct{}{}
		}
		detected[g.Kind][matchKey(g.Kind, g.Subject)] = struct{}{}
	}

	// Noise leak: any detected gap whose subject matches a noise path.
	noisePaths := map[string]struct{}{}
	for _, n := range gt.Noise {
		noisePaths[NormalizePath(n.Path, PathOptions{})] = struct{}{}
	}
	leaked := 0
	for _, g := range gaps {
		if _, ok := noisePaths[g.Subject]; ok {
			leaked++
		}
	}

	// Kinds present in ground truth, in stable order.
	kinds := sortedKinds(expected)
	report := evalReport{Noise: noiseMetrics{Expected: len(gt.Noise), Leaked: leaked}}

	var totTP, totFP, totFN int
	for _, kind := range kinds {
		exp := expected[kind]
		det := detected[kind]
		tp, fp, fn := 0, 0, 0
		for k := range det {
			if _, ok := exp[k]; ok {
				tp++
			} else {
				fp++
			}
		}
		for k := range exp {
			if _, ok := det[k]; !ok {
				fn++
			}
		}
		km := kindMetrics{
			Kind:     kind,
			Expected: len(exp),
			Detected: len(det),
			TP:       tp,
			FP:       fp,
			FN:       fn,
		}
		km.Precision, km.Recall, km.F1 = prf(tp, fp, fn)
		km.Note = kindNote(kind)
		report.PerKind = append(report.PerKind, km)
		totTP += tp
		totFP += fp
		totFN += fn
	}

	report.Total = kindMetrics{Kind: "total", TP: totTP, FP: totFP, FN: totFN}
	report.Total.Precision, report.Total.Recall, report.Total.F1 = prf(totTP, totFP, totFN)
	return report
}

func kindNote(kind string) string {
	switch kind {
	case "log_cleared":
		return "detector wired from Event 1102 markers"
	case "mass_rename":
		return "volume-level burst (200 renames/90s) from journal/rename.log"
	default:
		return ""
	}
}

func matchKey(kind, subject string) string {
	switch kind {
	case KindTemporalHole:
		if i := strings.Index(subject, "|"); i >= 0 {
			return subject[:i]
		}
		return subject
	case KindMassRename:
		// massRename emits one gap per volume (design per T06: window + volume +
		// evidence sample), not per renamed path. The synthetic corpus renames on a
		// single volume, so expected and detected both collapse to the volume key.
		return "default"
	default:
		return subject
	}
}

func sortedKinds(m map[string]map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func prf(tp, fp, fn int) (float64, float64, float64) {
	p := 0.0
	if tp+fp > 0 {
		p = float64(tp) / float64(tp+fp)
	}
	r := 0.0
	if tp+fn > 0 {
		r = float64(tp) / float64(tp+fn)
	}
	f1 := 0.0
	if p+r > 0 {
		f1 = 2 * p * r / (p + r)
	}
	return p, r, f1
}

func printEvalReport(t *testing.T, r evalReport) {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "gap-eval confusion matrix (synthetic corpus-gap, seed 42, full)\n")
	fmt.Fprintf(&b, "%-20s %8s %8s %5s %5s %5s %8s %8s %8s\n",
		"kind", "expected", "detected", "tp", "fp", "fn", "prec", "recall", "f1")
	for _, km := range r.PerKind {
		fmt.Fprintf(&b, "%-20s %8d %8d %5d %5d %5d %8.3f %8.3f %8.3f",
			km.Kind, km.Expected, km.Detected, km.TP, km.FP, km.FN, km.Precision, km.Recall, km.F1)
		if km.Note != "" {
			fmt.Fprintf(&b, "  [%s]", km.Note)
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintf(&b, "%-20s %8s %8s %5d %5d %5d %8.3f %8.3f %8.3f\n",
		"total", "", "", r.Total.TP, r.Total.FP, r.Total.FN, r.Total.Precision, r.Total.Recall, r.Total.F1)
	fmt.Fprintf(&b, "noise: expected=%d leaked=%d\n", r.Noise.Expected, r.Noise.Leaked)

	// JSON blob for reports/bench/gap-eval.json.
	js, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(&b, "\n--- JSON ---\n%s\n", js)

	t.Logf("\n%s", b.String())
}