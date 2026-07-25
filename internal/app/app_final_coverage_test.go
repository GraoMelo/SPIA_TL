package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/encoder"
	"github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/parser"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
	"github.com/armorking/sepia/internal/yara"
)

func TestAnalyzeFinalFailureBoundaries(t *testing.T) {
	run := func(t *testing.T, options AnalyzeOptions) error {
		t.Helper()
		_, err := Analyze(context.Background(), options)
		return err
	}
	options := func(t *testing.T) AnalyzeOptions {
		return AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()}
	}
	t.Run("validation and inventory persistence", func(t *testing.T) {
		for _, test := range []struct {
			name string
			set  func()
		}{
			{"validation", func() {
				writeJSONAtomic = func(string, any, os.FileMode) error { return errors.New("validation write") }
			}},
			{"inventory", func() {
				newRecordWriter = func(workspace.Layout, config.Config, receipt.Options) (*receipt.Writer, error) {
					return nil, errors.New("inventory write")
				}
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				oldJSON, oldWriter := writeJSONAtomic, newRecordWriter
				t.Cleanup(func() { writeJSONAtomic, newRecordWriter = oldJSON, oldWriter })
				test.set()
				if err := run(t, options(t)); err == nil {
					t.Fatal("expected error")
				}
			})
		}
	})
	t.Run("parse loop boundaries", func(t *testing.T) {
		for _, test := range []struct {
			name string
			set  func(t *testing.T)
		}{
			{"marked events load", func(t *testing.T) {
				old := readStage
				readStage = func(l workspace.Layout, stage, input string) (receipt.StageMarker, error) {
					if stage == "events" {
						return receipt.StageMarker{Stage: stage, RecordsWritten: 1}, nil
					}
					return old(l, stage, input)
				}
				t.Cleanup(func() { readStage = old })
			}},
			{"parse fault", func(t *testing.T) {}},
			{"metadata", func(t *testing.T) {
				old := parseMetadata
				parseMetadata = func(_ context.Context, _ domain.ArtifactRecord, emit parser.EmitFunc) error {
					return emit(parser.RawEvent{})
				}
				t.Cleanup(func() { parseMetadata = old })
				oldValidate := validateBundle
				validateBundle = func(ctx context.Context, p, h, s, tr string, c config.Config) (bundle.Result, error) {
					r, err := oldValidate(ctx, p, h, s, tr, c)
					r.Inventory[0].Metadata = map[string]any{"metadata": true}
					return r, err
				}
				t.Cleanup(func() { validateBundle = oldValidate })
			}},
			{"nil parser", func(t *testing.T) {
				old := parserForID
				parserForID = func(string) parser.Parser { return nil }
				t.Cleanup(func() { parserForID = old })
			}},
			{"open parser input", func(t *testing.T) {
				old := openFile
				openFile = func(path string) (*os.File, error) {
					if strings.HasSuffix(path, "syslog") {
						return nil, errors.New("open parser input")
					}
					return old(path)
				}
				t.Cleanup(func() { openFile = old })
			}},
			{"event write", func(t *testing.T) {
				old := newRecordWriter
				newRecordWriter = func(l workspace.Layout, c config.Config, o receipt.Options) (*receipt.Writer, error) {
					if o.Stage == "events" {
						return nil, errors.New("event write")
					}
					return old(l, c, o)
				}
				t.Cleanup(func() { newRecordWriter = old })
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				test.set(t)
				o := options(t)
				if test.name == "parse fault" {
					o.Fault = func(point string, _ int) error {
						if point == "during_parse" {
							return errors.New("parse fault")
						}
						return nil
					}
				}
				err := run(t, o)
				if test.name != "metadata" && test.name != "nil parser" && err == nil {
					t.Fatal("expected error")
				}
				if (test.name == "metadata" || test.name == "nil parser") && err != nil {
					t.Fatal(err)
				}
			})
		}
	})
}

