package operation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/domain"
)

func TestAnalyzeTwoBundlesConcurrentConsolidatedAndResumable(t *testing.T) {
	base := t.TempDir()
	one := makeHammer(t, base, "one", "BUNDLE-ONE", "Jul 24 12:00:00 host sshd[10]: accepted login for alice\n")
	two := makeHammer(t, base, "two", "BUNDLE-TWO", "Jul 24 12:01:00 host sudo[11]: alice ran id\n")
	manifestPath := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP-MULTI", Bundles: []Bundle{{BundleID: "BUNDLE-ONE", Path: one, HostHint: "HOST-A"}, {BundleID: "BUNDLE-TWO", Path: two, HostHint: "HOST-B"}}, Policy: Policy{Verification: "full", MaxParallelHosts: 2, EncoderMode: "disabled", ContinueOnError: true}})
	root := filepath.Join(base, "workspace")

	original := analyzeBundle
	defer func() { analyzeBundle = original }()
	var mu sync.Mutex
	current, peak := 0, 0
	analyzeBundle = func(ctx context.Context, options app.AnalyzeOptions) (app.AnalyzeResult, error) {
		mu.Lock()
		current++
		if current > peak {
			peak = current
		}
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		result, err := original(ctx, options)
		mu.Lock()
		current--
		mu.Unlock()
		return result, err
	}
	first, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if peak != 2 {
		t.Fatalf("peak child concurrency = %d, want 2", peak)
	}
	if first.State != "COMPLETE" || len(first.Hosts) != 2 || first.Events != 2 {
		t.Fatalf("unexpected summary: %+v", first)
	}
	ids := map[string]bool{}
	events := readJSONL[domain.EventRecord](t, filepath.Join(first.Generation, "events.jsonl"))
	for _, event := range events {
		if event.OperationID != "OP-MULTI" {
			t.Fatalf("global operation ID = %q", event.OperationID)
		}
		if ids[event.EventID] {
			t.Fatalf("duplicate event ID %s", event.EventID)
		}
		ids[event.EventID] = true
	}
	second, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if second.Generation != first.Generation || !second.Hosts[0].Reused || !second.Hosts[1].Reused {
		t.Fatalf("operation was not reused: %+v", second)
	}
}

func TestContinueOnErrorConsolidatesValidHost(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(base, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{"version":"broken"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	good := makeHammer(t, base, "good", "BUNDLE-GOOD", "Jul 24 12:00:00 host sshd[10]: accepted login for bob\n")
	manifestPath := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP-PARTIAL", Bundles: []Bundle{{Path: bad}, {BundleID: "BUNDLE-GOOD", Path: good}}, Policy: Policy{Verification: "full", AllowSalvage: true, MaxParallelHosts: 1, EncoderMode: "disabled", ContinueOnError: true}})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != "COMPLETE_WITH_ERRORS" || len(summary.Errors) == 0 || summary.Events != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestStopOnErrorDoesNotStartFollowingHost(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(base, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	good := makeHammer(t, base, "good", "BUNDLE-GOOD", "Jul 24 12:00:00 host event\n")
	manifestPath := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP-STOP", Bundles: []Bundle{{Path: bad}, {Path: good}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled", ContinueOnError: false}})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err == nil {
		t.Fatal("expected operation failure")
	}
	if len(summary.Hosts) != 2 || summary.Hosts[1].Error != "not started: operation cancelled" {
		t.Fatalf("unexpected stopped operation: %+v", summary)
	}
}

func TestManifestRejectsDuplicatePathsAndInvalidHash(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "one", "BUNDLE", "event\n")
	manifest := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: bundle}, {Path: bundle, ExpectedSHA256: "no"}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}}
	path := writeManifest(t, base, manifest)
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("expected invalid manifest")
	}
}

func TestManifestRequiresBooleanPolicyFields(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "one", "BUNDLE", "event\n")
	path := filepath.Join(base, "operation-manifest.json")
	data := []byte(`{"schema_version":"sepia-operation-manifest-v1","operation_id":"OP","bundles":[{"path":` + mustJSON(t, bundle) + `}],"policy":{"verification":"full","max_parallel_hosts":1,"encoder_mode":"disabled"}}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("expected missing policy boolean rejection")
	}
}

func makeHammer(t *testing.T, base, name, bundleID, syslog string) string {
	t.Helper()
	root := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Join(root, "rootfs", "var", "log"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"version": "1.0", "case_id": "CASE-" + name, "profile": "test", "resource_intensity": "low", "bundle_id": bundleID, "collection_summary": map[string]any{"total_artifacts": 1, "total_bytes": len(syslog), "families": []string{}}}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rootfs", "var", "log", "syslog"), []byte(syslog), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeManifest(t *testing.T, base string, manifest Manifest) string {
	t.Helper()
	path := filepath.Join(base, "operation-manifest.json")
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readJSONL[T any](t *testing.T, path string) []T {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	var values []T
	for decoder.More() {
		var value T
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
		values = append(values, value)
	}
	return values
}
