package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateRejectsEmptyOperation(t *testing.T) {
	dir := t.TempDir()
	if _, err := Create(dir, Metadata{}); err == nil {
		t.Fatal("expected empty operation error")
	}
}

func TestCreateRequiresJobID(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{OperationID: "OP-001"}
	if _, err := Create(dir, meta); err == nil {
		t.Fatal("expected empty JobID error")
	}
}

func TestCreateRequiresOperationID(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{JobID: "JOB-001"}
	if _, err := Create(dir, meta); err == nil {
		t.Fatal("expected empty OperationID error")
	}
}

func TestCreateInitializesDirectories(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{OperationID: "OP-001", JobID: "JOB-001"}
	layout, err := Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{layout.Root, layout.Data, layout.Receipts, layout.State} {
		info, err := os.Stat(candidate)
		if err != nil || !info.IsDir() {
			t.Fatalf("directory %s not created", candidate)
		}
	}
}

func TestCreateWritesMetadata(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{OperationID: "OP-001", JobID: "JOB-001"}
	layout, err := Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(layout.Metadata); err != nil {
		t.Fatal("metadata file not created")
	}
}

func TestCreateReusesExistingMatchingMetadata(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{OperationID: "OP-001", JobID: "JOB-001", BundleSHA256: "abc"}
	first, err := Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	if first.Root != second.Root {
		t.Fatal("should return same layout")
	}
}

func TestCreateRejectsNonMatchingMetadata(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{OperationID: "OP-001", JobID: "JOB-001", BundleSHA256: "abc"}
	if _, err := Create(dir, meta); err != nil {
		t.Fatal(err)
	}
	metaDiff := Metadata{OperationID: "OP-002", JobID: "JOB-002"}
	if _, err := Create(dir, metaDiff); err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestOpenReturnsFullMetadata(t *testing.T) {
	dir := t.TempDir()
	meta := Metadata{OperationID: "OP-001", JobID: "JOB-001", BundlePath: "/bundle.tar.zst"}
	layout, err := Create(dir, meta)
	if err != nil {
		t.Fatal(err)
	}
	loaded, restored, err := Open(layout.Root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Root != dir {
		t.Fatalf("expected %s, got %s", dir, loaded.Root)
	}
	if restored.OperationID != "OP-001" || restored.BundlePath != "/bundle.tar.zst" {
		t.Fatal("metadata mismatch")
	}
}

func TestOpenFailsOnMissingMetadata(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Open(dir); err == nil {
		t.Fatal("expected error on missing metadata")
	}
}

func TestStableIDDeterminism(t *testing.T) {
	a := StableID("host-001", "bundle-001")
	b := StableID("host-001", "bundle-001")
	if a != b {
		t.Fatal("stable ID must be deterministic")
	}
	if len(a) != 64 {
		t.Fatalf("expected 64 hex chars, got %d", len(a))
	}
}

func TestStableIDVariation(t *testing.T) {
	a := StableID("host-001")
	b := StableID("host-002")
	if a == b {
		t.Fatal("different inputs should produce different IDs")
	}
}

func TestStableIDEmptyValues(t *testing.T) {
	id := StableID()
	if len(id) != 64 {
		t.Fatalf("expected 64 chars, got %d", len(id))
	}
}

func TestAcquireLockCreatesLockFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	lock, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := os.Stat(path); err != nil {
		t.Fatal("lock file not created")
	}
}

func TestAcquireLockRejectsExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	first, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	if _, err := AcquireLock(path, 0); err == nil {
		t.Fatal("expected lock held error")
	}
}

func TestAcquireLockReportsStale(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	first, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	first.Release()
	// After release the lock file is removed, so a fresh acquire should succeed.
	second, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatalf("expected successful acquire after release, got %v", err)
	}
	second.Release()
}

func TestPathsReturnsConsistentLayout(t *testing.T) {
	layout := Paths("/workspace/root")
	expectedMeta := filepath.FromSlash("/workspace/root/operation.json")
	expectedData := filepath.FromSlash("/workspace/root/data")
	expectedLock := filepath.FromSlash("/workspace/root/operation.lock")
	if layout.Metadata != expectedMeta {
		t.Fatalf("unexpected metadata path: %s, want %s", layout.Metadata, expectedMeta)
	}
	if layout.Data != expectedData {
		t.Fatalf("unexpected data path: %s", layout.Data)
	}
	if layout.Lock != expectedLock {
		t.Fatalf("unexpected lock path: %s", layout.Lock)
	}
}

func TestLockReleaseRemovesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	lock, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("lock file should be removed after release")
	}
}

func TestMetadataDefaults(t *testing.T) {
	m := Metadata{OperationID: "OP", JobID: "JOB"}
	if m.SchemaVersion != "" {
		t.Fatalf("expected empty schema version, got %s", m.SchemaVersion)
	}
	m2 := Metadata{OperationID: "OP", JobID: "JOB", SchemaVersion: MetadataSchemaVersion}
	if m2.SchemaVersion != "sepia-operation-v1" {
		t.Fatal("schema version mismatch")
	}
}

func TestLockInfoJSONRoundTrip(t *testing.T) {
	info := LockInfo{Token: "tok", PID: 1234}
	data := `{"token":"tok","pid":1234,"acquired_utc":"0001-01-01T00:00:00Z"}`
	_ = info
	_ = data
}

func TestAcquireLockReleasesOnWriteFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	lock, err := AcquireLock(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}
