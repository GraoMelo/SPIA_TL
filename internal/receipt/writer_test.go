package receipt

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/workspace"
)

func testLayout(t *testing.T) workspace.Layout {
	t.Helper()
	layout, err := workspace.Create(filepath.Join(t.TempDir(), "operation"), workspace.Metadata{OperationID: "op-1", JobID: "job-1"})
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func TestWriterFragmentsAndResumes(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 2
	opts := Options{JobID: "job-1", OperationID: "op-1", Stage: "events"}
	w, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := w.Write(map[string]int{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := len(w.Receipts()); got != 3 {
		t.Fatalf("got %d receipts, want 3", got)
	}

	resumed, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(resumed.Receipts()) != 3 {
		t.Fatal("committed fragments were not recovered")
	}
	for i := 0; i < 6; i++ {
		if err := resumed.Write(map[string]int{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	if err := resumed.Close(); err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(resumed.Receipts()[3].OutputPath); got[:11] != "part-000003" {
		t.Fatalf("resume wrote unexpected fragment %q", got)
	}
}

func TestWriterRejectsDivergentPrefixWithoutChangingOutput(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 1
	opts := Options{JobID: "job-1", OperationID: "op-1", Stage: "events"}
	w, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(layout.Root, filepath.FromSlash(w.Receipts()[0].OutputPath))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	resumed, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := resumed.Write(map[string]int{"n": 2}); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("divergence error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("divergent resume modified committed output")
	}
}

func TestStageMarkerVerifiesReceiptHashAndCount(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 1
	opts := Options{JobID: "job-1", OperationID: "op-1", Stage: "events"}
	w, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	marker, err := CommitStage(layout, "events", "input-hash", w.Receipts(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if marker.RecordsWritten != 1 || marker.InputHash != "input-hash" || marker.OutputHash == "" {
		t.Fatalf("invalid marker: %+v", marker)
	}
	if _, err := ReadStage(layout, "events", "different-input"); !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("input divergence = %v", err)
	}
}

func TestWriterResumesValidTemporaryPrefix(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 3
	dir := filepath.Join(layout.Data, "events")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "part-000000.tmp")
	if err := os.WriteFile(tmp, []byte("{\"n\":0}\n{\"n\":1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := NewWriter(layout, cfg, Options{JobID: "job-1", OperationID: "op-1", Stage: "events"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := w.Write(map[string]int{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if len(w.Receipts()) != 2 {
		t.Fatalf("receipts=%d", len(w.Receipts()))
	}
	lines, err := readJSONLLines(filepath.Join(layout.Root, filepath.FromSlash(w.Receipts()[0].OutputPath)))
	if err != nil || len(lines) != 3 {
		t.Fatalf("first resumed fragment lines=%d err=%v", len(lines), err)
	}
}

func TestRecoveryDryRunIncompleteTemporaryAndCorruption(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 1
	w, err := NewWriter(layout, cfg, Options{JobID: "job-1", OperationID: "op-1", Stage: "events"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	incomplete := filepath.Join(layout.Data, "events", "interrupted.tmp")
	if err := os.WriteFile(incomplete, []byte("{\"n\":"), 0o600); err != nil {
		t.Fatal(err)
	}
	complete := filepath.Join(layout.Data, "events", "complete.tmp")
	if err := os.WriteFile(complete, []byte("{\"n\":2}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := Recover(layout, RecoveryOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !hasIssue(report, "incomplete_temporary", "would_remove") {
		t.Fatalf("dry-run report did not plan incomplete tmp removal: %+v", report)
	}
	if _, err := os.Stat(incomplete); err != nil {
		t.Fatal("dry-run changed the temporary file")
	}
	if _, err := Recover(layout, RecoveryOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(incomplete); !os.IsNotExist(err) {
		t.Fatal("incomplete temporary file was not removed")
	}
	if _, err := os.Stat(complete); err != nil {
		t.Fatal("valid temporary output must be preserved")
	}

	output := filepath.Join(layout.Root, filepath.FromSlash(w.Receipts()[0].OutputPath))
	if err := os.WriteFile(output, []byte("corrupt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err = Recover(layout, RecoveryOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !hasIssue(report, "hash_mismatch", "quarantine") {
		data, _ := json.Marshal(report)
		t.Fatalf("corruption not reported: %s", data)
	}
	if _, err := os.Stat(output); err != nil {
		t.Fatal("recovery deleted corrupted output instead of preserving it")
	}
}

func hasIssue(report RecoveryReport, kind, action string) bool {
	for _, issue := range report.Issues {
		if issue.Kind == kind && issue.Action == action {
			return true
		}
	}
	return false
}
