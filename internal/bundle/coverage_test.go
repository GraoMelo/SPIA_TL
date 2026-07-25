package bundle

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
)

func TestValidatePackageAndManifestFailures(t *testing.T) {
	cfg := testConfig()
	if _, err := Validate(context.Background(), "bundle.zip", cfg, Options{}); err == nil {
		t.Fatal("expected extension error")
	}
	if _, err := Validate(context.Background(), filepath.Join(t.TempDir(), "missing.tar.zst"), cfg, Options{}); err == nil {
		t.Fatal("expected stat error")
	}
	empty := filepath.Join(t.TempDir(), "empty.tar.zst")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(context.Background(), empty, cfg, Options{}); err == nil {
		t.Fatal("expected empty error")
	}
	badHash := signedBundle(t, nil, nil)
	if _, err := Validate(context.Background(), badHash, cfg, Options{ExpectedSHA256: "bad"}); err == nil {
		t.Fatal("expected expected hash error")
	}
	if _, err := Validate(context.Background(), badHash, cfg, Options{ExpectedSHA256: strings.Repeat("0", 64)}); err == nil {
		t.Fatal("expected hash mismatch")
	}
	missing := writeTarZstd(t, []testEntry{{name: "root/file", body: []byte("x")}})
	if _, err := Validate(context.Background(), missing, cfg, Options{}); err == nil {
		t.Fatal("expected missing manifest")
	}
	entries := buildSignedEntries(t, nil)
	for i := range entries {
		if entries[i].name == "case/octopus_manifest.sha256" {
			entries[i].body = []byte("bad")
		}
	}
	if _, err := Validate(context.Background(), writeTarZstd(t, entries), cfg, Options{}); err == nil {
		t.Fatal("expected manifest hash parse error")
	}
	entries = buildSignedEntries(t, nil)
	for i := range entries {
		if entries[i].name == "case/octopus_manifest.json" {
			entries[i].body = []byte("{")
		}
	}
	if _, err := Validate(context.Background(), writeTarZstd(t, entries), cfg, Options{}); err == nil {
		t.Fatal("expected canonical error")
	}
}

func TestScanArchiveEdges(t *testing.T) {
	cfg := testConfig()
	cases := []struct {
		name    string
		entries []testEntry
		mutate  func(*config.Config)
	}{
		{"empty", nil, nil},
		{"special", []testEntry{{name: "root/link", typeflag: tar.TypeSymlink}}, nil},
		{"duplicate", []testEntry{{name: "root/a", body: []byte("a")}, {name: "root/a", body: []byte("b")}}, nil},
		{"roots", []testEntry{{name: "one/a", body: []byte("a")}, {name: "two/b", body: []byte("b")}}, nil},
		{"entries", []testEntry{{name: "root/a", body: []byte("a")}}, func(c *config.Config) { c.MaxBundleEntries = 0 }},
		{"payload limit", []testEntry{{name: "root/a", body: []byte("a")}}, func(c *config.Config) { c.MaxSinglePayloadBytes = 0 }},
		{"metadata limit", []testEntry{{name: "root/octopus_manifest.json", body: []byte("{}")}}, func(c *config.Config) { c.MaxManifestBytes = 1 }},
		{"ratio", []testEntry{{name: "root/a", body: bytes.Repeat([]byte("x"), 4096)}}, func(c *config.Config) { c.MaxArchiveExpansionRatio = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			if tc.mutate != nil {
				tc.mutate(&c)
			}
			if _, err := scanArchive(context.Background(), writeTarZstd(t, tc.entries), c); err == nil {
				t.Fatal("expected scan error")
			}
		})
	}
	bad := filepath.Join(t.TempDir(), "bad.tar.zst")
	if err := os.WriteFile(bad, []byte("not zstd"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := scanArchive(context.Background(), bad, cfg); err == nil {
		t.Fatal("expected zstd error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scanArchive(ctx, writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}}), cfg); err == nil {
		t.Fatal("expected context error")
	}
}

func TestValidatePayloadFailuresAndUncollectedInventory(t *testing.T) {
	cfg := testConfig()
	pass := firstPass{root: "root", entries: map[string]archiveEntry{"root/a": {Name: "root/a", Size: 1}}}
	cases := []ManifestArtifact{
		{}, {BundlePath: "../a", Size: 1, SHA256: strings.Repeat("a", 64)},
		{BundlePath: "missing", Size: 1, SHA256: strings.Repeat("a", 64)},
		{BundlePath: "a", Size: 2, SHA256: strings.Repeat("a", 64)},
		{BundlePath: "a", Size: 1, SHA256: "bad"},
	}
	for _, record := range cases {
		result := Result{}
		if err := validatePayloads(context.Background(), "missing.tar.zst", cfg, pass, Manifest{ArtifactResults: []ManifestArtifact{record}}, &result); err == nil {
			t.Fatal("expected payload error")
		}
	}
	dup := Manifest{ArtifactResults: []ManifestArtifact{{BundlePath: "a", Size: 1, SHA256: strings.Repeat("a", 64)}, {BundlePath: "a", Size: 1, SHA256: strings.Repeat("a", 64)}}}
	if err := validatePayloads(context.Background(), "missing.tar.zst", cfg, pass, dup, &Result{}); err == nil {
		t.Fatal("expected duplicate")
	}
	cfg.MaxManifestRecords = 0
	if err := validatePayloads(context.Background(), "missing.tar.zst", cfg, pass, Manifest{ArtifactResults: []ManifestArtifact{{}}}, &Result{}); err == nil {
		t.Fatal("expected record limit")
	}
	archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}})
	result := Result{}
	manifest := Manifest{BundleID: "b", HostID: "h", ArtifactResults: []ManifestArtifact{{BundlePath: "a", Size: 1, SHA256: digest([]byte("a"))}, {Status: "missing", SourcePath: "src", Size: 3}}}
	if err := validatePayloads(context.Background(), archive, testConfig(), pass, manifest, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Inventory) != 2 {
		t.Fatalf("inventory=%+v", result.Inventory)
	}
}

