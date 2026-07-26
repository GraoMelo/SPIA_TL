package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/correlation"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/normalize"
	"github.com/armorking/sepia/internal/parser"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
)

type failingParser struct{ err error }

func (f failingParser) ID() string                                                      { return "failing" }
func (f failingParser) Parse(context.Context, io.Reader, string, parser.EmitFunc) error { return f.err }

func TestAnalyzeBoundarySeams(t *testing.T) {
	t.Run("cancel after validation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		original := validateBundle
		validateBundle = func(ctx context.Context, path, hash, sidecar, trust string, cfg config.Config) (bundle.Result, error) {
			result, err := original(ctx, path, hash, sidecar, trust, cfg)
			cancel()
			return result, err
		}
		t.Cleanup(func() { validateBundle = original })
		if _, err := Analyze(ctx, AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()}); !errors.Is(err, context.Canceled) {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("validation", func(t *testing.T) {
		original := validateBundle
		validateBundle = func(context.Context, string, string, string, string, config.Config) (bundle.Result, error) {
			return bundle.Result{}, errors.New("validation")
		}
		t.Cleanup(func() { validateBundle = original })
		if _, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: "bundle", WorkspaceRoot: filepath.Join(t.TempDir(), "workspace")}); err == nil {
			t.Fatal("expected validation error")
		}
	})
	t.Run("close", func(t *testing.T) {
		original := closeController
		closeController = func(ctrl *controller.Controller) error {
			_ = original(ctrl)
			return errors.New("close")
		}
		t.Cleanup(func() { closeController = original })
		if _, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()}); err == nil {
			t.Fatal("expected close error")
		}
	})
	t.Run("resume continue", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "workspace")
		bundlePath := makeHammerBundle(t)
		_, _ = Analyze(context.Background(), AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default(), Fault: func(point string, _ int) error {
			if point == "after_inventory" {
				return errors.New("pause")
			}
			return nil
		}})
		original := continueController
		continueController = func(*controller.Controller, string) error { return errors.New("continue") }
		t.Cleanup(func() { continueController = original })
		if _, err := Analyze(context.Background(), AnalyzeOptions{WorkspaceRoot: root}); err == nil {
			t.Fatal("expected continue error")
		}
	})
	t.Run("inventory and materialization", func(t *testing.T) {
		originalValidate, originalMaterialize := validateBundle, materializeBundle
		validation := bundle.Result{SHA256: strings.Repeat("a", 64), ManifestInfo: bundle.ManifestSummary{ToolName: "archive"}, Inventory: []domain.ArtifactRecord{{ArtifactID: "artifact", Status: "collected", TargetPath: "/var/log/syslog"}}}
		validateBundle = func(context.Context, string, string, string, string, config.Config) (bundle.Result, error) {
			return validation, nil
		}
		materializeBundle = func(context.Context, string, string, string, config.Config, []domain.ArtifactRecord) (map[string]string, error) {
			return nil, errors.New("materialize")
		}
		t.Cleanup(func() { validateBundle, materializeBundle = originalValidate, originalMaterialize })
		if _, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: "bundle", WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()}); err == nil {
			t.Fatal("expected materialization error")
		}
	})
}

func TestHelperSeamFailures(t *testing.T) {
	layout := appLayout(t)
	metadata := workspace.Metadata{OperationID: "op", JobID: "job"}
	t.Run("receipt read", func(t *testing.T) {
		original := readReceipt
		readReceipt = func(workspace.Layout, string) (domain.ReceiptRecord, error) {
			return domain.ReceiptRecord{}, errors.New("receipt")
		}
		t.Cleanup(func() { readReceipt = original })
		if err := persistReceipt(layout, domain.ReceiptRecord{ReceiptID: "id", OutputPath: "output"}); err == nil {
			t.Fatal("expected receipt read error")
		}
		if _, err := exportResultFromMarker(layout, receipt.StageMarker{ReceiptIDs: []string{"id"}}); err == nil {
			t.Fatal("expected export receipt read error")
		}
	})
	t.Run("json write", func(t *testing.T) {
		original := writeJSONAtomic
		writeJSONAtomic = func(string, any, os.FileMode) error { return errors.New("write") }
		t.Cleanup(func() { writeJSONAtomic = original })
		if err := persistReceipt(layout, domain.ReceiptRecord{ReceiptID: "new", OutputPath: "output"}); err == nil {
			t.Fatal("expected receipt write error")
		}
		if err := persistValidation(filepath.Join(t.TempDir(), "validation.json"), bundle.Result{}); err == nil {
			t.Fatal("expected validation write error")
		}
	})
	t.Run("record writer", func(t *testing.T) {
		originalNew, originalWrite, originalClose := newRecordWriter, writeRecord, closeRecordWriter
		newRecordWriter = func(workspace.Layout, config.Config, receipt.Options) (*receipt.Writer, error) {
			return nil, errors.New("new")
		}
		t.Cleanup(func() { newRecordWriter, writeRecord, closeRecordWriter = originalNew, originalWrite, originalClose })
		if _, err := writeRecords(layout, config.Default(), metadata, "host", "stage", []string{"value"}); err == nil {
			t.Fatal("expected new writer error")
		}
		newRecordWriter = originalNew
		writeRecord = func(*receipt.Writer, any) error { return errors.New("write") }
		if _, err := writeRecords(layout, config.Default(), metadata, "host", "write-stage", []string{"value"}); err == nil {
			t.Fatal("expected record write error")
		}
		writeRecord = originalWrite
		closeRecordWriter = func(*receipt.Writer) error { return errors.New("close") }
		if _, err := writeRecords(layout, config.Default(), metadata, "host", "close-stage", []string{}); err == nil {
			t.Fatal("expected writer close error")
		}
	})
	t.Run("commit", func(t *testing.T) {
		original := commitStage
		commitStage = func(workspace.Layout, string, string, []domain.ReceiptRecord, []string) (receipt.StageMarker, error) {
			return receipt.StageMarker{}, errors.New("commit")
		}
		t.Cleanup(func() { commitStage = original })
		if _, _, err := ensureRecords(layout, config.Default(), metadata, "host", "commit-stage", "input", []string{}, nil); err == nil {
			t.Fatal("expected commit error")
		}
	})
	t.Run("export write and relative path", func(t *testing.T) {
		if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
			t.Fatal(err)
		}
		originalWrite, originalRel := writeExports, relativePath
		writeExports = func(export.Config, export.Dataset) (export.Result, error) {
			return export.Result{}, errors.New("export")
		}
		t.Cleanup(func() { writeExports, relativePath = originalWrite, originalRel })
		if _, err := resumableExport(context.Background(), layout, metadata, "export-error", export.Dataset{}, nil); err == nil {
			t.Fatal("expected export write error")
		}
		writeExports = originalWrite
		relativePath = func(string, string) (string, error) { return "", errors.New("relative") }
		if _, err := resumableExport(context.Background(), layout, metadata, "relative-error", export.Dataset{}, nil); err == nil {
			t.Fatal("expected relative path error")
		}
	})
}

