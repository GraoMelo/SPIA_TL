package operation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateManifest_ExtraBranches(t *testing.T) {
	base := t.TempDir()

	bundleDir := filepath.Join(base, "bundle")
	if err := os.MkdirAll(bundleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	regularFile := filepath.Join(base, "regular.txt")
	if err := os.WriteFile(regularFile, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}

	build := func(mods ...func(*Manifest)) Manifest {
		m := Manifest{
			SchemaVersion: ManifestSchemaVersion,
			OperationID:   "OP-EXTRA",
			Bundles:       []Bundle{{BundleID: "BNDL", Path: bundleDir, HostHint: "HOST"}},
			Policy:        Policy{Verification: "full", MaxParallelHosts: 2, EncoderMode: "disabled"},
		}
		for _, mod := range mods {
			mod(&m)
		}
		return m
	}

	tests := []struct {
		name    string
		modify  func(*Manifest)
		wantErr string
	}{
		{
			name: "BundleIDExceeds200",
			modify: func(m *Manifest) {
				m.Bundles[0].BundleID = strings.Repeat("a", 201)
			},
			wantErr: "bundle_id exceeds 200 characters",
		},
		{
			name: "HostHintExceeds200",
			modify: func(m *Manifest) {
				m.Bundles[0].HostHint = strings.Repeat("a", 201)
			},
			wantErr: "host_hint exceeds 200 characters",
		},
		{
			name: "PathExceeds4096",
			modify: func(m *Manifest) {
				m.Bundles[0].Path = strings.Repeat("a", 4097)
			},
			wantErr: "bundles[0].path is invalid",
		},
		{
			name: "RegularFileAsPath",
			modify: func(m *Manifest) {
				m.Bundles[0].Path = regularFile
			},
			wantErr: "",
		},
		{
			name: "NonExistentPath",
			modify: func(m *Manifest) {
				m.Bundles[0].Path = filepath.Join(base, "nonexistent")
			},
			wantErr: "bundles[0].path",
		},
		{
			name: "DuplicateBundleID",
			modify: func(m *Manifest) {
				m.Bundles = []Bundle{
					{BundleID: "SAME", Path: bundleDir},
					{BundleID: "same", Path: regularFile},
				}
			},
			wantErr: "duplicate bundle_id",
		},
		{
			name: "DuplicateHostHint",
			modify: func(m *Manifest) {
				m.Bundles = []Bundle{
					{HostHint: "HINT", Path: bundleDir},
					{HostHint: "hint", Path: regularFile},
				}
			},
			wantErr: "duplicate host_hint",
		},
		{
			name: "MaxParallelHostsZero",
			modify: func(m *Manifest) {
				m.Policy.MaxParallelHosts = 0
			},
			wantErr: "policy.max_parallel_hosts must be between 1 and 128",
		},
		{
			name: "MaxParallelHostsTooLarge",
			modify: func(m *Manifest) {
				m.Policy.MaxParallelHosts = 200
			},
			wantErr: "policy.max_parallel_hosts must be between 1 and 128",
		},
		{
			name: "InvalidEncoderMode",
			modify: func(m *Manifest) {
				m.Policy.EncoderMode = "none"
			},
			wantErr: "policy.encoder_mode must be disabled or selected_only",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := build(tt.modify)
			err := validateManifest(&m, base)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
				}
			}
		})
	}
}

func TestValidateManifest_RelativeWorkspaceRoot(t *testing.T) {
	base := t.TempDir()
	bundleDir := filepath.Join(base, "bundle")
	if err := os.MkdirAll(bundleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := Manifest{
		SchemaVersion: ManifestSchemaVersion,
		OperationID:   "OP-ROOT",
		Bundles:       []Bundle{{Path: bundleDir}},
		WorkspaceRoot: "relative/path",
		Policy:        Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"},
	}
	if err := validateManifest(&m, base); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !filepath.IsAbs(m.WorkspaceRoot) {
		t.Fatal("relative workspace_root should have been resolved to absolute")
	}
}

func TestValidSHA256_NonHexChars(t *testing.T) {
	s := "zz" + strings.Repeat("0", 62)
	if validSHA256(s) {
		t.Fatal("expected false for string with non-hex characters")
	}
	allHex := strings.Repeat("a", 64)
	if !validSHA256(allHex) {
		t.Fatal("expected true for valid 64-char hex string")
	}
}

func TestWriteSummary(t *testing.T) {
	dir := t.TempDir()
	summary := Summary{
		SchemaVersion: "sepia-operation-summary-v1",
		OperationID:   "OP-WRITE",
		State:         "COMPLETE",
	}
	if err := writeSummary(dir, summary); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "summary.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("summary.json not created: %v", err)
	}
}

func TestNewStatusLog_NonExistentDir(t *testing.T) {
	_, err := newStatusLog(filepath.Join(t.TempDir(), "sub", "status.jsonl"), nil)
	if err == nil {
		t.Fatal("expected error for non-existent parent directory")
	}
}

func TestHashFile_NonExistent(t *testing.T) {
	_, err := hashFile(filepath.Join(t.TempDir(), "nonexistent"))
	if err == nil {
		t.Fatal("expected error for non-existent file")
	}
}

func TestInitialize_InvalidSnapshot(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	snapshotPath := filepath.Join(root, "manifest.snapshot.json")
	if err := os.WriteFile(snapshotPath, []byte("{invalid json}"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{
		SchemaVersion: ManifestSchemaVersion,
		OperationID:   "OP-INIT",
	}
	_, err := initialize(root, manifest)
	if err == nil || !strings.Contains(err.Error(), "invalid existing manifest snapshot") {
		t.Fatalf("expected invalid snapshot error, got %v", err)
	}
}