func TestSignatureVariants(t *testing.T) {
	canonical := []byte("canonical")
	result := &Result{}
	if err := validateSignature(canonical, nil, Options{}, result); err != nil || result.Signature.State != StateMissing {
		t.Fatal("missing optional signature")
	}
	if err := validateSignature(canonical, nil, Options{RequireSignature: true}, &Result{}); err == nil {
		t.Fatal("required signature")
	}
	for _, metadata := range []map[string][]byte{
		{"octopus_manifest.sig": []byte("x"), "octopus_meta.json": []byte("{")},
		{"octopus_manifest.sig": []byte("x"), "octopus_meta.json": []byte(`{"algorithm":"rsa"}`)},
		{"octopus_manifest.sig": []byte("x"), "octopus_meta.json": []byte(`{"algorithm":"Ed25519","public_key":"bad"}`)},
	} {
		if err := validateSignature(canonical, metadata, Options{}, &Result{}); err == nil {
			t.Fatal("expected signature error")
		}
	}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(SignatureMeta{Algorithm: "Ed25519", KeyID: "k", PublicKey: base64.StdEncoding.EncodeToString(pub)})
	sig := ed25519.Sign(private, canonical)
	for _, envelope := range []SignatureEnvelope{{Algorithm: "other", Signature: base64.StdEncoding.EncodeToString(sig)}, {KeyID: "other", Signature: base64.StdEncoding.EncodeToString(sig)}} {
		data, _ := json.Marshal(envelope)
		if err := validateSignature(canonical, map[string][]byte{"octopus_manifest.sig": data, "octopus_meta.json": meta}, Options{}, &Result{}); err == nil {
			t.Fatal("expected envelope mismatch")
		}
	}
	if err := validateSignature([]byte("other"), map[string][]byte{"octopus_manifest.sig": sig, "octopus_manifest.sig.meta.json": meta}, Options{}, &Result{}); err == nil {
		t.Fatal("expected verification failure")
	}
}

