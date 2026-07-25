package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
)

func TestHelperDeterministicErrorPaths(t *testing.T) {
	layout := appLayout(t)
	metadata := workspace.Metadata{OperationID: "op", JobID: "job"}
	if _, _, err := ensureRecords[domain.EventRecord](layout, config.Config{}, metadata, "host", "bad", "input", []domain.EventRecord{{}}, nil); err == nil {
		t.Fatal("expected writer error")
	}

	stage := filepath.Join(layout.Root, "data", "broken")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "part-000000.jsonl"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadMarkedRecords[domain.EventRecord](layout, receipt.StageMarker{Stage: "broken"}); err == nil {
		t.Fatal("expected marked record decode error")
	}

	if err := os.RemoveAll(layout.Receipts); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Receipts, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := persistReceipt(layout, domain.ReceiptRecord{ReceiptID: "receipt", OutputPath: "output"}); err == nil {
		t.Fatalf("receipt read error = %v", err)
	}
}