func TestResumableExportFinalFailures(t *testing.T) {
	newArtifact := func(t *testing.T, layout workspace.Layout, input string) export.Artifact {
		t.Helper()
		source := filepath.Join(layout.Root, "temp", "source-"+input)
		if err := os.WriteFile(source, []byte("source"), 0o600); err != nil {
			t.Fatal(err)
		}
		return export.Artifact{Path: source, SHA256: "expected", Receipt: domain.ReceiptRecord{ReceiptID: "receipt-" + input, Stage: "stage", InputHash: input, OutputHash: "expected"}}
	}
	run := func(t *testing.T, input string) error {
		t.Helper()
		layout := appLayout(t)
		if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := resumableExport(context.Background(), layout, workspace.Metadata{JobID: "job", OperationID: "op"}, input, export.Dataset{}, nil)
		return err
	}
	t.Run("stage and receipt failures", func(t *testing.T) {
		oldStage := readStage
		readStage = func(workspace.Layout, string, string) (receipt.StageMarker, error) {
			return receipt.StageMarker{}, errors.New("stage")
		}
		t.Cleanup(func() { readStage = oldStage })
		if err := run(t, "stage"); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("existing target divergence", func(t *testing.T) {
		layout := appLayout(t)
		if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
			t.Fatal(err)
		}
		a := newArtifact(t, layout, "diverge")
		if err := os.MkdirAll(filepath.Join(layout.Root, "exports"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(layout.Root, "exports", filepath.Base(a.Path)), []byte("different"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := writeExports
		oldRel := relativePath
		writeExports = func(export.Config, export.Dataset) (export.Result, error) {
			return export.Result{Artifacts: []export.Artifact{a}}, nil
		}
		relativePath = func(string, string) (string, error) { return "source-diverge", nil }
		t.Cleanup(func() { writeExports, relativePath = old, oldRel })
		if _, err := resumableExport(context.Background(), layout, workspace.Metadata{}, "diverge", export.Dataset{}, nil); !errors.Is(err, receipt.ErrDivergentOutput) {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("copy and receipt failures", func(t *testing.T) {
		for _, test := range []struct {
			name string
			set  func()
		}{
			{"source open", func() {}},
			{"copy", func() { copyFile = func(io.Writer, io.Reader) (int64, error) { return 0, errors.New("copy") } }},
			{"receipt", func() { writeJSONAtomic = func(string, any, os.FileMode) error { return errors.New("receipt") } }},
		} {
			t.Run(test.name, func(t *testing.T) {
				oldOpen, oldCopy, oldJSON, oldWrite := openFile, copyFile, writeJSONAtomic, writeExports
				t.Cleanup(func() { openFile, copyFile, writeJSONAtomic, writeExports = oldOpen, oldCopy, oldJSON, oldWrite })
				layout := appLayout(t)
				if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(layout.Root, "exports"), 0o700); err != nil {
					t.Fatal(err)
				}
				a := newArtifact(t, layout, test.name)
				writeExports = func(export.Config, export.Dataset) (export.Result, error) {
					return export.Result{Artifacts: []export.Artifact{a}}, nil
				}
				test.set()
				if test.name == "source open" {
					openFile = func(path string) (*os.File, error) {
						if strings.Contains(path, "exports") {
							return oldOpen(path)
						}
						return nil, errors.New("source open")
					}
				}
				if _, err := resumableExport(context.Background(), layout, workspace.Metadata{}, test.name, export.Dataset{}, nil); err == nil {
					t.Fatal("expected error")
				}
			})
		}
	})
	t.Run("receipt lookup and final boundaries", func(t *testing.T) {
		for _, test := range []struct {
			name string
			set  func(layout workspace.Layout)
		}{
			{"lookup", func(workspace.Layout) {
				readDirectory = func(string) ([]os.DirEntry, error) { return nil, errors.New("lookup") }
			}},
			{"commit", func(workspace.Layout) {
				commitStage = func(workspace.Layout, string, string, []domain.ReceiptRecord, []string) (receipt.StageMarker, error) {
					return receipt.StageMarker{}, errors.New("commit")
				}
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				oldDir, oldCommit := readDirectory, commitStage
				t.Cleanup(func() { readDirectory, commitStage = oldDir, oldCommit })
				layout := appLayout(t)
				if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(layout.Root, "exports"), 0o700); err != nil {
					t.Fatal(err)
				}
				test.set(layout)
				if _, err := resumableExport(context.Background(), layout, workspace.Metadata{}, test.name, export.Dataset{}, nil); err == nil {
					t.Fatal("expected error")
				}
			})
		}
		layout := appLayout(t)
		if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(layout.Root, "exports"), 0o700); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		if _, err := resumableExport(ctx, layout, workspace.Metadata{}, "cancel-after", export.Dataset{}, func(string, int) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestAnalyzeOptionalAdapterBranches(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "adapter.cmd")
	if err := os.WriteFile(executable, []byte("@echo off\r\nexit /b 1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	executableHash := mustAppHash(t, executable)
	model := filepath.Join(t.TempDir(), "model")
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	modelHash := mustAppHash(t, model)
	rules := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(rules, []byte("rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	rulesHash := mustAppHash(t, rules)
	base := func(t *testing.T) AnalyzeOptions {
		return AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()}
	}
	tests := []struct {
		name string
		set  func(*AnalyzeOptions)
	}{
		{"yara gateway", func(o *AnalyzeOptions) { o.YARAExecutable, o.YARASHA256 = executable, executableHash }},
		{"yara runtime", func(o *AnalyzeOptions) {
			o.YARAExecutable, o.YARASHA256, o.YARARulesetPath, o.YARARulesetSHA256 = executable, executableHash, rules, rulesHash
		}},
		{"model open", func(o *AnalyzeOptions) {
			o.EncoderExecutable, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, filepath.Join(t.TempDir(), "missing"), "model", modelHash
		}},
		{"model mismatch", func(o *AnalyzeOptions) {
			o.EncoderExecutable, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, model, "model", strings.Repeat("0", 64)
		}},
		{"encoder adapter", func(o *AnalyzeOptions) {
			o.EncoderExecutable, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = filepath.Join(t.TempDir(), "missing"), model, "model", modelHash
		}},
		{"encoder gateway", func(o *AnalyzeOptions) {
			o.EncoderExecutable, o.EncoderSHA256, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, executableHash, model, "model", modelHash
			o.Config.EncoderBatchSize = 0
		}},
		{"encoder runtime", func(o *AnalyzeOptions) {
			o.EncoderExecutable, o.EncoderSHA256, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, executableHash, model, "model", modelHash
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o := base(t)
			test.set(&o)
			_, err := Analyze(context.Background(), o)
			if test.name != "yara runtime" && test.name != "encoder runtime" && err == nil {
				t.Fatal("expected error")
			}
			if (test.name == "yara runtime" || test.name == "encoder runtime") && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompletedResultAndMarkedReadFailures(t *testing.T) {
	layout := appLayout(t)
	if _, err := loadCompletedResult(layout, bundle.Result{SHA256: "validation"}, AnalyzeResult{}); err == nil {
		t.Fatal("expected inventory error")
	}
	metadata := workspace.Metadata{OperationID: "op", JobID: "job"}
	if _, _, err := ensureRecords(layout, config.Default(), metadata, "host", "events", "input", []domain.EventRecord{{EventID: "event"}}, nil); err != nil {
		t.Fatal(err)
	}
	old := readStage
	readStage = func(workspace.Layout, string, string) (receipt.StageMarker, error) {
		return receipt.StageMarker{}, errors.New("marked read")
	}
	t.Cleanup(func() { readStage = old })
	if _, _, err := loadAnyMarked[domain.EventRecord](layout, "events"); err == nil {
		t.Fatal("expected marked read error")
	}
}

func TestOptionalAdapterRuntimeBranches(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "adapter.cmd")
	if err := os.WriteFile(executable, []byte("@echo off\r\nexit /b 1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	executableHash := mustAppHash(t, executable)
	model := filepath.Join(t.TempDir(), "model")
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(rules, []byte("rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	withSelectedArtifact := func(t *testing.T) {
		old := validateBundle
		validateBundle = func(ctx context.Context, path, hash, sidecar, trust string, cfg config.Config) (bundle.Result, error) {
			result, err := old(ctx, path, hash, sidecar, trust, cfg)
			result.Inventory[0].OriginalPath = "/tmp/yara-input"
			return result, err
		}
		t.Cleanup(func() { validateBundle = old })
	}
	t.Run("yara scan warning", func(t *testing.T) {
		withSelectedArtifact(t)
		_, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default(), YARAExecutable: executable, YARASHA256: executableHash, YARARulesetPath: rules, YARARulesetSHA256: mustAppHash(t, rules)})
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("encoder fallback warning and receipt", func(t *testing.T) {
		oldRules := evaluateRules
		evaluateRules = func(_ context.Context, events []domain.EventRecord) ([]domain.FilterDecision, error) {
			decisions := make([]domain.FilterDecision, len(events))
			for i := range events {
				decisions[i] = domain.FilterDecision{EventID: events[i].EventID, Selected: true}
			}
			return decisions, nil
		}
		t.Cleanup(func() { evaluateRules = oldRules })
		_, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default(), EncoderExecutable: executable, EncoderSHA256: executableHash, EncoderModelPath: model, EncoderModelID: "model", EncoderModelSHA256: mustAppHash(t, model)})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestOptionalAdapterPersistenceSeams(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "adapter.cmd")
	if err := os.WriteFile(executable, []byte("@echo off\r\nexit /b 1\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(rules, []byte("rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(t.TempDir(), "model")
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := func(t *testing.T) AnalyzeOptions {
		return AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default()}
	}
	t.Run("yara records and receipt", func(t *testing.T) {
		old := scanYARA
		scanYARA = func(*yara.Gateway, context.Context, []yara.Object) (yara.Result, error) {
			return yara.Result{Matches: []yara.Match{{ObjectID: "object"}}, Receipt: domain.ReceiptRecord{ReceiptID: "yara-receipt", OutputPath: "output"}}, nil
		}
		t.Cleanup(func() { scanYARA = old })
		oldJSON := writeJSONAtomic
		writeJSONAtomic = func(path string, value any, mode os.FileMode) error {
			if strings.Contains(path, "yara-receipt") {
				return errors.New("receipt")
			}
			return oldJSON(path, value, mode)
		}
		t.Cleanup(func() { writeJSONAtomic = oldJSON })
		o := base(t)
		o.YARAExecutable, o.YARASHA256, o.YARARulesetPath, o.YARARulesetSHA256 = executable, mustAppHash(t, executable), rules, mustAppHash(t, rules)
		if _, err := Analyze(context.Background(), o); err == nil {
			t.Fatal("expected receipt error")
		}
	})
	selectedRules := func(t *testing.T) {
		old := evaluateRules
		evaluateRules = func(_ context.Context, events []domain.EventRecord) ([]domain.FilterDecision, error) {
			values := make([]domain.FilterDecision, len(events))
			for i := range events {
				values[i] = domain.FilterDecision{EventID: events[i].EventID, Selected: true}
			}
			return values, nil
		}
		t.Cleanup(func() { evaluateRules = old })
	}
	t.Run("encoder warning", func(t *testing.T) {
		selectedRules(t)
		old := enrichEvents
		enrichEvents = func(*encoder.Gateway, context.Context, []domain.EventRecord) (encoder.Result, error) {
			return encoder.Result{}, errors.New("enrich")
		}
		t.Cleanup(func() { enrichEvents = old })
		o := base(t)
		o.EncoderExecutable, o.EncoderSHA256, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, mustAppHash(t, executable), model, "model", mustAppHash(t, model)
		if _, err := Analyze(context.Background(), o); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("encoder records and receipt", func(t *testing.T) {
		selectedRules(t)
		old := enrichEvents
		enrichEvents = func(*encoder.Gateway, context.Context, []domain.EventRecord) (encoder.Result, error) {
			return encoder.Result{Enrichments: []domain.EnrichmentRecord{{EventID: "event"}}, Receipts: []domain.ReceiptRecord{{ReceiptID: "encoder-receipt", OutputPath: "output"}}}, nil
		}
		t.Cleanup(func() { enrichEvents = old })
		oldJSON := writeJSONAtomic
		writeJSONAtomic = func(path string, value any, mode os.FileMode) error {
			if strings.Contains(path, "encoder-receipt") {
				return errors.New("receipt")
			}
			return oldJSON(path, value, mode)
		}
		t.Cleanup(func() { writeJSONAtomic = oldJSON })
		o := base(t)
		o.EncoderExecutable, o.EncoderSHA256, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, mustAppHash(t, executable), model, "model", mustAppHash(t, model)
		if _, err := Analyze(context.Background(), o); err == nil {
			t.Fatal("expected receipt error")
		}
	})
	t.Run("optional record writes", func(t *testing.T) {
		for _, stage := range []string{"yara", "enrichments"} {
			t.Run(stage, func(t *testing.T) {
				oldWriter := newRecordWriter
				newRecordWriter = func(l workspace.Layout, c config.Config, options receipt.Options) (*receipt.Writer, error) {
					if options.Stage == stage {
						return nil, errors.New("records")
					}
					return oldWriter(l, c, options)
				}
				t.Cleanup(func() { newRecordWriter = oldWriter })
				o := base(t)
				if stage == "yara" {
					old := scanYARA
					scanYARA = func(*yara.Gateway, context.Context, []yara.Object) (yara.Result, error) { return yara.Result{}, nil }
					t.Cleanup(func() { scanYARA = old })
					o.YARAExecutable, o.YARASHA256, o.YARARulesetPath, o.YARARulesetSHA256 = executable, mustAppHash(t, executable), rules, mustAppHash(t, rules)
				} else {
					selectedRules(t)
					old := enrichEvents
					enrichEvents = func(*encoder.Gateway, context.Context, []domain.EventRecord) (encoder.Result, error) {
						return encoder.Result{}, nil
					}
					t.Cleanup(func() { enrichEvents = old })
					o.EncoderExecutable, o.EncoderSHA256, o.EncoderModelPath, o.EncoderModelID, o.EncoderModelSHA256 = executable, mustAppHash(t, executable), model, "model", mustAppHash(t, model)
				}
				if _, err := Analyze(context.Background(), o); err == nil {
					t.Fatal("expected record error")
				}
			})
		}
	})
}

func TestResumableExportCopyAndReceiptEdges(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*testing.T, workspace.Layout, *export.Artifact)
	}{
		{"source", func(t *testing.T, _ workspace.Layout, artifact *export.Artifact) {
			old := openFile
			openFile = func(path string) (*os.File, error) {
				if strings.Contains(path, "exports") {
					return old(path)
				}
				return nil, errors.New("source")
			}
			t.Cleanup(func() { openFile = old })
		}},
		{"copy", func(t *testing.T, _ workspace.Layout, artifact *export.Artifact) {
			old := copyFile
			copyFile = func(io.Writer, io.Reader) (int64, error) { return 0, errors.New("copy") }
			t.Cleanup(func() { copyFile = old })
		}},
		{"found", func(t *testing.T, layout workspace.Layout, artifact *export.Artifact) {
			output := filepath.Join(layout.Root, "wrong")
			if err := os.WriteFile(output, []byte("wrong"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := persistReceipt(layout, domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "old", Stage: "edge", InputHash: "found", OutputPath: "wrong", OutputHash: mustAppHash(t, output)}); err != nil {
				t.Fatal(err)
			}
			if _, found, err := findExportReceipt(layout, "edge", "found"); err != nil || !found {
				t.Fatalf("found=%v err=%v", found, err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			layout := appLayout(t)
			if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(layout.Root, "exports"), 0o700); err != nil {
				t.Fatal(err)
			}
			oldWrite := writeExports
			var artifact export.Artifact
			writeExports = func(c export.Config, _ export.Dataset) (export.Result, error) {
				path := filepath.Join(c.Directory, "source")
				if err := os.WriteFile(path, []byte("source"), 0o600); err != nil {
					return export.Result{}, err
				}
				artifact = export.Artifact{Path: path, SHA256: "expected", Receipt: domain.ReceiptRecord{ReceiptID: "new", Stage: "edge", InputHash: test.name}}
				return export.Result{Artifacts: []export.Artifact{artifact}}, nil
			}
			t.Cleanup(func() { writeExports = oldWrite })
			test.setup(t, layout, &artifact)
			if _, err := resumableExport(context.Background(), layout, workspace.Metadata{}, test.name, export.Dataset{}, nil); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestExportCancellationAndCompletedExportFailure(t *testing.T) {
	layout := appLayout(t)
	if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(layout.Root, "exports"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldWrite := writeExports
	writeExports = func(c export.Config, _ export.Dataset) (export.Result, error) {
		path := filepath.Join(c.Directory, "source")
		if err := os.WriteFile(path, []byte("source"), 0o600); err != nil {
			return export.Result{}, err
		}
		return export.Result{Artifacts: []export.Artifact{{Path: path, SHA256: "expected", Receipt: domain.ReceiptRecord{ReceiptID: "cancel", Stage: "edge", InputHash: "cancel"}}}}, nil
	}
	t.Cleanup(func() { writeExports = oldWrite })
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := resumableExport(ctx, layout, workspace.Metadata{}, "cancel", export.Dataset{}, func(string, int) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}

	root := filepath.Join(t.TempDir(), "completed")
	result, err := Analyze(context.Background(), AnalyzeOptions{BundlePath: makeHammerBundle(t), WorkspaceRoot: root, Config: config.Default()})
	if err != nil {
		t.Fatal(err)
	}
	completed, _, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	oldStage := readStage
	readStage = func(layout workspace.Layout, stage, input string) (receipt.StageMarker, error) {
		if stage == "export" {
			return receipt.StageMarker{}, errors.New("export marker")
		}
		return oldStage(layout, stage, input)
	}
	t.Cleanup(func() { readStage = oldStage })
	if _, err := loadCompletedResult(completed, result.Validation, result); err == nil {
		t.Fatal("expected export marker error")
	}
}
