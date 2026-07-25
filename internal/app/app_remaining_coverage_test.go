package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
)

func TestAnalyzeDefaultConfigAndEarlyBoundaryFailures(t *testing.T) {
	bundlePath := makeHammerBundle(t)
	if _, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: filepath.Join(t.TempDir(), "workspace")}); err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: filepath.Join(t.TempDir(), "missing"), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace")}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing bundle error = %v", err)
	}
	root := filepath.Join(t.TempDir(), "workspace-file")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default()}); err == nil {
		t.Fatal("expected workspace creation failure")
	}
}

func TestAppHelperRemainingErrorPaths(t *testing.T) {
	layout := appLayout(t)
	if err := os.RemoveAll(layout.Receipts); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Receipts, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := persistReceipt(layout, domain.ReceiptRecord{ReceiptID: "receipt", OutputPath: "output"}); err == nil {
		t.Fatal("expected receipt directory error")
	}

	if _, err := SearchEvents(filepath.Join(t.TempDir(), "missing"), "query"); err != nil {
		t.Fatal(err)
	}
}
