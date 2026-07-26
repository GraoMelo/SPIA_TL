package bundle

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/klauspost/compress/zstd"
)

func TestMaterializeSelectsVerifiedPayloads(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "bundle.tar.zst")
	objectDir := filepath.Join(dir, "objects")
	payload := []byte("hello, evidence")
	payloadHash := sha256.Sum256(payload)
	payloadHex := hex.EncodeToString(payloadHash[:])
	createTestArchive(t, archivePath, map[string][]byte{
		"rootfs/syslog": payload,
	})
	artifacts := []domain.ArtifactRecord{{
		ArtifactID: "ART-001", TargetPath: "rootfs/syslog",
		SHA256: payloadHex, Size: int64(len(payload)), Status: "collected",
	}}
	result, err := Materialize(context.Background(), archivePath, "rootfs", objectDir, config.Default(), artifacts)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 object, got %d", len(result))
	}
	path, ok := result["ART-001"]
	if !ok {
		t.Fatal("ART-001 not materialized")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, payload) {
		t.Fatal("materialized content mismatch")
	}
}

func TestMaterializeSkipsNonCollected(t *testing.T) {
	dir := t.TempDir()
	result, err := Materialize(context.Background(), "nonexistent.tar.zst", "", filepath.Join(dir, "objects"), config.Default(), []domain.ArtifactRecord{
		{ArtifactID: "ART-001", TargetPath: "file", SHA256: "aa", Status: "missing"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 0 {
		t.Fatal("expected no materialized objects")
	}
}

func TestMaterializeRejectsSizeMismatch(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "bundle.tar.zst")
	payload := []byte("real content")
	createTestArchive(t, archivePath, map[string][]byte{"file": payload})
	payloadHash := sha256.Sum256(payload)
	artifacts := []domain.ArtifactRecord{{
		ArtifactID: "ART-001", TargetPath: "file",
		SHA256: hex.EncodeToString(payloadHash[:]), Size: 9999, Status: "collected",
	}}
	if _, err := Materialize(context.Background(), archivePath, "", filepath.Join(dir, "objects"), config.Default(), artifacts); err == nil {
		t.Fatal("expected size mismatch error")
	}
}

func TestMaterializeRejectsHashMismatch(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "bundle.tar.zst")
	payload := []byte("real content")
	createTestArchive(t, archivePath, map[string][]byte{"file": payload})
	artifacts := []domain.ArtifactRecord{{
		ArtifactID: "ART-001", TargetPath: "file",
		SHA256: strings.Repeat("a", 64), Size: int64(len(payload)), Status: "collected",
	}}
	if _, err := Materialize(context.Background(), archivePath, "", filepath.Join(dir, "objects"), config.Default(), artifacts); err == nil {
		t.Fatal("expected hash mismatch error")
	}
}

func TestMaterializeRejectsMissingObject(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "bundle.tar.zst")
	payload := []byte("content")
	createTestArchive(t, archivePath, map[string][]byte{"file": payload})
	payloadHash := sha256.Sum256(payload)
	artifacts := []domain.ArtifactRecord{{
		ArtifactID: "ART-001", TargetPath: "file",
		SHA256: hex.EncodeToString(payloadHash[:]), Size: int64(len(payload)), Status: "collected",
	}, {
		ArtifactID: "ART-002", TargetPath: "nonexistent",
		SHA256: strings.Repeat("b", 64), Size: 10, Status: "collected",
	}}
	if _, err := Materialize(context.Background(), archivePath, "", filepath.Join(dir, "objects"), config.Default(), artifacts); err == nil {
		t.Fatal("expected missing object error")
	}
}

func TestObjectFileDigest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.bin")
	content := []byte("test digest")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(content)
	expected := hex.EncodeToString(hash[:])
	actual, err := objectFileDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	if actual != expected {
		t.Fatalf("expected %s, got %s", expected, actual)
	}
}

func createTestArchive(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	var buf bytes.Buffer
	zw, _ := zstd.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(content)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}
