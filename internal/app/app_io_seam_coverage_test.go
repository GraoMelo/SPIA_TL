package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
)

func TestIOSeamsCoverHelperFailures(t *testing.T) {
	originalCopy := copyFile
	copyFile = func(io.Writer, io.Reader) (int64, error) { return 0, errors.New("copy") }
	t.Cleanup(func() { copyFile = originalCopy })
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := hashFile(path); err == nil {
		t.Fatal("expected copy failure")
	}

	originalGlob := globFiles
	globFiles = func(string) ([]string, error) { return nil, errors.New("glob") }
	t.Cleanup(func() { globFiles = originalGlob })
	if _, err := LoadRecords[domain.EventRecord](t.TempDir(), "events"); err == nil {
		t.Fatal("expected glob failure")
	}
	if _, err := SearchEvents(t.TempDir(), "query"); err == nil {
		t.Fatal("expected search load failure")
	}

	originalReadDir := readDirectory
	readDirectory = func(string) ([]os.DirEntry, error) { return nil, errors.New("read directory") }
	t.Cleanup(func() { readDirectory = originalReadDir })
	if _, _, err := findExportReceipt(appLayout(t), "stage", "input"); err == nil {
		t.Fatal("expected directory failure")
	}

	originalTemp := makeTemporaryDir
	makeTemporaryDir = func(string, string) (string, error) { return "", errors.New("temporary") }
	t.Cleanup(func() { makeTemporaryDir = originalTemp })
	if _, err := resumableExport(context.Background(), appLayout(t), workspace.Metadata{}, "input", exportData(), nil); err == nil {
		t.Fatal("expected temporary directory failure")
	}
}

func TestOpenFileSeamHelperFailures(t *testing.T) {
	original := openFile
	openFile = func(string) (*os.File, error) { return nil, errors.New("open") }
	t.Cleanup(func() { openFile = original })
	if err := persistValidation("ignored", bundle.Result{}); err == nil {
		t.Fatal("expected validation open failure")
	}
	if _, err := LoadRecords[domain.EventRecord](t.TempDir(), "events"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "part-000000.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecords[domain.EventRecord](dir, "events"); err == nil {
		t.Fatal("expected open failure")
	}
}

func exportData() export.Dataset { return export.Dataset{} }

func TestAnalyzeIOSeamFailures(t *testing.T) {
	bundlePath := makeHammerBundle(t)
	options := func(root string) AnalyzeOptions {
		return AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default()}
	}
	t.Run("workspace reopen", func(t *testing.T) {
		original := openWorkspace
		calls := 0
		openWorkspace = func(root string) (workspace.Layout, workspace.Metadata, error) {
			calls++
			if calls == 2 {
				return workspace.Layout{}, workspace.Metadata{}, errors.New("reopen")
			}
			return original(root)
		}
		t.Cleanup(func() { openWorkspace = original })
		if _, err := Analyze(context.Background(), options(filepath.Join(t.TempDir(), "workspace"))); err == nil {
			t.Fatal("expected reopen failure")
		}
	})
	t.Run("directory", func(t *testing.T) {
		original := makeDirectory
		makeDirectory = func(string, os.FileMode) error { return errors.New("directory") }
		t.Cleanup(func() { makeDirectory = original })
		if _, err := Analyze(context.Background(), options(filepath.Join(t.TempDir(), "workspace"))); err == nil {
			t.Fatal("expected directory failure")
		}
	})
	t.Run("controller", func(t *testing.T) {
		original := openController
		openController = func(workspace.Layout, time.Duration) (*controller.Controller, error) {
			return nil, errors.New("controller")
		}
		t.Cleanup(func() { openController = original })
		if _, err := Analyze(context.Background(), options(filepath.Join(t.TempDir(), "workspace"))); err == nil {
			t.Fatal("expected controller failure")
		}
	})
	t.Run("stage read", func(t *testing.T) {
		original := readStage
		readStage = func(workspace.Layout, string, string) (receipt.StageMarker, error) {
			return receipt.StageMarker{}, errors.New("stage")
		}
		t.Cleanup(func() { readStage = original })
		if _, err := Analyze(context.Background(), options(filepath.Join(t.TempDir(), "workspace"))); err == nil {
			t.Fatal("expected stage failure")
		}
	})
}
