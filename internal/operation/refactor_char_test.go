package operation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

// Characterization tests for validateManifest, Analyze and consolidate.
// These freeze exact error messages, validation order and result ordering.

func TestCharValidateManifestExactMessages(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "bundle")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	valid := func() Manifest {
		return Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: dir}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}}
	}
	cases := []struct {
		name    string
		change  func(*Manifest)
		wantErr string
	}{
		{"schema", func(m *Manifest) { m.SchemaVersion = "old" }, `schema_version must be "sepia-operation-manifest-v1"`},
		{"operation id blank", func(m *Manifest) { m.OperationID = " " }, "operation_id must contain 1 to 200 characters"},
		{"operation id too long", func(m *Manifest) { m.OperationID = strings.Repeat("a", 201) }, "operation_id must contain 1 to 200 characters"},
		{"bundles empty", func(m *Manifest) { m.Bundles = nil }, "bundles must contain 1 to 10000 entries"},
		{"bundles too many", func(m *Manifest) {
			m.Bundles = make([]Bundle, 10001)
			for i := range m.Bundles {
				m.Bundles[i].Path = dir
			}
		}, "bundles must contain 1 to 10000 entries"},
		{"verification", func(m *Manifest) { m.Policy.Verification = "none" }, "policy.verification must be full"},
		{"max parallel zero", func(m *Manifest) { m.Policy.MaxParallelHosts = 0 }, "policy.max_parallel_hosts must be between 1 and 128"},
		{"max parallel high", func(m *Manifest) { m.Policy.MaxParallelHosts = 200 }, "policy.max_parallel_hosts must be between 1 and 128"},
		{"encoder mode", func(m *Manifest) { m.Policy.EncoderMode = "none" }, "policy.encoder_mode must be disabled or selected_only"},
		{"path empty", func(m *Manifest) { m.Bundles[0].Path = "" }, "bundles[0].path is invalid"},
		{"path too long", func(m *Manifest) { m.Bundles[0].Path = strings.Repeat("a", 4097) }, "bundles[0].path is invalid"},
		{"bundle id too long", func(m *Manifest) { m.Bundles[0].BundleID = strings.Repeat("a", 201) }, "bundles[0].bundle_id exceeds 200 characters"},
		{"host hint too long", func(m *Manifest) { m.Bundles[0].HostHint = strings.Repeat("a", 201) }, "bundles[0].host_hint exceeds 200 characters"},
		{"expected sha256 invalid", func(m *Manifest) { m.Bundles[0].ExpectedSHA256 = "zz" }, "bundles[0].expected_sha256 is invalid"},
		{"stat failure", func(m *Manifest) { m.Bundles[0].Path = filepath.Join(base, "missing") }, "bundles[0].path"},
		{"duplicate path", func(m *Manifest) {
			m.Bundles = append(m.Bundles, Bundle{Path: dir})
		}, fmt.Sprintf(`duplicate bundle path %q`, dir)},
		{"duplicate bundle id", func(m *Manifest) {
			m.Bundles[0].BundleID = "SAME"
			m.Bundles = append(m.Bundles, Bundle{BundleID: "same", Path: file})
		}, `duplicate bundle_id "same"`},
		{"duplicate host hint", func(m *Manifest) {
			m.Bundles[0].HostHint = "HINT"
			m.Bundles = append(m.Bundles, Bundle{HostHint: "hint", Path: file})
		}, `duplicate host_hint "hint"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := valid()
			tc.change(&m)
			err := validateManifest(&m, base)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("want error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestCharValidateManifestOrdering(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "bundle")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Run("schema checked before bundles", func(t *testing.T) {
		m := Manifest{SchemaVersion: "old", OperationID: "", Bundles: nil}
		err := validateManifest(&m, base)
		if err == nil || err.Error() != `schema_version must be "sepia-operation-manifest-v1"` {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("operation id before bundles", func(t *testing.T) {
		m := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: " ", Bundles: nil}
		err := validateManifest(&m, base)
		if err == nil || err.Error() != "operation_id must contain 1 to 200 characters" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("bundles before policy", func(t *testing.T) {
		m := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: nil, Policy: Policy{Verification: "none"}}
		err := validateManifest(&m, base)
		if err == nil || err.Error() != "bundles must contain 1 to 10000 entries" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("policy before bundle fields", func(t *testing.T) {
		m := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: "x"}}, Policy: Policy{Verification: "none"}}
		err := validateManifest(&m, base)
		if err == nil || err.Error() != "policy.verification must be full" {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("path resolved before bundle_id duplicate check", func(t *testing.T) {
		m := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{BundleID: "B", Path: "bundle"}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}}
		if err := validateManifest(&m, base); err != nil {
			t.Fatal(err)
		}
		if m.Bundles[0].Path != dir {
			t.Fatalf("path = %q, want %q", m.Bundles[0].Path, dir)
		}
	})
}

func TestCharAnalyzeWorkspaceMessages(t *testing.T) {
	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "BUNDLE", "event\n")
	manifestPath := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: bundle}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}})

	t.Run("workspace required", func(t *testing.T) {
		summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath})
		if err == nil || err.Error() != "workspace is required in --workspace or workspace_root" {
			t.Fatalf("err = %v summary = %+v", err, summary)
		}
	})
	t.Run("workspace inside bundle", func(t *testing.T) {
		_, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(bundle, "workspace")})
		if err == nil || !strings.Contains(err.Error(), "workspace must not be inside bundles[0].path") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestCharAnalyzeContinueOnErrorErrorOrdering(t *testing.T) {
	base := t.TempDir()
	bad := filepath.Join(base, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{"version":"broken"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	good := makeHammer(t, base, "good", "BUNDLE-GOOD", "Jul 24 12:00:00 host sshd[10]: accepted login for bob\n")
	manifestPath := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP-ORDER", Bundles: []Bundle{{Path: bad}, {BundleID: "BUNDLE-GOOD", Path: good}}, Policy: Policy{Verification: "full", AllowSalvage: true, MaxParallelHosts: 1, EncoderMode: "disabled", ContinueOnError: true}})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != "COMPLETE_WITH_ERRORS" {
		t.Fatalf("state = %s", summary.State)
	}
	if len(summary.Hosts) != 2 || summary.Hosts[0].Index != 0 || summary.Hosts[1].Index != 1 {
		t.Fatalf("hosts = %+v", summary.Hosts)
	}
	if len(summary.Errors) == 0 || !strings.Contains(summary.Errors[0], "bundle[0] ") {
		t.Fatalf("errors = %+v", summary.Errors)
	}
	if summary.Events != 1 {
		t.Fatalf("events = %d", summary.Events)
	}
}

func TestCharConsolidateDuplicateEventMessageAndOrdering(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data", "events")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := jsonMarshal(domain.EventRecord{EventID: "EVT-DUP"})
	if err := os.WriteFile(filepath.Join(dataDir, "part-1.jsonl"), append(append(data, '\n'), append(data, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	summary := Summary{Workspace: root, Hosts: []HostSummary{{State: domain.JobComplete, Workspace: root}}}
	err := consolidate(context.Background(), Manifest{OperationID: "OP"}, &summary)
	if err == nil || err.Error() != "duplicate global event_id EVT-DUP" {
		t.Fatalf("err = %v", err)
	}
}

func TestCharConsolidateGenerationReuseCounts(t *testing.T) {
	root := t.TempDir()
	manifest := Manifest{OperationID: "OP-GEN-CHAR"}
	summary := Summary{Workspace: root, Errors: []string{"pre-existing"}}
	if err := consolidate(context.Background(), manifest, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Generation == "" {
		t.Fatal("generation not set")
	}
	if summary.Events != 0 || summary.Decisions != 0 || summary.Episodes != 0 || summary.Insights != 0 {
		t.Fatalf("counts = %+v", summary)
	}
	if len(summary.Errors) != 1 || summary.Errors[0] != "pre-existing" {
		t.Fatalf("errors = %+v", summary.Errors)
	}
	reused := Summary{Workspace: root, CreatedAtUTC: summary.CreatedAtUTC, Errors: []string{"pre-existing"}}
	if err := consolidate(context.Background(), manifest, &reused); err != nil {
		t.Fatal(err)
	}
	if reused.Generation != summary.Generation {
		t.Fatalf("reused generation = %q, want %q", reused.Generation, summary.Generation)
	}
	if len(reused.Exports) == 0 {
		t.Fatal("reused exports not loaded")
	}
}

func jsonMarshal(value any) []byte {
	data, _ := json.Marshal(value)
	return data
}
