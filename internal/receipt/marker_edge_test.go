package receipt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/fsutil"
	"github.com/armorking/sepia/internal/workspace"
)

func testLayoutForEdge(t *testing.T) workspace.Layout {
	t.Helper()
	layout, err := workspace.Create(filepath.Join(t.TempDir(), "operation"), workspace.Metadata{OperationID: "op-edge", JobID: "job-edge"})
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func TestCommitStageRejectsDivergentExisting(t *testing.T) {
	layout := testLayoutForEdge(t)
	os.MkdirAll(filepath.Join(layout.Root, "data", "parsing"), 0o700)
	outputPath := "data/parsing/part-000000.jsonl"
	fullPath := filepath.Join(layout.Root, filepath.FromSlash(outputPath))
	if err := os.WriteFile(fullPath, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, _ := fileSHA256(fullPath)
	records := []domain.ReceiptRecord{{
		ReceiptID: "R-001", Stage: "parsing", OutputPath: outputPath,
		OutputHash: hash, RecordsWritten: 10,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}}
	if err := writeReceipt(layout, records[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitStage(layout, "parsing", "input1", records, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitStage(layout, "parsing", "input2", records, nil); err == nil {
		t.Fatal("expected error for different input hash on existing stage")
	}
}

func TestCommitStageReusesSameStage(t *testing.T) {
	layout := testLayoutForEdge(t)
	os.MkdirAll(filepath.Join(layout.Root, "data", "parsing"), 0o700)
	outputPath := "data/parsing/part-000000.jsonl"
	fullPath := filepath.Join(layout.Root, filepath.FromSlash(outputPath))
	if err := os.WriteFile(fullPath, []byte("same content"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, _ := fileSHA256(fullPath)
	records := []domain.ReceiptRecord{{
		ReceiptID: "R-001", Stage: "parsing", OutputPath: outputPath,
		OutputHash: hash, RecordsWritten: 10,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}}
	if err := writeReceipt(layout, records[0]); err != nil {
		t.Fatal(err)
	}
	first, err := CommitStage(layout, "parsing", "input1", records, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CommitStage(layout, "parsing", "input1", records, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.OutputHash != second.OutputHash {
		t.Fatal("reused marker should match")
	}
}

func TestReadStageErrorForMissingMarker(t *testing.T) {
	layout := testLayoutForEdge(t)
	if _, err := ReadStage(layout, "nonexistent", "hash"); !os.IsNotExist(err) {
		t.Fatalf("expected not exist error, got %v", err)
	}
}

func TestReadStageInvalidInputHash(t *testing.T) {
	layout := testLayoutForEdge(t)
	records := []domain.ReceiptRecord{{
		ReceiptID: "R-001", Stage: "parsing", OutputPath: "data/parsing/part-000000.jsonl",
		OutputHash: "abc", RecordsWritten: 10,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}}
	if err := writeReceipt(layout, records[0]); err != nil {
		t.Fatal(err)
	}
	CommitStage(layout, "parsing", "input1", records, nil)
	if _, err := ReadStage(layout, "parsing", "wrongInput"); err == nil {
		t.Fatal("expected divergent error for wrong input hash")
	}
}

func TestMarkerPathFormat(t *testing.T) {
	layout := workspace.Paths("/root")
	path := MarkerPath(layout, "parsing")
	expected := filepath.FromSlash("/root/state/stages/parsing.json")
	if path != expected {
		t.Fatalf("unexpected marker path: %s, want %s", path, expected)
	}
}

func TestReadReceiptVerifiesOutputHash(t *testing.T) {
	layout := testLayoutForEdge(t)
	os.MkdirAll(filepath.Join(layout.Root, "data", "parsing"), 0o700)
	outputPath := "data/parsing/part-000000.jsonl"
	fullPath := filepath.Join(layout.Root, filepath.FromSlash(outputPath))
	if err := os.WriteFile(fullPath, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, _ := fileSHA256(fullPath)
	record := domain.ReceiptRecord{
		ReceiptID: "R-001", Stage: "parsing", OutputPath: outputPath,
		OutputHash: hash, RecordsWritten: 1,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}
	if err := writeReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	loaded, err := ReadReceipt(layout, "R-001")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ReceiptID != "R-001" {
		t.Fatalf("expected R-001, got %s", loaded.ReceiptID)
	}
}

func TestReadReceiptRejectsUnsafePath(t *testing.T) {
	layout := testLayoutForEdge(t)
	record := domain.ReceiptRecord{
		ReceiptID: "R-UNSAFE", Stage: "parsing", OutputPath: "../../etc/passwd",
		OutputHash: "abc", RecordsWritten: 1,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}
	if err := writeReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReceipt(layout, "R-UNSAFE"); err == nil {
		t.Fatal("expected unsafe path error")
	}
}

func TestMarkerForAggregatesHash(t *testing.T) {
	records := []domain.ReceiptRecord{
		{ReceiptID: "R-001", OutputPath: "data/parsing/part-000000.jsonl", OutputHash: "aaa", RecordsWritten: 10},
		{ReceiptID: "R-002", OutputPath: "data/parsing/part-000001.jsonl", OutputHash: "bbb", RecordsWritten: 20},
	}
	marker := markerFor("parsing", "input1", records)
	if marker.RecordsWritten != 30 {
		t.Fatalf("expected 30, got %d", marker.RecordsWritten)
	}
	if len(marker.ReceiptIDs) != 2 {
		t.Fatalf("expected 2 IDs, got %d", len(marker.ReceiptIDs))
	}
	if marker.OutputHash == "" {
		t.Fatal("output hash must not be empty")
	}
	if marker.SchemaVersion != StageMarkerSchemaVersion {
		t.Fatalf("expected %s, got %s", StageMarkerSchemaVersion, marker.SchemaVersion)
	}
}

func writeReceipt(layout workspace.Layout, record domain.ReceiptRecord) error {
	return fsutil.WriteJSONAtomic(filepath.Join(layout.Receipts, record.ReceiptID+".json"), record, 0o600)
}
