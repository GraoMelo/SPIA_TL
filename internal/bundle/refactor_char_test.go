package bundle

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/klauspost/compress/zstd"
)

// Characterization tests for Validate and scanArchive. These freeze the exact
// error messages, result fields and check ordering so a refactor can be proven
// behavior-preserving.

func TestCharValidateExactMessages(t *testing.T) {
	cfg := testConfig()
	valid := signedBundle(t, nil, nil)

	t.Run("unsupported format", func(t *testing.T) {
		result, err := Validate(context.Background(), "bundle.zip", cfg, Options{})
		if err == nil || err.Error() != "unsupported bundle format: expected .tar.zst" {
			t.Fatalf("err = %v", err)
		}
		if result.Package.State != StateUnsupported || result.Package.Detail != "expected .tar.zst" {
			t.Fatalf("package = %+v", result.Package)
		}
		if result.Package != (ComponentValidation{State: StateUnsupported, Detail: "expected .tar.zst"}) {
			t.Fatalf("package = %+v", result.Package)
		}
	})

	t.Run("stat failure", func(t *testing.T) {
		result, err := Validate(context.Background(), filepath.Join(t.TempDir(), "missing.tar.zst"), cfg, Options{})
		if err == nil || !strings.Contains(err.Error(), "inspect bundle") {
			t.Fatalf("err = %v", err)
		}
		if result.Package.State != StateInvalid || result.Package.Detail == "" {
			t.Fatalf("package = %+v", result.Package)
		}
	})

	t.Run("empty file", func(t *testing.T) {
		empty := filepath.Join(t.TempDir(), "empty.tar.zst")
		if err := os.WriteFile(empty, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		result, err := Validate(context.Background(), empty, cfg, Options{})
		if err == nil || err.Error() != "bundle is not a non-empty regular file" {
			t.Fatalf("err = %v", err)
		}
		if result.Package.State != StateInvalid || result.Package.Detail != "bundle is not a non-empty regular file" {
			t.Fatalf("package = %+v", result.Package)
		}
	})

	t.Run("invalid expected hash", func(t *testing.T) {
		result, err := Validate(context.Background(), valid, cfg, Options{ExpectedSHA256: "bad"})
		if err == nil || err.Error() != "invalid expected SHA-256" {
			t.Fatalf("err = %v", err)
		}
		if result.Package.State != StateInvalid {
			t.Fatalf("package = %+v", result.Package)
		}
	})

	t.Run("expected hash mismatch", func(t *testing.T) {
		result, err := Validate(context.Background(), valid, cfg, Options{ExpectedSHA256: strings.Repeat("0", 64)})
		if err == nil || err.Error() != "external SHA-256 mismatch" {
			t.Fatalf("err = %v", err)
		}
		if result.Package.State != StateInvalid || result.Package.Detail != "external SHA-256 mismatch" {
			t.Fatalf("package = %+v", result.Package)
		}
	})

	t.Run("missing manifest", func(t *testing.T) {
		archive := writeTarZstd(t, []testEntry{{name: "root/file", body: []byte("x")}})
		result, err := Validate(context.Background(), archive, cfg, Options{})
		if err == nil || err.Error() != "manifest or manifest SHA-256 sidecar missing" {
			t.Fatalf("err = %v", err)
		}
		if result.Manifest.State != StateMissing || result.Manifest.Detail != "manifest or manifest SHA-256 sidecar missing" {
			t.Fatalf("manifest = %+v", result.Manifest)
		}
	})

	t.Run("canonicalize failure", func(t *testing.T) {
		entries := buildSignedEntries(t, nil)
		for i := range entries {
			if entries[i].name == "case/octopus_manifest.json" {
				entries[i].body = []byte("{")
			}
		}
		result, err := Validate(context.Background(), writeTarZstd(t, entries), cfg, Options{})
		if err == nil || !strings.Contains(err.Error(), "canonicalize Octopus manifest") {
			t.Fatalf("err = %v", err)
		}
		if result.Manifest.State != StateInvalid {
			t.Fatalf("manifest = %+v", result.Manifest)
		}
	})

	t.Run("parse manifest hash failure", func(t *testing.T) {
		entries := buildSignedEntries(t, nil)
		for i := range entries {
			if entries[i].name == "case/octopus_manifest.sha256" {
				entries[i].body = []byte("bad")
			}
		}
		result, err := Validate(context.Background(), writeTarZstd(t, entries), cfg, Options{})
		if err == nil || !strings.Contains(err.Error(), "parse manifest SHA-256") {
			t.Fatalf("err = %v", err)
		}
		if result.Manifest.State != StateInvalid {
			t.Fatalf("manifest = %+v", result.Manifest)
		}
	})

	t.Run("manifest hash mismatch", func(t *testing.T) {
		entries := buildSignedEntries(t, nil)
		for i := range entries {
			if entries[i].name == "case/octopus_manifest.sha256" {
				entries[i].body = []byte("sha256:" + strings.Repeat("0", 64))
			}
		}
		result, err := Validate(context.Background(), writeTarZstd(t, entries), cfg, Options{})
		if err == nil || err.Error() != "canonical manifest SHA-256 mismatch" {
			t.Fatalf("err = %v", err)
		}
		if result.Manifest.State != StateInvalid || result.Manifest.Detail != "canonical manifest SHA-256 mismatch" {
			t.Fatalf("manifest = %+v", result.Manifest)
		}
	})

	t.Run("decode failure", func(t *testing.T) {
		canonical, err := Canonicalize([]byte("123"))
		if err != nil {
			t.Fatal(err)
		}
		entries := []testEntry{
			{name: "root/octopus_manifest.json", body: []byte("123")},
			{name: "root/octopus_manifest.sha256", body: []byte("sha256:" + digest(canonical))},
		}
		result, err := Validate(context.Background(), writeTarZstd(t, entries), cfg, Options{})
		if err == nil || !strings.Contains(err.Error(), "decode Octopus manifest") {
			t.Fatalf("err = %v", err)
		}
		if result.Manifest.State != StateInvalid {
			t.Fatalf("manifest = %+v", result.Manifest)
		}
	})

	t.Run("schema unsupported", func(t *testing.T) {
		manifest := Manifest{SchemaVersion: "old", BundleID: "b"}
		result, err := Validate(context.Background(), signedManifest(t, manifest, nil), cfg, Options{})
		if err == nil || err.Error() != `unsupported Octopus manifest schema "old"` {
			t.Fatalf("err = %v", err)
		}
		if result.Manifest.State != StateUnsupported || result.Manifest.Detail != `schema "old"` {
			t.Fatalf("manifest = %+v", result.Manifest)
		}
	})
}

func TestCharValidateHappyPathFields(t *testing.T) {
	payload := []byte("content")
	archive := signedBundle(t, []ManifestArtifact{{
		ArtifactID: "OCT-ART-1", Family: "linux_auth", OriginalPath: "/var/log/auth.log",
		BundlePath: "payload/auth.log", MediaType: "text/plain", Size: int64(len(payload)), SHA256: digest(payload), Status: "collected",
	}}, []testEntry{{name: "case/payload/auth.log", body: payload, typeflag: tar.TypeReg}})
	result, err := Validate(context.Background(), archive, testConfig(), Options{RequireSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Root != "case" {
		t.Fatalf("root = %q", result.Root)
	}
	if result.ArchiveEntries != 6 {
		t.Fatalf("archive entries = %d", result.ArchiveEntries)
	}
	if len(result.SHA256) != 64 {
		t.Fatalf("sha256 = %q", result.SHA256)
	}
	if _, err := hex.DecodeString(result.SHA256); err != nil {
		t.Fatalf("sha256 not hex: %v", err)
	}
	if result.Package.State != StateVerified || result.Manifest.State != StateVerified || result.Signature.State != StateVerified || result.Payload.State != StateVerified {
		t.Fatalf("states: package=%s manifest=%s signature=%s payload=%s", result.Package.State, result.Manifest.State, result.Signature.State, result.Payload.State)
	}
	if len(result.Inventory) != 1 || result.Inventory[0].ObjectID != digest(payload) {
		t.Fatalf("inventory = %+v", result.Inventory)
	}
	if len(result.Metadata) == 0 {
		t.Fatal("metadata not captured")
	}
}

func TestCharScanArchiveExactMessages(t *testing.T) {
	cfg := testConfig()

	t.Run("multiple roots", func(t *testing.T) {
		archive := writeTarZstd(t, []testEntry{{name: "one/a", body: []byte("a")}, {name: "two/b", body: []byte("b")}})
		_, err := scanArchive(context.Background(), archive, cfg)
		if err == nil || err.Error() != `multiple TAR roots "one" and "two"` {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("duplicate path", func(t *testing.T) {
		archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}, {name: "root/a", body: []byte("b")}})
		_, err := scanArchive(context.Background(), archive, cfg)
		if err == nil || err.Error() != `duplicate TAR path "root/a"` {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("special type", func(t *testing.T) {
		archive := writeTarZstd(t, []testEntry{{name: "root/link", typeflag: tar.TypeSymlink}})
		_, err := scanArchive(context.Background(), archive, cfg)
		want := fmt.Sprintf(`special TAR entry "root/link" has type %d`, tar.TypeSymlink)
		if err == nil || err.Error() != want {
			t.Fatalf("err = %v, want %s", err, want)
		}
	})

	t.Run("entry limit fires before path check on exceeding entry", func(t *testing.T) {
		c := cfg
		c.MaxBundleEntries = 2
		archive := writeTarZstd(t, []testEntry{
			{name: "root/a", body: []byte("a")},
			{name: "root/b", body: []byte("b")},
			{name: "../escape", body: []byte("c")},
		})
		_, err := scanArchive(context.Background(), archive, c)
		if err == nil || err.Error() != "bundle exceeds 2 entries" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("payload limit", func(t *testing.T) {
		c := cfg
		c.MaxSinglePayloadBytes = 0
		archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}})
		_, err := scanArchive(context.Background(), archive, c)
		if err == nil || err.Error() != `TAR entry "root/a" exceeds payload size limit` {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("payload limit fires before metadata limit", func(t *testing.T) {
		c := cfg
		c.MaxSinglePayloadBytes = 0
		archive := writeTarZstd(t, []testEntry{{name: "root/octopus_manifest.json", body: []byte("{}")}})
		_, err := scanArchive(context.Background(), archive, c)
		if err == nil || err.Error() != `TAR entry "root/octopus_manifest.json" exceeds payload size limit` {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("metadata limit", func(t *testing.T) {
		c := cfg
		c.MaxManifestBytes = 1
		archive := writeTarZstd(t, []testEntry{{name: "root/octopus_manifest.json", body: []byte("{}")}})
		_, err := scanArchive(context.Background(), archive, c)
		if err == nil || err.Error() != `metadata "root/octopus_manifest.json" exceeds limit` {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("truncated metadata", func(t *testing.T) {
		_, err := scanArchive(context.Background(), writeTruncatedMetadataTar(t), cfg)
		if err == nil || !strings.Contains(err.Error(), `read metadata "root/octopus_meta.json"`) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("empty archive", func(t *testing.T) {
		_, err := scanArchive(context.Background(), writeTarZstd(t, nil), cfg)
		if err == nil || err.Error() != "empty TAR archive" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("expansion ratio", func(t *testing.T) {
		c := cfg
		c.MaxArchiveExpansionRatio = 0
		archive := writeTarZstd(t, []testEntry{{name: "root/a", body: bytes.Repeat([]byte("x"), 4096)}})
		_, err := scanArchive(context.Background(), archive, c)
		if err == nil || err.Error() != "archive expansion ratio exceeds 0.00" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("expanded size overflow", func(t *testing.T) {
		c := cfg
		c.MaxSinglePayloadBytes = -1
		archive := filepath.Join(t.TempDir(), "huge.tar.zst")
		file, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		encoder, err := zstd.NewWriter(file)
		if err != nil {
			t.Fatal(err)
		}
		writer := tar.NewWriter(encoder)
		if err := writer.WriteHeader(&tar.Header{Name: "root/a", Size: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte("a")); err != nil {
			t.Fatal(err)
		}
		if err := writer.WriteHeader(&tar.Header{Name: "root/b", Size: int64(^uint64(0) >> 1)}); err != nil {
			t.Fatal(err)
		}
		_ = writer.Close()
		if err := encoder.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		_, err = scanArchive(context.Background(), archive, c)
		if err == nil || err.Error() != "expanded size overflow" {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestCharScanArchiveHappyPathFields(t *testing.T) {
	payload := []byte("content")
	archive := writeTarZstd(t, []testEntry{
		{name: "root/", typeflag: tar.TypeDir},
		{name: "root/a", body: payload},
		{name: "root/octopus_meta.json", body: []byte("{}")},
	})
	pass, err := scanArchive(context.Background(), archive, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if pass.root != "root" {
		t.Fatalf("root = %q", pass.root)
	}
	if pass.count != 3 {
		t.Fatalf("count = %d", pass.count)
	}
	if len(pass.entries) != 3 {
		t.Fatalf("entries = %+v", pass.entries)
	}
	if entry, ok := pass.entries["root/a"]; !ok || entry.Size != int64(len(payload)) {
		t.Fatalf("entry root/a = %+v", entry)
	}
	if data := pass.metadata["octopus_meta.json"]; string(data) != "{}" {
		t.Fatalf("metadata = %q", data)
	}
	if len(pass.sha256) != 64 {
		t.Fatalf("sha256 = %q", pass.sha256)
	}
}

func writeTruncatedMetadataTar(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "truncated.tar.zst")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(file)
	if err != nil {
		t.Fatal(err)
	}
	writer := tar.NewWriter(encoder)
	header := &tar.Header{Name: "root/octopus_meta.json", Mode: 0o600, Size: 10, Typeflag: tar.TypeReg}
	if err := writer.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

var _ = config.Default
