package receipt

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
)

// --- marker.go ReadReceipt branch coverage ---

func TestReadReceiptSchemaVersionMismatch(t *testing.T) {
	layout := testLayoutForEdge(t)
	outputPath := "data/test/part-000000.jsonl"
	fullPath := filepath.Join(layout.Root, filepath.FromSlash(outputPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, err := fileSHA256(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	record := domain.ReceiptRecord{
		ReceiptID: "R-SCHEMA", Stage: "test", OutputPath: outputPath,
		OutputHash: hash, RecordsWritten: 1,
		SchemaVersion: "wrong-version",
	}
	if err := writeReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	_, err = ReadReceipt(layout, "R-SCHEMA")
	if !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("expected ErrDivergentOutput, got %v", err)
	}
}

func TestReadReceiptReceiptIDMismatch(t *testing.T) {
	layout := testLayoutForEdge(t)
	record := domain.ReceiptRecord{
		ReceiptID: "R-ACTUAL", Stage: "test",
		OutputPath: "data/test/part-000000.jsonl",
		OutputHash: "abc", RecordsWritten: 1,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}
	if err := writeReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(
		filepath.Join(layout.Receipts, "R-ACTUAL.json"),
		filepath.Join(layout.Receipts, "R-REQUESTED.json"),
	); err != nil {
		t.Fatal(err)
	}
	_, err := ReadReceipt(layout, "R-REQUESTED")
	if !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("expected ErrDivergentOutput, got %v", err)
	}
}

func TestReadReceiptEmptyOutputPath(t *testing.T) {
	layout := testLayoutForEdge(t)
	record := domain.ReceiptRecord{
		ReceiptID: "R-EMPTY", Stage: "test", OutputPath: "",
		OutputHash: "abc", RecordsWritten: 1,
		SchemaVersion: domain.ReceiptSchemaVersion,
	}
	if err := writeReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	_, err := ReadReceipt(layout, "R-EMPTY")
	if !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("expected ErrDivergentOutput, got %v", err)
	}
}

func TestReadReceiptHashMismatch(t *testing.T) {
	layout := testLayoutForEdge(t)
	outputPath := "data/test/part-000000.jsonl"
	fullPath := filepath.Join(layout.Root, filepath.FromSlash(outputPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte("actual content"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := domain.ReceiptRecord{
		ReceiptID: "R-HASH", Stage: "test", OutputPath: outputPath,
		OutputHash:     "0000000000000000000000000000000000000000000000000000000000000000",
		RecordsWritten: 1,
		SchemaVersion:  domain.ReceiptSchemaVersion,
	}
	if err := writeReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	_, err := ReadReceipt(layout, "R-HASH")
	if !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("expected ErrDivergentOutput, got %v", err)
	}
}

// --- writer.go NewWriter validation ---

func TestNewWriterValidation(t *testing.T) {
	layout := testLayout(t)
	baseCfg := config.Config{JSONLFragmentRecords: 100}

	t.Run("empty job id", func(t *testing.T) {
		_, err := NewWriter(layout, baseCfg, Options{JobID: "", OperationID: "o", Stage: "test"})
		if err == nil {
			t.Fatal("expected error for empty JobID")
		}
	})

	t.Run("empty operation id", func(t *testing.T) {
		_, err := NewWriter(layout, baseCfg, Options{JobID: "j", OperationID: "", Stage: "test"})
		if err == nil {
			t.Fatal("expected error for empty OperationID")
		}
	})

	t.Run("empty stage", func(t *testing.T) {
		_, err := NewWriter(layout, baseCfg, Options{JobID: "j", OperationID: "o", Stage: ""})
		if err == nil {
			t.Fatal("expected error for empty Stage")
		}
	})

	t.Run("stage with slash", func(t *testing.T) {
		_, err := NewWriter(layout, baseCfg, Options{JobID: "j", OperationID: "o", Stage: "a/b"})
		if err == nil {
			t.Fatal("expected error for Stage with '/'")
		}
	})

	t.Run("JSONLFragmentRecords zero", func(t *testing.T) {
		_, err := NewWriter(layout, config.Config{JSONLFragmentRecords: 0}, Options{JobID: "j", OperationID: "o", Stage: "test"})
		if err == nil {
			t.Fatal("expected error for zero JSONLFragmentRecords")
		}
	})

	t.Run("JSONLFragmentRecords negative", func(t *testing.T) {
		_, err := NewWriter(layout, config.Config{JSONLFragmentRecords: -1}, Options{JobID: "j", OperationID: "o", Stage: "test"})
		if err == nil {
			t.Fatal("expected error for negative JSONLFragmentRecords")
		}
	})
}

// --- writer.go Close divergence ---

func TestCloseDivergence(t *testing.T) {
	layout := testLayout(t)
	cfg := config.Default()
	cfg.JSONLFragmentRecords = 2
	opts := Options{JobID: "j-close", OperationID: "o-close", Stage: "closetest"}

	w, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write(map[string]int{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(map[string]int{"n": 2}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	w2, err := NewWriter(layout, cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	err = w2.Close()
	if !errors.Is(err, ErrDivergentOutput) {
		t.Fatalf("expected ErrDivergentOutput, got %v", err)
	}
}

// --- writer.go containsPath ---

func TestContainsPath(t *testing.T) {
	paths := []string{"alpha", "beta", "gamma"}
	if !containsPath(paths, "alpha") {
		t.Fatal("containsPath should find 'alpha'")
	}
	if containsPath(paths, "delta") {
		t.Fatal("containsPath should not find 'delta'")
	}
	if containsPath(nil, "anything") {
		t.Fatal("containsPath on nil should be false")
	}
	if containsPath([]string{}, "x") {
		t.Fatal("containsPath on empty slice should be false")
	}
}

// --- recovery.go Recover walk error ---

func TestRecoverWithMissingDirectories(t *testing.T) {
	layout := testLayout(t)
	if err := os.RemoveAll(layout.Receipts); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(layout.Data); err != nil {
		t.Fatal(err)
	}
	report, err := Recover(layout, RecoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.ReceiptsVerified != 0 || report.OutputsVerified != 0 {
		t.Fatal("expected empty report for missing directories")
	}
}

// --- recovery.go validJSONL empty file ---

func TestValidJSONLEmptyFile(t *testing.T) {
	layout := testLayout(t)
	emptyFile := filepath.Join(layout.Data, "empty.jsonl")
	if err := os.WriteFile(emptyFile, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	valid, detail := validJSONL(emptyFile)
	if valid {
		t.Fatal("expected invalid for empty file")
	}
	if detail != "empty temporary file" {
		t.Fatalf("expected 'empty temporary file', got %q", detail)
	}
}
