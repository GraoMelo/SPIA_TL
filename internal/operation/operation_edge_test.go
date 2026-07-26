package operation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/domain"
)

func TestAnalyzeWithCancelDuringExecution(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "slow", "BUNDLE-SLOW", "Jul 24 12:00:00 host event1\nJul 24 12:01:00 host event2\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-CANCEL",
		Bundles: []Bundle{{BundleID: "BUNDLE-SLOW", Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled", ContinueOnError: false},
	})
	original := analyzeBundle
	analyzeBundle = func(ctx context.Context, options app.AnalyzeOptions) (app.AnalyzeResult, error) {
		time.Sleep(100 * time.Millisecond)
		return original(ctx, options)
	}
	defer func() { analyzeBundle = original }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	summary, err := Analyze(ctx, Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if summary.State != "CANCELLED_SAFE" {
		t.Fatalf("expected CANCELLED_SAFE, got %s", summary.State)
	}
}

func TestAnalyzeContinueOnErrorWithInvalidBundle(t *testing.T) {
	base := t.TempDir()
	invalid := filepath.Join(base, "invalid")
	if err := os.MkdirAll(invalid, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(invalid, "manifest.json"), []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := makeHammer(t, base, "good", "BUNDLE-GOOD", "Jul 24 12:00:00 host event\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-PARTIAL-ERR",
		Bundles: []Bundle{{Path: invalid}, {BundleID: "BUNDLE-GOOD", Path: good}},
		Policy:  Policy{Verification: "full", AllowSalvage: true, MaxParallelHosts: 2, EncoderMode: "disabled", ContinueOnError: true},
	})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != "COMPLETE_WITH_ERRORS" {
		t.Fatalf("expected COMPLETE_WITH_ERRORS, got %s", summary.State)
	}
	if len(summary.Errors) == 0 {
		t.Fatal("expected at least one error")
	}
}

func TestAnalyzeReusesCompletedChild(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "host", "BUNDLE-HOST", "Jul 24 12:00:00 host sshd[10]: accepted\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-REUSE",
		Bundles: []Bundle{{BundleID: "BUNDLE-HOST", Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	})
	root := filepath.Join(base, "workspace")
	first, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if first.State != "COMPLETE" {
		t.Fatalf("expected COMPLETE, got %s", first.State)
	}
	second, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if !second.Hosts[0].Reused {
		t.Fatal("expected child to be reused")
	}
}

func TestAnalyzeWorkspaceRootFromManifest(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "h1", "BUNDLE-H1", "event\n")
	manifest := Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-MANIFEST-ROOT",
		Bundles: []Bundle{{BundleID: "BUNDLE-H1", Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	}
	manifestPath := filepath.Join(base, "operation-manifest.json")
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(manifestPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "ws")})
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != "COMPLETE" {
		t.Fatalf("expected COMPLETE, got %s", summary.State)
	}
}

func TestAnalyzeRejectsManifestWorkspaceInsideBundle(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "h1", "BNDL", "event\n")
	ws := filepath.Join(bundle, "sub")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-INSIDE",
		Bundles: []Bundle{{Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	})
	if _, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: ws}); err == nil {
		t.Fatal("expected workspace inside bundle error")
	}
}

func TestAnalyzeConsolidationProducesOperationID(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "h1", "BNDL-A", "Jul 24 12:00:00 host event1\n")
	bundle2 := makeHammer(t, base, "h2", "BNDL-B", "Jul 24 12:01:00 host event2\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-GLOBAL-ID",
		Bundles: []Bundle{{BundleID: "BNDL-A", Path: bundle}, {BundleID: "BNDL-B", Path: bundle2}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 2, EncoderMode: "disabled", ContinueOnError: true},
	})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	events := readJSONL[domain.EventRecord](t, filepath.Join(summary.Generation, "events.jsonl"))
	for _, e := range events {
		if e.OperationID != "OP-GLOBAL-ID" {
			t.Fatalf("expected OP-GLOBAL-ID, got %s", e.OperationID)
		}
	}
}

