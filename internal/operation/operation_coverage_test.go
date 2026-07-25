package operation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/domain"
)

func TestLoadManifestErrors(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "BUNDLE", "event\n")
	valid := `{"schema_version":"sepia-operation-manifest-v1","operation_id":"OP","bundles":[{"path":` + mustJSON(t, bundle) + `}],"policy":{"verification":"full","allow_salvage":false,"continue_on_error":false,"max_parallel_hosts":1,"encoder_mode":"disabled"}}`
	for name, data := range map[string]string{
		"unknown":  strings.Replace(valid, `"operation_id"`, `"unknown":true,"operation_id"`, 1),
		"trailing": valid + `{}`,
		"invalid":  `{`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(base, name+".json")
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadManifest(path); err == nil {
				t.Fatal("expected manifest error")
			}
		})
	}
	if _, err := LoadManifest(filepath.Join(base, "missing.json")); err == nil {
		t.Fatal("expected open error")
	}
}

func TestValidateManifestRemainingErrors(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "bundle")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	valid := func() Manifest {
		return Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: dir}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}}
	}
	cases := []func(*Manifest){
		func(m *Manifest) { m.SchemaVersion = "old" },
		func(m *Manifest) { m.OperationID = " " },
		func(m *Manifest) { m.Bundles = nil },
		func(m *Manifest) { m.Policy.Verification = "none" },
		func(m *Manifest) { m.Bundles[0].Path = file; m.Bundles = append(m.Bundles, Bundle{Path: file}) },
	}
	for _, change := range cases {
		m := valid()
		change(&m)
		if err := validateManifest(&m, base); err == nil {
			t.Fatal("expected validation error")
		}
	}
}

