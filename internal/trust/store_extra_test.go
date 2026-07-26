package trust

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestObserve_EmptyKeyID(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	_, err := store.Observe("", []byte("key"))
	if err == nil {
		t.Fatal("expected error for empty keyID")
	}
}

func TestObserve_EmptyKey(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	_, err := store.Observe("keyID", nil)
	if err == nil {
		t.Fatal("expected error for nil key")
	}

	_, err = store.Observe("keyID", []byte{})
	if err == nil {
		t.Fatal("expected error for empty key slice")
	}
}

func TestObserve_EmptyDir(t *testing.T) {
	store := Store{Dir: ""}
	_, err := store.Observe("keyID", []byte("key"))
	if err == nil {
		t.Fatal("expected error for empty Dir")
	}
}

func TestObserve_NonExistentDirCreated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nonexistent", "subdir")
	store := Store{Dir: dir}
	state, err := store.Observe("newkey", []byte("material"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state != domain.TrustTOFUNew {
		t.Fatalf("expected TrustTOFUNew, got %s", state)
	}
	state, err = store.Observe("newkey", []byte("material"))
	if err != nil {
		t.Fatalf("second observe error: %v", err)
	}
	if state != domain.TrustTOFUTrusted {
		t.Fatalf("expected TrustTOFUTrusted, got %s", state)
	}
}

func TestReadRecord_CorruptedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "corrupt.json")
	if err := os.WriteFile(path, []byte("not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := readRecord(path)
	if err == nil {
		t.Fatal("expected error for corrupted JSON")
	}
}

func TestReadRecord_MissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nonexistent.json")
	_, err := readRecord(path)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	if !os.IsNotExist(err) {
		t.Fatalf("expected IsNotExist error, got %v", err)
	}
}

func TestCompare_InvalidBase64(t *testing.T) {
	record := Record{
		KeyID:     "test",
		PublicKey: "not-base64!!!",
	}
	_, err := compare(record, "test", []byte("key"))
	if err == nil {
		t.Fatal("expected error for invalid base64")
	}
}

func TestCompare_KeyIDMismatch(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	record := Record{
		KeyID:     "original-key",
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	}
	state, err := compare(record, "different-key", pub)
	if err == nil {
		t.Fatal("expected conflict error")
	}
	if state != domain.TrustTOFUConflict {
		t.Fatalf("expected TrustTOFUConflict, got %s", state)
	}
}

func TestCompare_KeyMaterialMismatch(t *testing.T) {
	pub1, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub2, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	record := Record{
		KeyID:     "same-key",
		PublicKey: base64.StdEncoding.EncodeToString(pub1),
	}
	state, err := compare(record, "same-key", pub2)
	if err == nil {
		t.Fatal("expected conflict error")
	}
	if state != domain.TrustTOFUConflict {
		t.Fatalf("expected TrustTOFUConflict, got %s", state)
	}
}

func TestCompare_ValidKeys(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyID := "ed25519-test"
	record := Record{
		KeyID:     keyID,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	}
	state, err := compare(record, keyID, pub)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state != domain.TrustTOFUTrusted {
		t.Fatalf("expected TrustTOFUTrusted, got %s", state)
	}
}

func TestWriteRecordAtomic_LinkErrorOnDuplicate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.json")
	record := Record{
		KeyID:     "dup-test",
		PublicKey: base64.StdEncoding.EncodeToString([]byte("some-key-material")),
	}
	if err := writeRecordAtomic(path, record); err != nil {
		t.Fatalf("first write should succeed: %v", err)
	}
	if err := writeRecordAtomic(path, record); err == nil {
		t.Fatal("expected Link error on duplicate write")
	}
}

func TestObserve_ReadRecordErrorOnInvalidDir(t *testing.T) {
	dir := t.TempDir()
	fileDir := filepath.Join(dir, "file_not_dir")
	if err := os.WriteFile(fileDir, []byte("i am a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := Store{Dir: fileDir}
	_, err := store.Observe("key", []byte("material"))
	if err == nil {
		t.Fatal("expected error when Dir is a file, not a directory")
	}
}