func TestFindExportReceiptSkipsDirectoriesAndFindsRecord(t *testing.T) {
	layout := appLayout(t)
	if err := os.Mkdir(filepath.Join(layout.Receipts, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(layout.Root, "output")
	if err := os.WriteFile(output, []byte("output"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "receipt", Stage: "stage", InputHash: "input", OutputPath: "output", OutputHash: mustAppHash(t, output)}
	if err := persistReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	found, ok, err := findExportReceipt(layout, "stage", "input")
	if err != nil || !ok || found.ReceiptID != record.ReceiptID {
		t.Fatalf("found=%+v ok=%v err=%v", found, ok, err)
	}
}

func TestHashFileAndLoadRecordsAdditionalFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	original := openFile
	openFile = func(string) (*os.File, error) { return nil, errors.New("open") }
	t.Cleanup(func() { openFile = original })
	if _, err := hashFile(path); err == nil {
		t.Fatal("expected open error")
	}
}

func TestAnalyzePipelineSeamFailures(t *testing.T) {
	run := func(t *testing.T) error {
		t.Helper()
		_, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()})
		return err
	}
	t.Run("parser coverage warning", func(t *testing.T) {
		original := parserForID
		parserForID = func(string) parser.Parser {
			return failingParser{err: &parser.CoverageError{Err: errors.New("coverage")}}
		}
		t.Cleanup(func() { parserForID = original })
		if err := run(t); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("parser warning", func(t *testing.T) {
		original := parserForID
		parserForID = func(string) parser.Parser { return failingParser{err: errors.New("parse")} }
		t.Cleanup(func() { parserForID = original })
		if err := run(t); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("normalization", func(t *testing.T) {
		original := normalizeEvent
		normalizeEvent = func(context.Context, normalize.Context, parser.RawEvent) (domain.EventRecord, error) {
			return domain.EventRecord{}, errors.New("normalize")
		}
		t.Cleanup(func() { normalizeEvent = original })
		if err := run(t); err == nil {
			t.Fatal("expected normalization error")
		}
	})
	t.Run("rules", func(t *testing.T) {
		original := evaluateRules
		evaluateRules = func(context.Context, []domain.EventRecord) ([]domain.FilterDecision, error) {
			return nil, errors.New("rules")
		}
		t.Cleanup(func() { evaluateRules = original })
		if err := run(t); err == nil {
			t.Fatal("expected rules error")
		}
	})
	t.Run("correlation", func(t *testing.T) {
		original := correlateEpisodes
		correlateEpisodes = func(context.Context, []domain.EventRecord, []domain.FilterDecision, correlation.Options) ([]domain.EpisodeRecord, error) {
			return nil, errors.New("correlation")
		}
		t.Cleanup(func() { correlateEpisodes = original })
		if err := run(t); err == nil {
			t.Fatal("expected correlation error")
		}
	})
	t.Run("insights", func(t *testing.T) {
		original := buildInsights
		buildInsights = func(context.Context, []domain.EpisodeRecord, time.Time) ([]domain.InsightRecord, error) {
			return nil, errors.New("insights")
		}
		t.Cleanup(func() { buildInsights = original })
		if err := run(t); err == nil {
			t.Fatal("expected insight error")
		}
	})
	t.Run("stage marker errors", func(t *testing.T) {
		for _, stage := range []string{"events", "decisions", "episodes", "insights"} {
			t.Run(stage, func(t *testing.T) {
				original := readStage
				readStage = func(layout workspace.Layout, requested, input string) (receipt.StageMarker, error) {
					if requested == stage {
						return receipt.StageMarker{}, errors.New("marker")
					}
					return original(layout, requested, input)
				}
				t.Cleanup(func() { readStage = original })
				if err := run(t); err == nil {
					t.Fatal("expected marker error")
				}
			})
		}
	})
}
