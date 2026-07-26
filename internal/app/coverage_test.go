package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/adapter"
	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
)

func appLayout(t *testing.T) workspace.Layout {
	t.Helper()
	layout, err := workspace.Create(filepath.Join(t.TempDir(), "operation"), workspace.Metadata{OperationID: "op", JobID: "job"})
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func TestRecordHelpersReuseAndDivergence(t *testing.T) {
	layout := appLayout(t)
	metadata := workspace.Metadata{OperationID: "op", JobID: "job"}
	values := []domain.EventRecord{{EventID: "event"}}
	generated, marker, err := ensureRecords[domain.EventRecord](layout, config.Default(), metadata, "host", "events", "input", values, []string{"warning"})
	if err != nil || len(generated) != 1 {
		t.Fatalf("ensure records: values=%v err=%v", generated, err)
	}
	reused, reusedMarker, err := ensureRecords[domain.EventRecord](layout, config.Default(), metadata, "host", "events", "input", nil, nil)
	if err != nil || len(reused) != 1 || reusedMarker.OutputHash != marker.OutputHash {
		t.Fatalf("reuse: values=%v marker=%+v err=%v", reused, reusedMarker, err)
	}
	marker.RecordsWritten++
	if _, err := loadMarkedRecords[domain.EventRecord](layout, marker); !errors.Is(err, receipt.ErrDivergentOutput) {
		t.Fatalf("mismatched marker error = %v", err)
	}
	if _, _, err := ensureRecords[domain.EventRecord](layout, config.Default(), metadata, "host", "events", "other", nil, nil); err == nil {
		t.Fatal("expected divergent stage input")
	}
}

func TestReceiptValidationAndMarkerHelpers(t *testing.T) {
	layout := appLayout(t)
	output := filepath.Join(layout.Root, "data", "stage", "part-000000.jsonl")
	if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	record := domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: "receipt", Stage: "stage", OutputPath: "data/stage/part-000000.jsonl", OutputHash: mustAppHash(t, output), RecordsWritten: 1}
	if err := persistReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	if err := persistReceipt(layout, record); err != nil {
		t.Fatal(err)
	}
	record.OutputHash = "other"
	if err := persistReceipt(layout, record); !errors.Is(err, receipt.ErrDivergentOutput) {
		t.Fatalf("receipt divergence = %v", err)
	}
	if err := persistReceipt(layout, domain.ReceiptRecord{}); err == nil {
		t.Fatal("expected required receipt ID error")
	}

	validation := bundle.Result{SHA256: "abc"}
	path := filepath.Join(layout.Root, "validation.json")
	if err := persistValidation(path, validation); err != nil {
		t.Fatal(err)
	}
	if err := persistValidation(path, validation); err != nil {
		t.Fatal(err)
	}
	if err := persistValidation(path, bundle.Result{SHA256: "def"}); !errors.Is(err, receipt.ErrDivergentOutput) {
		t.Fatalf("validation divergence = %v", err)
	}
	if err := os.WriteFile(filepath.Join(layout.Root, "malformed-validation.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := persistValidation(filepath.Join(layout.Root, "malformed-validation.json"), validation); !errors.Is(err, receipt.ErrDivergentOutput) {
		t.Fatalf("malformed validation = %v", err)
	}

	if err := os.MkdirAll(filepath.Dir(receipt.MarkerPath(layout, "broken")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receipt.MarkerPath(layout, "broken"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadAnyMarked[domain.EventRecord](layout, "broken"); err == nil {
		t.Fatal("expected malformed marker error")
	}
	if _, _, err := loadAnyMarked[domain.EventRecord](layout, "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing marker error = %v", err)
	}
}

func TestWriteAndLoadHelperErrors(t *testing.T) {
	layout := appLayout(t)
	metadata := workspace.Metadata{OperationID: "op", JobID: "job"}
	badConfig := config.Default()
	badConfig.JSONLFragmentRecords = 0
	if _, err := writeRecords(layout, badConfig, metadata, "host", "events", []domain.EventRecord{{}}); err == nil {
		t.Fatal("expected writer configuration error")
	}
	if _, err := writeRecords(layout, config.Default(), metadata, "host", "channels", []chan int{make(chan int)}); err == nil {
		t.Fatal("expected record encoding error")
	}
	if err := os.MkdirAll(filepath.Dir(receipt.MarkerPath(layout, "corrupt")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receipt.MarkerPath(layout, "corrupt"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ensureRecords[domain.EventRecord](layout, config.Default(), metadata, "host", "corrupt", "input", nil, nil); err == nil {
		t.Fatal("expected corrupt marker error")
	}
	if _, err := loadMarkedRecords[domain.EventRecord](layout, receipt.StageMarker{Stage: "events", RecordsWritten: 1}); !errors.Is(err, receipt.ErrDivergentOutput) {
		t.Fatalf("missing marked output = %v", err)
	}
	if _, err := hashFile(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing hash file = %v", err)
	}
	if _, err := LoadRecords[domain.EventRecord](layout.Root, "["); err == nil {
		t.Fatal("expected malformed glob error")
	}
}

func TestExportHelpersReuseAndFailures(t *testing.T) {
	layout := appLayout(t)
	if err := os.MkdirAll(filepath.Join(layout.Root, "temp"), 0o700); err != nil {
		t.Fatal(err)
	}
	metadata := workspace.Metadata{OperationID: "op", JobID: "job"}
	data := export.Dataset{Timeline: []domain.EventRecord{{EventID: "event", Description: "event"}}}
	result, err := resumableExport(context.Background(), layout, metadata, "input", data, nil)
	if err != nil || len(result.Artifacts) == 0 {
		t.Fatalf("export result=%+v err=%v", result, err)
	}
	reused, err := resumableExport(context.Background(), layout, metadata, "input", data, nil)
	if err != nil || len(reused.Artifacts) != len(result.Artifacts) {
		t.Fatalf("reused export=%+v err=%v", reused, err)
	}
	if _, found, err := findExportReceipt(layout, "nope", "nope"); err != nil || found {
		t.Fatalf("find absent: found=%v err=%v", found, err)
	}
	if err := os.WriteFile(filepath.Join(layout.Receipts, "invalid.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := findExportReceipt(layout, "nope", "nope"); err == nil {
		t.Fatal("expected invalid receipt error")
	}
	if err := os.Remove(filepath.Join(layout.Receipts, "invalid.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := exportResultFromMarker(layout, receipt.StageMarker{ReceiptIDs: []string{"missing"}}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing export receipt = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelledLayout := appLayout(t)
	if err := os.MkdirAll(filepath.Join(cancelledLayout.Root, "temp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := resumableExport(ctx, cancelledLayout, metadata, "cancelled", data, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled export = %v", err)
	}
	faultLayout := appLayout(t)
	if err := os.MkdirAll(filepath.Join(faultLayout.Root, "temp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := resumableExport(context.Background(), faultLayout, metadata, "fault", data, func(string, int) error { return errors.New("fault") }); err == nil {
		t.Fatal("expected export fault")
	}
}

func TestValidateDefaultsAndArchivePath(t *testing.T) {
	hammer := makeHammerBundle(t)
	if _, err := Validate(context.Background(), hammer, "", "", "", config.Config{}); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "not-an-archive")
	if err := os.WriteFile(archive, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(context.Background(), archive, "", "", filepath.Join(t.TempDir(), "trust"), config.Default()); err == nil {
		t.Fatal("expected archive validation error")
	}
}

func TestAnalyzeFailureOutcomes(t *testing.T) {
	tests := []struct {
		name    string
		options func(string, string) AnalyzeOptions
		want    error
	}{
		{
			name: "cancelled context",
			options: func(bundlePath, root string) AnalyzeOptions {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default(), Fault: func(string, int) error { return ctx.Err() }}
			},
			want: context.Canceled,
		},
		{
			name: "quarantined divergent fault",
			options: func(bundlePath, root string) AnalyzeOptions {
				return AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default(), Fault: func(point string, _ int) error {
					if point == "after_inventory" {
						return receipt.ErrDivergentOutput
					}
					return nil
				}}
			},
			want: receipt.ErrDivergentOutput,
		},
		{
			name: "recoverable fault",
			options: func(bundlePath, root string) AnalyzeOptions {
				return AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default(), Fault: func(point string, _ int) error {
					if point == "after_inventory" {
						return errors.New("fault")
					}
					return nil
				}}
			},
		},
		{
			name: "yara adapter configuration",
			options: func(bundlePath, root string) AnalyzeOptions {
				return AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default(), YARAExecutable: filepath.Join(root, "missing")}
			},
		},
		{
			name: "encoder model fields",
			options: func(bundlePath, root string) AnalyzeOptions {
				return AnalyzeOptions{BundlePath: bundlePath, WorkspaceRoot: root, Config: config.Default(), EncoderExecutable: "encoder"}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "workspace")
			_, err := Analyze(context.Background(), test.options(makeHammerBundle(t), root))
			if err == nil {
				t.Fatal("expected analysis error")
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("analysis error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestLoadRecordsScannerLimitAndControllerAdvance(t *testing.T) {
	root := t.TempDir()
	stage := filepath.Join(root, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "part-000000-large.jsonl"), []byte(strings.Repeat("x", 16*1024*1024+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecords[domain.EventRecord](root, "events"); err == nil {
		t.Fatal("expected scanner limit error")
	}
	layout := appLayout(t)
	ctrl, err := controller.Open(layout, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := advanceController(ctrl, domain.JobFiltering, "advance"); err != nil {
		t.Fatal(err)
	}
	if err := advanceController(ctrl, domain.JobState("invalid"), "bad"); err == nil {
		t.Fatal("expected invalid target")
	}
	if err := ctrl.Close(); err != nil {
		t.Fatal(err)
	}
	if err := advanceController(ctrl, domain.JobComplete, "closed"); err == nil {
		t.Fatal("expected closed controller error")
	}
}

func TestAnalyzeYARAAndEncoderOutcomes(t *testing.T) {
	originalAdapter := newAdapter
	newAdapter = func(cfg adapter.Config) (*adapter.Runner, error) {
		if cfg.Args == nil {
			cfg.Args = []string{"-test.run=TestAppAdapterHelperProcess", "--", "yara"}
		} else {
			cfg.Args = append(cfg.Args, "-test.run=TestAppAdapterHelperProcess", "--", "encoder")
		}
		return adapter.New(cfg)
	}
	t.Cleanup(func() { newAdapter = originalAdapter })
	bundlePath := makeHammerBundle(t)
	if err := os.WriteFile(filepath.Join(bundlePath, "rootfs", "var", "log", "syslog"), []byte("Jul 24 12:00:00 host sshd[10]: Accepted password for root from 10.0.0.1 port 22 ssh2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundlePath, "rootfs", "tmp-script.sh"), []byte("echo test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(t.TempDir(), "rules.yar")
	model := filepath.Join(t.TempDir(), "model.bin")
	if err := os.WriteFile(rules, []byte("rule sample { condition: true }"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exeHash := mustAppHash(t, executable)
	result, err := Analyze(context.Background(), AnalyzeOptions{
		BundlePath: bundlePath, WorkspaceRoot: filepath.Join(t.TempDir(), "workspace"), Config: config.Default(),
		YARAExecutable: executable, YARASHA256: exeHash, YARARulesetPath: rules, YARARulesetSHA256: mustAppHash(t, rules),
		EncoderExecutable: executable, EncoderSHA256: exeHash, EncoderModelPath: model, EncoderModelID: "model", EncoderModelSHA256: mustAppHash(t, model),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.YARAMatches != 1 || result.Enrichments != 1 {
		t.Fatalf("unexpected optional outcomes: %+v", result)
	}
}

func mustAppHash(t *testing.T, path string) string {
	t.Helper()
	value, err := hashFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestAppAdapterHelperProcess(t *testing.T) {
	mode := ""
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
		}
	}
	if mode == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			RulesetSHA256 string `json:"ruleset_sha256"`
			Objects       []struct {
				ObjectID string `json:"object_id"`
			} `json:"objects"`
			ModelID     string `json:"model_id"`
			ModelSHA256 string `json:"model_sha256"`
			Events      []struct {
				EventID       string   `json:"event_id"`
				HostID        string   `json:"host_id"`
				TimestampUTC  string   `json:"timestamp_utc,omitempty"`
				ArtifactType  string   `json:"artifact_type"`
				EventType     string   `json:"event_type"`
				Action        string   `json:"action,omitempty"`
				Outcome       string   `json:"outcome,omitempty"`
				Severity      string   `json:"severity,omitempty"`
				User          string   `json:"user,omitempty"`
				Process       string   `json:"process,omitempty"`
				ParentProcess string   `json:"parent_process,omitempty"`
				CommandLine   string   `json:"command_line,omitempty"`
				SourceIP      string   `json:"source_ip,omitempty"`
				DestinationIP string   `json:"destination_ip,omitempty"`
				FilePath      string   `json:"file_path,omitempty"`
				Description   string   `json:"description"`
				Tags          []string `json:"tags,omitempty"`
			} `json:"events"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			os.Exit(2)
		}
		if mode == "yara" {
			if len(request.Objects) == 0 {
				os.Exit(3)
			}
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"matches": []map[string]any{{"object_id": request.Objects[0].ObjectID, "ruleset_sha256": request.RulesetSHA256, "rule_ids": []string{"sample"}}}})
			continue
		}
		enrichments := make([]domain.EnrichmentRecord, len(request.Events))
		for i, event := range request.Events {
			encoded, _ := json.Marshal(event)
			digest := sha256.Sum256(encoded)
			enrichments[i] = domain.EnrichmentRecord{EventID: event.EventID, ModelID: request.ModelID, ModelSHA256: request.ModelSHA256, InputSHA256: hex.EncodeToString(digest[:]), Status: "ok"}
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"enrichments": enrichments})
	}
	os.Exit(0)
}
