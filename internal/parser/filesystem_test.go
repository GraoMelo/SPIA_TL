package parser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesystemMetadataRegularFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var events []RawEvent
	if err := FilesystemMetadata(context.Background(), "ART-FS", path, info, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	e := events[0]
	if e.Action != "observed" {
		t.Fatalf("expected observed, got %s", e.Action)
	}
	if e.ArtifactType != "filesystem" {
		t.Fatalf("expected filesystem, got %s", e.ArtifactType)
	}
	if !strings.Contains(e.Description, "test.txt") {
		t.Fatalf("expected test.txt in description, got %s", e.Description)
	}
	if e.Timestamp == nil {
		t.Fatal("timestamp should be set")
	}
	if e.ParserID != "filesystem-metadata" {
		t.Fatalf("expected filesystem-metadata, got %s", e.ParserID)
	}
	if e.Extensions["mode"] != "-rw-------" && e.Extensions["mode"] != "-rw-rw-rw-" && e.Extensions["mode"] != "-rw-r--r--" {
		t.Logf("mode extension: %s", e.Extensions["mode"])
	}
	if e.Extensions["size"] != "7" {
		t.Fatalf("expected size 7, got %s", e.Extensions["size"])
	}
}

func TestFilesystemMetadataDirectory(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	var events []RawEvent
	if err := FilesystemMetadata(context.Background(), "ART-DIR", dir, info, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Action != "metadata" {
		t.Fatalf("expected metadata for directory, got %s", events[0].Action)
	}
}

func TestFilesystemMetadataRespectsContext(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := FilesystemMetadata(ctx, "ART", dir, info, func(e RawEvent) error {
		return nil
	}); err == nil {
		t.Fatal("expected cancelled context error")
	}
}

func TestFilesystemMetadataSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(target, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", link); err != nil {
		t.Skip("symlinks not supported")
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	var events []RawEvent
	if err := FilesystemMetadata(context.Background(), "ART-LINK", link, info, func(e RawEvent) error {
		events = append(events, e)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if events[0].Action != "metadata" {
		t.Fatalf("expected metadata for symlink, got %s", events[0].Action)
	}
}
