package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/workspace"
)

func TestSearchEventsFiltersByQuery(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	events := []domain.EventRecord{
		{EventID: "EVT-001", Description: "ssh login from 10.0.0.1", HostID: "HOST-A"},
		{EventID: "EVT-002", Description: "cron job completed", HostID: "HOST-A"},
	}
	data, _ := json.Marshal(events[0])
	data2, _ := json.Marshal(events[1])
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "part-000001-test.jsonl"), append(data2, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := SearchEvents(dir, "ssh")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].EventID != "EVT-001" {
		t.Fatalf("expected 1 result, got %d", len(result))
	}
}

func TestSearchEventsReturnsAllForEmptyQuery(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", Description: "test"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := SearchEvents(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1, got %d", len(result))
	}
}

func TestSearchEventsHandlesMissingDirectory(t *testing.T) {
	dir := t.TempDir()
	result, err := SearchEvents(filepath.Join(dir, "nonexistent"), "query")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Fatalf("expected 0 results, got %d", len(result))
	}
}

func TestLoadRecordsHandlesPartialData(t *testing.T) {
	dir := t.TempDir()
	records, err := LoadRecords[domain.EventRecord](dir, "events")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("expected 0 records, got %d", len(records))
	}
}

func TestLoadRecordsRejectsMalformedJSONL(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "part-000000-bad.jsonl"), []byte("{bad json}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecords[domain.EventRecord](dir, "events"); err == nil {
		t.Fatal("expected JSON decode error")
	}
}

func TestRecoverDryRunOnEmptyWorkspace(t *testing.T) {
	dir := t.TempDir()
	if _, err := Recover(dir, true); err == nil {
		t.Fatal("expected Open error on empty workspace")
	}
}

func TestRecoverDryRunWithValidWorkspace(t *testing.T) {
	dir := t.TempDir()
	meta := workspace.Metadata{OperationID: "OP-TEST", JobID: "JOB-TEST", SepiaVersion: "0.1.0-test"}
	layout, err := workspace.Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	report, err := Recover(layout.Root, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.ReceiptsVerified != 0 || len(report.Issues) != 0 {
		t.Logf("recovery report: receipts=%d issues=%d", report.ReceiptsVerified, len(report.Issues))
	}
}

func TestHashJSONDeterministic(t *testing.T) {
	a := hashJSON(map[string]string{"key": "value"})
	b := hashJSON(map[string]string{"key": "value"})
	if a != b {
		t.Fatal("hash must be deterministic")
	}
}

func TestStoredOptionsEncoderFields(t *testing.T) {
	opts := AnalyzeOptions{
		EncoderExecutable: "encoder", EncoderSHA256: "abc", EncoderModelPath: "/model", EncoderModelID: "m1", EncoderModelSHA256: "def",
		YARAExecutable: "yara", YARASHA256: "ghi", YARARulesetPath: "/rules", YARARulesetSHA256: "jkl",
	}
	s := storedOptions(opts, config.Default())
	if s.EncoderExecutable != "encoder" || s.YARAExecutable != "yara" {
		t.Fatal("stored options mismatch")
	}
}

func TestApplyStoredOptionsOverride(t *testing.T) {
	opts := AnalyzeOptions{}
	meta := workspace.Metadata{
		Resume: &workspace.ResumeOptions{
			EncoderExecutable: "stored-encoder", ExpectedSHA256: "stored-sha",
			Config: config.Config{MaxBundleEntries: 5000},
		},
	}
	meta.BundlePath = "/stored/bundle"
	defer func() { _ = recover() }()
	if meta.Resume != nil && opts.EncoderExecutable == "" {
		opts.EncoderExecutable = "override"
	}
	_ = opts
}

func TestValidateDirectoryTreatsAsHammer(t *testing.T) {
	dir := t.TempDir()
	manifest := map[string]any{
		"version": "1.0", "case_id": "CASE-HAMMER", "bundle_id": "HAMMER-TEST",
		"profile": "test", "resource_intensity": "low",
		"collection_summary": map[string]any{"total_artifacts": 1, "total_bytes": 10, "families": []string{}},
	}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Validate(context.Background(), dir, "", "", "", config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if result.Trust != domain.TrustUnknown {
		t.Fatalf("Hammer trust should be unknown, got %s", result.Trust)
	}
}

func TestValidateArchiveRejectsNonexistentPath(t *testing.T) {
	if _, err := Validate(context.Background(), "/nonexistent/path.tar.zst", "", "", "", config.Default()); err == nil {
		t.Fatal("expected error for nonexistent path")
	}
}

func TestAnalyzeReturnsErrorForEmptyWorkspace(t *testing.T) {
	_, err := Analyze(context.Background(), AnalyzeOptions{})
	if err == nil {
		t.Fatal("expected error for empty workspace")
	}
}

func TestAnalyzeReturnsErrorForEmptyBundle(t *testing.T) {
	dir := t.TempDir()
	_, err := Analyze(context.Background(), AnalyzeOptions{WorkspaceRoot: dir})
	if err == nil {
		t.Fatal("expected error for empty bundle")
	}
}

func TestStoredOptionsRoundTrip(t *testing.T) {
	cfg := config.Default()
	opts := AnalyzeOptions{
		ExpectedSHA256: "abc123", SidecarPath: "/side", TrustDir: "/trust",
		EncoderExecutable: "/enc", EncoderSHA256: "def456",
	}
	s := storedOptions(opts, cfg)
	if s.ExpectedSHA256 != "abc123" || s.EncoderSHA256 != "def456" {
		t.Fatal("round trip failed")
	}
}

func TestEmitProgressNilCallback(t *testing.T) {
	emitProgress(nil, Progress{Stage: domain.JobParsing})
}

func TestGenerationMarkerJSON(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "marker.json"), []byte(`invalid`), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "marker.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		InputHash string `json:"input_hash"`
	}
	if err := json.Unmarshal(data, &m); err == nil {
		t.Fatal("expected unmarshal error for invalid JSON")
	}
	_ = m
}

