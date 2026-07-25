package parser

import (
	"context"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestManifestFilesystemMetadataProducesEvent(t *testing.T) {
	modTime := time.Date(2026, 7, 24, 12, 0, 0, 0, time.UTC)
	var events []RawEvent
	artifact := domain.ArtifactRecord{
		ArtifactID: "ART-001", OriginalPath: "/var/log/syslog", Size: 4096,
		SHA256: "abc123def456", Status: "collected", VerificationState: "verified",
		Metadata: map[string]any{"mod_time": modTime.Format(time.RFC3339Nano), "mode": "0644"},
	}
	if err := ManifestFilesystemMetadata(context.Background(), artifact, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	e := events[0]
	if e.ArtifactType != "filesystem" || e.EventType != "file_metadata" {
		t.Fatalf("unexpected event type: %s/%s", e.ArtifactType, e.EventType)
	}
	if e.FilePath != "/var/log/syslog" {
		t.Fatalf("expected /var/log/syslog, got %s", e.FilePath)
	}
	if e.Timestamp == nil || !e.Timestamp.Equal(modTime) {
		t.Fatal("timestamp mismatch")
	}
	if e.Extensions["mode"] != "0644" {
		t.Fatalf("expected mode 0644, got %s", e.Extensions["mode"])
	}
	if e.Extensions["size"] != "4096" {
		t.Fatalf("expected size 4096, got %s", e.Extensions["size"])
	}
	if e.Extensions["status"] != "collected" {
		t.Fatalf("expected status collected, got %s", e.Extensions["status"])
	}
	if e.SourceSHA256 != "abc123def456" {
		t.Fatalf("expected abc123def456, got %s", e.SourceSHA256)
	}
}

func TestManifestFilesystemMetadataNoTimestamp(t *testing.T) {
	var events []RawEvent
	artifact := domain.ArtifactRecord{
		ArtifactID: "ART-002", OriginalPath: "/tmp/file",
		Metadata: map[string]any{},
	}
	if err := ManifestFilesystemMetadata(context.Background(), artifact, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Timestamp != nil {
		t.Fatal("expected nil timestamp when no mod_time in metadata")
	}
}

func TestManifestFilesystemMetadataInvalidTimestamp(t *testing.T) {
	var events []RawEvent
	artifact := domain.ArtifactRecord{
		ArtifactID: "ART-003", OriginalPath: "/tmp/other",
		Metadata:   map[string]any{"mod_time": "not-a-timestamp"},
	}
	if err := ManifestFilesystemMetadata(context.Background(), artifact, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if events[0].Timestamp != nil {
		t.Fatal("expected nil timestamp for invalid mod_time")
	}
}

func TestManifestFilesystemMetadataZeroSize(t *testing.T) {
	var events []RawEvent
	artifact := domain.ArtifactRecord{
		ArtifactID: "ART-004", OriginalPath: "/empty", Size: 0,
		Metadata: map[string]any{},
	}
	if err := ManifestFilesystemMetadata(context.Background(), artifact, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, exists := events[0].Extensions["size"]; exists {
		t.Fatal("size extension should not exist for zero size")
	}
}

func TestManifestFilesystemMetadataRespectsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ManifestFilesystemMetadata(ctx, domain.ArtifactRecord{}, func(e RawEvent) error {
		return nil
	}); err == nil {
		t.Fatal("expected cancelled context error")
	}
}