func TestExternalHashAndMaterializationEdges(t *testing.T) {
	archive := signedBundle(t, nil, nil)
	sidecar := filepath.Join(t.TempDir(), "hash")
	if err := os.WriteFile(sidecar, []byte(digest([]byte("x"))), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := externalExpectedHash(archive, Options{ExpectedSHA256: strings.Repeat("a", 64), SidecarPath: sidecar}); err == nil {
		t.Fatal("expected conflict")
	}
	if _, err := externalExpectedHash(archive, Options{SidecarPath: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("expected sidecar read error")
	}
	if _, err := Materialize(context.Background(), "missing", "", filepath.Join(t.TempDir(), "objects"), testConfig(), []domain.ArtifactRecord{{TargetPath: "../bad", SHA256: strings.Repeat("a", 64), Status: "collected"}}); err == nil {
		t.Fatal("expected unsafe object")
	}
	if _, err := Materialize(context.Background(), "missing", "", filepath.Join(t.TempDir(), "objects"), testConfig(), []domain.ArtifactRecord{{TargetPath: "a", SHA256: strings.Repeat("a", 64), Status: "collected"}}); err == nil {
		t.Fatal("expected archive open error")
	}
	archive = writeTarZstd(t, []testEntry{{name: "a", body: []byte("a")}})
	if _, err := Materialize(context.Background(), archive, "", filepath.Join(t.TempDir(), "objects"), testConfig(), []domain.ArtifactRecord{{ArtifactID: "a", TargetPath: "a", SHA256: "bad", Size: 1, Status: "collected"}}); err == nil {
		t.Fatal("expected digest error")
	}
	output := filepath.Join(t.TempDir(), "object")
	if err := os.WriteFile(output, []byte("wrong"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := materializeOne(strings.NewReader("x"), 1, output, strings.Repeat("a", 64)); err == nil {
		t.Fatal("expected existing mismatch")
	}
	if err := materializeOne(strings.NewReader("x"), 1, filepath.Join(t.TempDir(), "new"), digest([]byte("y"))); err == nil {
		t.Fatal("expected hash mismatch")
	}
	if _, err := objectFileDigest(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected object read error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Materialize(ctx, archive, "", filepath.Join(t.TempDir(), "objects"), testConfig(), []domain.ArtifactRecord{{TargetPath: "a", SHA256: strings.Repeat("a", 64), Size: 1, Status: "collected"}}); err == nil {
		t.Fatal("expected materialization cancellation")
	}
	valid := digest([]byte("a"))
	existing := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(existing, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := materializeOne(strings.NewReader("a"), 1, existing, valid); err != nil {
		t.Fatal(err)
	}
}

func TestHammerFailuresAndEdges(t *testing.T) {
	root := t.TempDir()
	if _, err := ValidateHammer(context.Background(), root, testConfig()); err == nil {
		t.Fatal("expected missing manifest")
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateHammer(context.Background(), root, testConfig()); err == nil {
		t.Fatal("expected invalid manifest")
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":"2"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateHammer(context.Background(), root, testConfig()); err == nil {
		t.Fatal("expected unsupported manifest")
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":"1.0","case_id":"c","bundle_id":"b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	limited := testConfig()
	limited.MaxManifestBytes = 1
	if _, err := ValidateHammer(context.Background(), root, limited); err == nil {
		t.Fatal("expected manifest limit")
	}
	limited = testConfig()
	limited.MaxPathLength = 1
	if _, err := ValidateHammer(context.Background(), root, limited); err == nil {
		t.Fatal("expected path limit")
	}
	if err := os.Symlink("manifest.json", filepath.Join(root, "link")); err != nil {
		t.Logf("symlink coverage unavailable: %v", err)
	}
	cfg := testConfig()
	cfg.MaxBundleEntries = 0
	if _, err := ValidateHammer(context.Background(), root, cfg); err == nil {
		t.Fatal("expected entry limit")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ValidateHammer(ctx, root, testConfig()); err == nil {
		t.Fatal("expected cancellation")
	}
}

func TestSmallHelperEdges(t *testing.T) {
	if _, err := decodeBinary([]byte(" x "), 3); err != nil {
		t.Fatal(err)
	}
	if got := collisionList(map[string][]string{"x": {"X", "x"}}); len(got) != 1 {
		t.Fatal(got)
	}
	if _, err := hashRegularFile(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected open error")
	}
	reader := &countingReader{reader: errorReader{}}
	if _, err := reader.Read(make([]byte, 1)); !errors.Is(err, errCoverage) {
		t.Fatal(err)
	}
	if err := materializeOne(errorReader{}, 1, filepath.Join(t.TempDir(), "object"), strings.Repeat("a", 64)); err == nil {
		t.Fatal("expected copy error")
	}
	var out bytes.Buffer
	if err := writeCanonical(&out, struct{}{}); err == nil {
		t.Fatal("expected unsupported canonical value")
	}
}

var errCoverage = errors.New("coverage reader error")

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errCoverage }

var _ io.Reader = errorReader{}