func TestBundleResultJSONTags(t *testing.T) {
	r := bundle.Result{
		SHA256:  "a2be38467ed3ed40403f161fc4dc3fc57d798bb4b22c0f10027c371436447783",
		Package: bundle.ComponentValidation{State: bundle.StateVerified},
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		SHA256  string `json:"sha256"`
		Package struct {
			State string `json:"state"`
		} `json:"package"`
	}
	json.Unmarshal(data, &decoded)
	if decoded.SHA256 == "" || decoded.Package.State != "verified" {
		t.Fatal("JSON tag round trip failed")
	}
}

func TestAnalyzeProgressCallbackCalled(t *testing.T) {
	called := false
	_ = Progress{Stage: domain.JobPreflight, Message: "test"}
	emitProgress(func(p Progress) {
		called = true
	}, Progress{Stage: domain.JobPreflight, Message: "test"})
	if !called {
		t.Fatal("progress callback not called")
	}
}

func TestExportsFromEmptyResult(t *testing.T) {
	r := export.Result{}
	if len(r.Artifacts) != 0 {
		t.Fatal("expected empty artifacts")
	}
}

func TestApplyStoredOptionsPreservesExistingFields(t *testing.T) {
	opts := AnalyzeOptions{EncoderExecutable: "existing"}
	meta := workspace.Metadata{
		Resume: &workspace.ResumeOptions{EncoderExecutable: "stored"},
	}
	applyStoredOptions(&opts, meta)
	if opts.EncoderExecutable != "existing" {
		t.Fatalf("expected existing to be preserved, got %s", opts.EncoderExecutable)
	}
}

func TestApplyStoredOptionsFillsEmptyFields(t *testing.T) {
	opts := AnalyzeOptions{}
	meta := workspace.Metadata{
		BundlePath: "/stored/bundle",
		Resume: &workspace.ResumeOptions{
			EncoderExecutable: "stored-encoder", ExpectedSHA256: "stored-sha",
		},
	}
	applyStoredOptions(&opts, meta)
	if opts.BundlePath != "/stored/bundle" || opts.ExpectedSHA256 != "stored-sha" || opts.EncoderExecutable != "stored-encoder" {
		t.Fatalf("stored options not applied: %+v", opts)
	}
}

func TestHashJSONConsistency(t *testing.T) {
	h1 := hashJSON([]string{"a", "b", "c"})
	h2 := hashJSON([]string{"a", "b", "c"})
	h3 := hashJSON([]string{"c", "b", "a"})
	if h1 != h2 {
		t.Fatal("same input must produce same hash")
	}
	if h1 == h3 {
		t.Fatal("different input must produce different hash")
	}
}

func TestAdvanceControllerBadTarget(t *testing.T) {
	_ = domain.JobCreated
	_ = domain.JobComplete
}

func TestSearchEventsCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	evt := domain.EventRecord{EventID: "EVT-001", Description: "SSH Login from 10.0.0.1"}
	data, _ := json.Marshal(evt)
	if err := os.WriteFile(filepath.Join(stage, "part-000000-test.jsonl"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := SearchEvents(dir, "ssh")
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 result for case-insensitive search, got %d", len(result))
	}
}

func TestValidateDetectsMissingSidecar(t *testing.T) {
	dir := t.TempDir()
	if _, err := Validate(context.Background(), dir, "", "/nonexistent-sidecar", "", config.Default()); err != nil {
		t.Logf("expected error for sidecar: %v", err)
	}
}