func TestInitializeResumeAndIOErrors(t *testing.T) {
	root := t.TempDir()
	m := Manifest{OperationID: "OP"}
	if _, err := initialize(root, m); err != nil {
		t.Fatal(err)
	}
	if _, err := initialize(root, m); err != nil {
		t.Fatal(err)
	}
	m.OperationID = "OTHER"
	if _, err := initialize(root, m); err == nil {
		t.Fatal("expected snapshot mismatch")
	}

	stateRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateRoot, "manifest.snapshot.json"), []byte(`{"operation_id":"OP"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateRoot, "operation-state.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := initialize(stateRoot, Manifest{OperationID: "OP"}); err == nil {
		t.Fatal("expected invalid state")
	}

	fileRoot := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileRoot, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := initialize(fileRoot, Manifest{OperationID: "OP"}); err == nil {
		t.Fatal("expected snapshot write error")
	}
}

func TestAnalyzeEarlyErrorsAndChildFailures(t *testing.T) {
	if _, err := Analyze(context.Background(), Options{}); err == nil {
		t.Fatal("expected manifest error")
	}
	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "ACTUAL", "event\n")
	manifest := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: bundle}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}}
	path := writeManifest(t, base, manifest)
	if _, err := Analyze(context.Background(), Options{ManifestPath: path}); err == nil {
		t.Fatal("expected workspace error")
	}

	original := analyzeBundle
	defer func() { analyzeBundle = original }()
	analyzeBundle = func(context.Context, app.AnalyzeOptions) (app.AnalyzeResult, error) {
		return app.AnalyzeResult{}, errors.New("child failed")
	}
	summary, err := Analyze(context.Background(), Options{ManifestPath: path, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err == nil || summary.State != "FAILED" {
		t.Fatalf("unexpected failed operation: %+v, %v", summary, err)
	}
}

func TestAnalyzeHostAndLoadHostFailures(t *testing.T) {
	logger, err := newStatusLog(filepath.Join(t.TempDir(), "status"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.close()
	original := analyzeBundle
	defer func() { analyzeBundle = original }()
	analyzeBundle = func(context.Context, app.AnalyzeOptions) (app.AnalyzeResult, error) {
		return app.AnalyzeResult{}, context.Canceled
	}
	host := analyzeHost(context.Background(), Manifest{OperationID: "OP"}, preparedBundle{Bundle: Bundle{Path: "bundle"}, child: filepath.Join(t.TempDir(), "child")}, Options{}, logger)
	if host.State != domain.JobCancelledSafe {
		t.Fatalf("state = %s", host.State)
	}
	if got := loadHost(HostSummary{Workspace: "["}); got.Error == "" {
		t.Fatal("expected record load error")
	}
	analyzeBundle = func(context.Context, app.AnalyzeOptions) (app.AnalyzeResult, error) {
		return app.AnalyzeResult{Validation: bundle.Result{SHA256: "actual", ManifestInfo: bundle.ManifestSummary{BundleID: "actual"}}}, nil
	}
	if got := analyzeHost(context.Background(), Manifest{OperationID: "OP"}, preparedBundle{Bundle: Bundle{Path: "bundle", ExpectedSHA256: "expected"}, child: filepath.Join(t.TempDir(), "child")}, Options{}, logger); got.Error == "" {
		t.Fatal("expected hash mismatch")
	}
	if got := analyzeHost(context.Background(), Manifest{OperationID: "OP"}, preparedBundle{Bundle: Bundle{Path: "bundle", BundleID: "declared"}, child: filepath.Join(t.TempDir(), "child")}, Options{}, logger); got.Error == "" {
		t.Fatal("expected bundle ID mismatch")
	}
}

func TestGenerationAndStatusFailures(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyGeneration(root, generationMarker{Files: map[string]string{"file": "wrong"}}); err == nil {
		t.Fatal("expected hash mismatch")
	}
	if err := verifyGeneration(root, generationMarker{Files: map[string]string{"missing": "x"}}); err == nil {
		t.Fatal("expected read error")
	}
	if err := loadGenerationExports(root, &Summary{}); err == nil {
		t.Fatal("expected marker error")
	}

	called := false
	log, err := newStatusLog(filepath.Join(root, "status"), func(Status) { called = true })
	if err != nil {
		t.Fatal(err)
	}
	log.write(Status{State: domain.JobComplete})
	log.close()
	if !called {
		t.Fatal("expected callback")
	}
	if err := writeJSONL(filepath.Join(root, "not-jsonl"), struct{}{}); err == nil {
		t.Fatal("expected JSONL type error")
	}
}

func TestConsolidateFailures(t *testing.T) {
	root := t.TempDir()
	summary := Summary{Workspace: root, Hosts: []HostSummary{{State: domain.JobComplete, Workspace: "["}}}
	if err := consolidate(context.Background(), Manifest{OperationID: "OP"}, &summary); err == nil {
		t.Fatal("expected child load error")
	}
	dataDir := filepath.Join(root, "data", "events")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"same", "same"} {
		data, _ := json.Marshal(domain.EventRecord{EventID: id})
		if err := os.WriteFile(filepath.Join(dataDir, id+strings.Repeat("x", len(id))+".jsonl"), append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Put both records in one part so duplicate IDs reach global validation.
	data, _ := json.Marshal(domain.EventRecord{EventID: "same"})
	if err := os.WriteFile(filepath.Join(dataDir, "part-1.jsonl"), append(append(data, '\n'), append(data, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	summary = Summary{Workspace: root, Hosts: []HostSummary{{State: domain.JobComplete, Workspace: root}}}
	if err := consolidate(context.Background(), Manifest{OperationID: "OP"}, &summary); err == nil {
		t.Fatal("expected duplicate event error")
	}
}

func TestDirectIOErrors(t *testing.T) {
	if err := writeSummary(filepath.Join(t.TempDir(), "missing"), Summary{}); err == nil {
		t.Fatal("expected summary create error")
	}
	if _, err := hashFile(filepath.Join(t.TempDir(), "directory")); err == nil {
		t.Fatal("expected hash open error")
	}
}
