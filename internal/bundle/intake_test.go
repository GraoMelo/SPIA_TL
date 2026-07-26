package bundle

import (
	"archive/tar"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/trust"
	"github.com/klauspost/compress/zstd"
)

type testEntry struct {
	name     string
	body     []byte
	typeflag byte
}

func TestValidateMinimalSignedBundle(t *testing.T) {
	payload := []byte("Jul 24 12:00:00 host sshd[1]: accepted\n")
	bundle := signedBundle(t, []ManifestArtifact{{
		ArtifactID: "OCT-ART-1", Family: "linux_auth", OriginalPath: "/var/log/auth.log",
		BundlePath: "payload/auth.log", MediaType: "text/plain", Size: int64(len(payload)), SHA256: digest(payload), Status: "collected",
	}}, []testEntry{{name: "case/payload/auth.log", body: payload, typeflag: tar.TypeReg}})

	archiveHash, err := fileDigest(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundle+".sha256", []byte(fmt.Sprintf("%s *%s\n", archiveHash, filepath.Base(bundle))), 0o600); err != nil {
		t.Fatal(err)
	}
	store := trust.Store{Dir: filepath.Join(t.TempDir(), "trust")}
	result, err := Validate(context.Background(), bundle, testConfig(), Options{TrustStore: &store, RequireSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Package.State != StateVerified || result.Manifest.State != StateVerified || result.Signature.State != StateVerified || result.Payload.State != StateVerified {
		t.Fatalf("unexpected states: %+v", result)
	}
	if result.Trust != domain.TrustTOFUNew {
		t.Fatalf("unexpected trust state %q", result.Trust)
	}
	if len(result.Inventory) != 1 || result.Inventory[0].OriginalPath != "/var/log/auth.log" || result.Inventory[0].ObjectID != digest(payload) {
		t.Fatalf("unexpected inventory: %+v", result.Inventory)
	}
}

func TestValidatePreservesCaseCollision(t *testing.T) {
	upper, lower := []byte("upper"), []byte("lower")
	records := []ManifestArtifact{
		{BundlePath: "payload/xt_CONNMARK.h", Size: int64(len(upper)), SHA256: digest(upper), Status: "collected"},
		{BundlePath: "payload/xt_connmark.h", Size: int64(len(lower)), SHA256: digest(lower), Status: "collected"},
	}
	bundle := signedBundle(t, records, []testEntry{
		{name: "case/payload/xt_CONNMARK.h", body: upper, typeflag: tar.TypeReg},
		{name: "case/payload/xt_connmark.h", body: lower, typeflag: tar.TypeReg},
	})
	result, err := Validate(context.Background(), bundle, testConfig(), Options{RequireSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.CaseCollisions) != 1 || len(result.Inventory) != 2 {
		t.Fatalf("collision was not preserved: collisions=%+v inventory=%+v", result.CaseCollisions, result.Inventory)
	}
}

func TestValidateRejectsPathTraversal(t *testing.T) {
	bundle := writeTarZstd(t, []testEntry{{name: "case/../../escape", body: []byte("bad"), typeflag: tar.TypeReg}})
	if _, err := Validate(context.Background(), bundle, testConfig(), Options{}); err == nil {
		t.Fatal("expected traversal rejection")
	}
}

func TestValidateRejectsBadSignature(t *testing.T) {
	bundle := signedBundle(t, nil, nil)
	data, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	// Rebuild with otherwise valid metadata but a changed raw signature.
	_ = data
	entries := buildSignedEntries(t, nil)
	for i := range entries {
		if entries[i].name == "case/octopus_manifest.sig" {
			entries[i].body[0] ^= 0xff
		}
	}
	bundle = writeTarZstd(t, entries)
	result, err := Validate(context.Background(), bundle, testConfig(), Options{RequireSignature: true})
	if err == nil || result.Signature.State != StateInvalid {
		t.Fatalf("state=%s err=%v", result.Signature.State, err)
	}
}

func signedBundle(t *testing.T, records []ManifestArtifact, payloads []testEntry) string {
	t.Helper()
	entries := buildSignedEntries(t, records)
	entries = append(entries, payloads...)
	return writeTarZstd(t, entries)
}

func buildSignedEntries(t *testing.T, records []ManifestArtifact) []testEntry {
	t.Helper()
	manifest := Manifest{Version: "1", Schema: ManifestSchemaVersion, OctopusBundleID: "OCT-TEST-1", HostID: "host-1", Profile: "core", Platform: "linux", ToolName: "octopus-core", ToolVersion: "test", CollectionSummary: CollectionSummary{TaskCount: 1, SuccessCount: 1, ArtifactsLogged: len(records)}, ArtifactResults: records, Custody: []CustodyEvent{{Action: "collected", Actor: "tester"}}}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := Canonicalize(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	signature := ed25519.Sign(privateKey, canonical)
	meta, err := json.Marshal(SignatureMeta{Algorithm: "Ed25519", KeyID: "test-key", PublicKey: base64.StdEncoding.EncodeToString(publicKey), Canonicalization: ManifestSchemaVersion, ManifestSHA256: digest(canonical)})
	if err != nil {
		t.Fatal(err)
	}
	return []testEntry{
		{name: "case/", typeflag: tar.TypeDir},
		{name: "case/octopus_manifest.json", body: manifestBytes, typeflag: tar.TypeReg},
		{name: "case/octopus_manifest.sha256", body: []byte("sha256:" + digest(canonical) + "\n"), typeflag: tar.TypeReg},
		{name: "case/octopus_meta.json", body: meta, typeflag: tar.TypeReg},
		{name: "case/octopus_manifest.sig", body: mustJSON(t, SignatureEnvelope{Algorithm: "Ed25519", KeyID: "test-key", Signature: base64.StdEncoding.EncodeToString(signature)}), typeflag: tar.TypeReg},
	}
}

func writeTarZstd(t *testing.T, entries []testEntry) string {
	t.Helper()
	archivePath := filepath.Join(t.TempDir(), "bundle.tar.zst")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(file)
	if err != nil {
		t.Fatal(err)
	}
	tarWriter := tar.NewWriter(encoder)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{Name: entry.name, Mode: 0o600, Size: int64(len(entry.body)), Typeflag: typeflag}
		if typeflag == tar.TypeDir {
			header.Mode = 0o700
			header.Size = 0
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if len(entry.body) > 0 {
			if _, err := tarWriter.Write(entry.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return archivePath
}

func testConfig() config.Config {
	cfg := config.Default()
	cfg.MaxArchiveExpansionRatio = 10_000
	return cfg
}

func digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fileDigest(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return digest(data), nil
}