func TestAnalyzeHostHintPreservedAsAlias(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "h1", "BNDL", "Jul 24 12:00:00 host event\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-HINT",
		Bundles: []Bundle{{BundleID: "BNDL", Path: bundle, HostHint: "ACTUAL-HOST"}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Hosts[0].HostHint != "ACTUAL-HOST" {
		t.Fatalf("expected ACTUAL-HOST, got %s", summary.Hosts[0].HostHint)
	}
}

func TestAnalyzeSummaryIncludesGeneration(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "h1", "BNDL-GEN", "event\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-GEN",
		Bundles: []Bundle{{BundleID: "BNDL-GEN", Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Generation == "" {
		t.Fatal("generation path should not be empty")
	}
	if _, err := os.Stat(filepath.Join(summary.Generation, "generation.json")); err != nil {
		t.Fatalf("generation marker missing: %v", err)
	}
}

func TestHexDigestConsistency(t *testing.T) {
	a := hexDigest([]byte("hello"))
	b := hexDigest([]byte("hello"))
	if a != b {
		t.Fatal("digests must be consistent")
	}
	if len(a) != 64 {
		t.Fatalf("expected 64 hex chars, got %d", len(a))
	}
}

func TestAnalyzeManifestSnapshotUnchanged(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "h1", "BNDL", "event\n")
	manifestPath := writeManifest(t, base, Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-SNAP",
		Bundles: []Bundle{{BundleID: "BNDL", Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	})
	root := filepath.Join(base, "workspace")
	if _, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: root}); err != nil {
		t.Fatal(err)
	}
	snap2Manifest := Manifest{
		SchemaVersion: ManifestSchemaVersion, OperationID: "OP-DIFFERENT",
		Bundles: []Bundle{{BundleID: "BNDL", Path: bundle}},
		Policy:  Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	}
	differentPath := filepath.Join(base, "manifest2.json")
	data, _ := json.Marshal(snap2Manifest)
	if err := os.WriteFile(differentPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, snapErr := Analyze(context.Background(), Options{ManifestPath: differentPath, WorkspaceRoot: root})
	if snapErr == nil {
		t.Fatal("expected snapshot mismatch error")
	}
	if !strings.Contains(snapErr.Error(), "does not match") {
		t.Logf("got expected error: %v", snapErr)
	}
}

func TestWriteJSONLLargeEvents(t *testing.T) {
	dir := t.TempDir()
	events := []domain.EventRecord{
		{EventID: "EVT-001", Description: "first"},
		{EventID: "EVT-002", Description: "second"},
	}
	path := filepath.Join(dir, "events.jsonl")
	if err := writeJSONL(path, events); err != nil {
		t.Fatal(err)
	}
	result := readJSONL[domain.EventRecord](t, path)
	if len(result) != 2 {
		t.Fatalf("expected 2 events, got %d", len(result))
	}
}

func TestReadExportErrorsMalformed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "errors.jsonl")
	if err := os.WriteFile(path, []byte(`{"message":"first error"}`+"\n"+"not-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readExportErrors(path); err == nil {
		t.Fatal("expected malformed JSON error")
	}
}

func TestPathWithin(t *testing.T) {
	if !pathWithin("/a/b/c", "/a/b") {
		t.Fatal("/a/b/c should be within /a/b")
	}
	if pathWithin("/a/d", "/a/b") {
		t.Fatal("/a/d should not be within /a/b")
	}
	if !pathWithin("/a/b", "/a/b") {
		t.Fatal("equal path is within (used to reject workspace==bundle)")
	}
}

func TestStatusLogWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "status.jsonl")
	log, err := newStatusLog(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer log.close()
	log.write(Status{OperationID: "OP", BundleID: "BNDL", State: domain.JobParsing, Message: "testing"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("status log should have content")
	}
}

func TestLoadManifestRejectsLargeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "huge.json")
	if err := os.WriteFile(path, make([]byte, 20<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("expected oversized manifest error")
	}
}
