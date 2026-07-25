package bundle

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/klauspost/compress/zstd"
)

func TestArchiveAndMaterializationFailureSeams(t *testing.T) {
	originalCopy, originalSync, originalClose := bundleCopy, bundleFileSync, bundleFileClose
	t.Cleanup(func() { bundleCopy, bundleFileSync, bundleFileClose = originalCopy, originalSync, originalClose })
	fail := errors.New("injected failure")
	archive := writeTarZstd(t, []testEntry{{name: "root/file", body: []byte("x")}})

	bundleCopy = func(io.Writer, io.Reader) (int64, error) { return 0, fail }
	if _, err := scanArchive(context.Background(), archive, testConfig()); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleCopy = originalCopy

	invalidZstd := filepath.Join(t.TempDir(), "invalid.tar.zst")
	writeZstd(t, invalidZstd, []byte("not a tar archive"))
	if _, err := Materialize(context.Background(), invalidZstd, "", t.TempDir(), testConfig(), []domain.ArtifactRecord{{ArtifactID: "a", TargetPath: "a", SHA256: strings.Repeat("a", 64), Status: "collected"}}); err == nil {
		t.Fatal("expected TAR error")
	}
	unsafe := writeTarZstd(t, []testEntry{{name: "../unsafe", body: []byte("x")}})
	if _, err := Materialize(context.Background(), unsafe, "", t.TempDir(), testConfig(), []domain.ArtifactRecord{{ArtifactID: "a", TargetPath: "a", SHA256: strings.Repeat("a", 64), Status: "collected"}}); err == nil {
		t.Fatal("expected unsafe TAR path")
	}

	for _, seam := range []func(*os.File) error{func(file *os.File) error {
		_ = file.Close()
		return fail
	}} {
		bundleFileSync = seam
		if err := materializeOne(strings.NewReader("x"), 1, filepath.Join(t.TempDir(), "object"), digest([]byte("x"))); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleFileSync = originalSync
		bundleFileClose = seam
		if err := materializeOne(strings.NewReader("x"), 1, filepath.Join(t.TempDir(), "object"), digest([]byte("x"))); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleFileClose = originalClose
	}
}

func TestRemainingSeamFailures(t *testing.T) {
	fail := errors.New("injected failure")
	originalEncode, originalRelative, originalWalk := canonicalJSONEncode, bundleRelative, bundleWalkDir
	originalOpen, originalZstd, originalMkdir, originalStat := bundleOpen, bundleZstdReader, bundleMkdirAll, bundleStat
	t.Cleanup(func() {
		canonicalJSONEncode, bundleRelative, bundleWalkDir = originalEncode, originalRelative, originalWalk
		bundleOpen, bundleZstdReader, bundleMkdirAll, bundleStat = originalOpen, originalZstd, originalMkdir, originalStat
	})
	canonicalJSONEncode = func(*bytes.Buffer, string) error { return fail }
	if _, err := Canonicalize([]byte(`"x"`)); !errors.Is(err, fail) {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":"1.0","case_id":"case","bundle_id":"bundle"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bundleWalkDir = func(root string, walk fs.WalkDirFunc) error {
		return walk(root, coverageDirEntry{info: coverageFileInfo{}}, nil)
	}
	bundleRelative = func(string, string) (string, error) { return "", fail }
	if _, err := ValidateHammer(context.Background(), root, testConfig()); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleWalkDir = originalWalk
	bundleRelative = originalRelative

	archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}})
	artifact := domain.ArtifactRecord{ArtifactID: "a", TargetPath: "a", SHA256: digest([]byte("a")), Size: 1, Status: "collected"}
	bundleZstdReader = func(io.Reader, ...zstd.DOption) (*zstd.Decoder, error) { return nil, fail }
	if _, err := Materialize(context.Background(), archive, "root", t.TempDir(), testConfig(), []domain.ArtifactRecord{artifact}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleZstdReader = originalZstd
	bundleMkdirAll = func(string, os.FileMode) error { return fail }
	if err := materializeOne(strings.NewReader("a"), 1, filepath.Join(t.TempDir(), "object"), digest([]byte("a"))); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleMkdirAll = originalMkdir
	bundleStat = func(string) (os.FileInfo, error) { return nil, fail }
	if _, err := externalExpectedHash("archive.tar.zst", Options{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleStat = originalStat
	sidecar := filepath.Join(t.TempDir(), "sidecar")
	if err := os.WriteFile(sidecar, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := externalExpectedHash("archive.tar.zst", Options{SidecarPath: sidecar}); err == nil {
		t.Fatal("expected sidecar parse failure")
	}

	if _, err := decodePublicKey("-----BEGIN PUBLIC KEY-----\nAQI=\n-----END PUBLIC KEY-----"); err == nil {
		t.Fatal("expected invalid PEM")
	}
	if got, err := decodeBinary([]byte(" x "), 1); err != nil || string(got) != "x" {
		t.Fatalf("trimmed decode = %q, %v", got, err)
	}
	if got := collisionList(map[string][]string{"b": {"B", "b"}, "a": {"A", "a"}}); len(got) != 2 || got[0].FoldedPath != "a" {
		t.Fatal(got)
	}
}

func TestMaterializeSelectedObjectBranches(t *testing.T) {
	archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}})
	base := domain.ArtifactRecord{ArtifactID: "a", TargetPath: "a", SHA256: digest([]byte("a")), Size: 1, Status: "collected"}
	for _, artifact := range []domain.ArtifactRecord{
		func() domain.ArtifactRecord { value := base; value.Size = 2; return value }(),
		func() domain.ArtifactRecord { value := base; value.SHA256 = "bad"; return value }(),
		func() domain.ArtifactRecord { value := base; value.SHA256 = strings.Repeat("a", 64); return value }(),
	} {
		if _, err := Materialize(context.Background(), archive, "root", t.TempDir(), testConfig(), []domain.ArtifactRecord{artifact}); err == nil {
			t.Fatal("expected materialization failure")
		}
	}
	originalCopy := bundleCopy
	originalOpen := bundleOpen
	t.Cleanup(func() { bundleCopy, bundleOpen = originalCopy, originalOpen })
	bundleCopy = func(io.Writer, io.Reader) (int64, error) { return 0, errors.New("copy failure") }
	path := filepath.Join(t.TempDir(), "object")
	if err := os.WriteFile(path, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := objectFileDigest(path); err == nil {
		t.Fatal("expected copy failure")
	}
	bundleOpen = func(string) (*os.File, error) { return nil, errors.New("open failure") }
	if err := materializeOne(strings.NewReader("a"), 1, filepath.Join(t.TempDir(), "object"), digest([]byte("a"))); err == nil {
		t.Fatal("expected object lookup failure")
	}
}

func TestPayloadAndHammerRemainingBranches(t *testing.T) {
	manifest := Manifest{SchemaVersion: ManifestSchemaVersion, BundleID: "bundle", CaseID: "case", ArtifactResults: []ManifestArtifact{{BundlePath: "missing", Size: 1, SHA256: strings.Repeat("a", 64)}}}
	if _, err := Validate(context.Background(), signedManifest(t, manifest, nil), testConfig(), Options{}); err == nil {
		t.Fatal("expected payload failure")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":"1.0","case_id":"case","bundle_id":"bundle"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b"), []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", filepath.Join(root, "link")); err == nil {
		result, err := ValidateHammer(context.Background(), root, testConfig())
		if err != nil || len(result.Inventory) != 3 {
			t.Fatalf("symlink result = %+v, %v", result, err)
		}
	}
}

func TestPayloadSecondPassFailureBranches(t *testing.T) {
	originalOpen, originalZstd, originalCopy := bundleOpen, bundleZstdReader, bundleCopy
	t.Cleanup(func() { bundleOpen, bundleZstdReader, bundleCopy = originalOpen, originalZstd, originalCopy })
	fail := errors.New("injected failure")
	archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}})
	pass := firstPass{root: "root", entries: map[string]archiveEntry{"root/a": {Name: "root/a", Size: 1}}}
	record := ManifestArtifact{BundlePath: "a", Size: 1, SHA256: digest([]byte("a"))}
	bundleOpen = func(string) (*os.File, error) { return nil, fail }
	if err := validatePayloads(context.Background(), archive, testConfig(), pass, Manifest{ArtifactResults: []ManifestArtifact{record}}, &Result{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleOpen = originalOpen
	bundleZstdReader = func(io.Reader, ...zstd.DOption) (*zstd.Decoder, error) { return nil, fail }
	if err := validatePayloads(context.Background(), archive, testConfig(), pass, Manifest{ArtifactResults: []ManifestArtifact{record}}, &Result{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleZstdReader = originalZstd
	for _, tc := range []struct {
		archive string
		pass    firstPass
		record  ManifestArtifact
	}{
		{writeZstdArchive(t, []byte("bad tar")), pass, record},
		{writeTarZstd(t, []testEntry{{name: "../a", body: []byte("a")}}), pass, record},
		{archive, firstPass{root: "root", entries: map[string]archiveEntry{"root/a": {Size: 2}}}, ManifestArtifact{BundlePath: "a", Size: 2, SHA256: digest([]byte("a"))}},
		{archive, pass, ManifestArtifact{BundlePath: "a", Size: 1, SHA256: strings.Repeat("a", 64)}},
		{writeTarZstd(t, []testEntry{{name: "root/b", body: []byte("a")}}), pass, record},
	} {
		if err := validatePayloads(context.Background(), tc.archive, testConfig(), tc.pass, Manifest{ArtifactResults: []ManifestArtifact{tc.record}}, &Result{}); err == nil {
			t.Fatal("expected second-pass failure")
		}
	}
	bundleCopy = func(io.Writer, io.Reader) (int64, error) { return 0, fail }
	if err := validatePayloads(context.Background(), archive, testConfig(), pass, Manifest{ArtifactResults: []ManifestArtifact{record}}, &Result{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleCopy = originalCopy
	result := Result{}
	if err := validatePayloads(context.Background(), archive, testConfig(), pass, Manifest{ArtifactResults: []ManifestArtifact{{Status: "missing", OriginalPath: "original"}}}, &result); err != nil || result.Inventory[0].OriginalPath != "original" {
		t.Fatalf("uncollected inventory = %+v, %v", result.Inventory, err)
	}
}

func TestArchiveRemainingFailureSeams(t *testing.T) {
	originalCopy, originalReadAll := bundleCopy, bundleReadAll
	t.Cleanup(func() { bundleCopy, bundleReadAll = originalCopy, originalReadAll })
	fail := errors.New("injected failure")
	unknown := writeTarZstd(t, []testEntry{{name: "root/file", body: []byte("x")}})
	bundleCopy = func(io.Writer, io.Reader) (int64, error) { return 0, nil }
	if _, err := scanArchive(context.Background(), unknown, testConfig()); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	bundleCopy = originalCopy
	metadata := writeTarZstd(t, []testEntry{{name: "root/octopus_meta.json", body: []byte("{}")}})
	bundleReadAll = func(io.Reader) ([]byte, error) { return nil, fail }
	if _, err := scanArchive(context.Background(), metadata, testConfig()); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleReadAll = func(io.Reader) ([]byte, error) { return nil, nil }
	if _, err := scanArchive(context.Background(), metadata, testConfig()); err == nil {
		t.Fatal("expected truncated metadata")
	}
	bundleReadAll = originalReadAll
	bundleCopy = func(dst io.Writer, src io.Reader) (int64, error) {
		if _, ok := src.(*zstd.Decoder); ok {
			return 0, fail
		}
		return originalCopy(dst, src)
	}
	if _, err := scanArchive(context.Background(), unknown, testConfig()); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	huge := filepath.Join(t.TempDir(), "huge.tar.zst")
	file, err := os.Create(huge)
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
	cfg := testConfig()
	cfg.MaxSinglePayloadBytes = -1
	if _, err := scanArchive(context.Background(), huge, cfg); err == nil {
		t.Fatal("expected expanded-size overflow")
	}
}

func writeZstdArchive(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bundle.tar.zst")
	writeZstd(t, path, data)
	return path
}

func TestScanArchiveMetadataAndPayloadSecondPassEdges(t *testing.T) {
	entries := make([]testEntry, 0, len(metadataLimits))
	for name := range metadataLimits {
		entries = append(entries, testEntry{name: "root/" + name, body: []byte("{}")})
	}
	if _, err := scanArchive(context.Background(), writeTarZstd(t, entries), testConfig()); err != nil {
		t.Fatal(err)
	}

	archive := writeTarZstd(t, []testEntry{{name: "root/a", body: []byte("a")}})
	pass := firstPass{root: "root", entries: map[string]archiveEntry{"root/a": {Name: "root/a", Size: 1}}}
	valid := ManifestArtifact{BundlePath: "a", Size: 1, SHA256: digest([]byte("a"))}
	for _, record := range []ManifestArtifact{
		{BundlePath: "a", Size: 1, SHA256: strings.Repeat("a", 64)},
		{BundlePath: "a", Size: 2, SHA256: digest([]byte("a"))},
	} {
		result := Result{}
		if err := validatePayloads(context.Background(), archive, testConfig(), pass, Manifest{ArtifactResults: []ManifestArtifact{record}}, &result); err == nil {
			t.Fatal("expected second-pass failure")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := validatePayloads(ctx, archive, testConfig(), pass, Manifest{ArtifactResults: []ManifestArtifact{valid}}, &Result{}); err == nil {
		t.Fatal("expected cancellation")
	}

	duplicateMetadata := writeTarZstd(t, []testEntry{{name: "root/a/octopus_meta.json", body: []byte("{}")}, {name: "root/b/octopus_meta.json", body: []byte("{}")}})
	if _, err := scanArchive(context.Background(), duplicateMetadata, testConfig()); err == nil {
		t.Fatal("expected duplicate metadata")
	}
}

func TestHammerWalkFailureSeams(t *testing.T) {
	originalWalk, originalCopy := bundleWalkDir, bundleCopy
	t.Cleanup(func() { bundleWalkDir, bundleCopy = originalWalk, originalCopy })
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":"1.0","case_id":"case","bundle_id":"bundle"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fail := errors.New("injected failure")
	cases := []struct {
		name string
		walk func(string, fs.WalkDirFunc) error
	}{
		{"walk error", func(root string, walk fs.WalkDirFunc) error { return walk(root, nil, fail) }},
		{"info error", func(root string, walk fs.WalkDirFunc) error {
			return walk(filepath.Join(root, "file"), coverageDirEntry{infoErr: fail}, nil)
		}},
		{"special file", func(root string, walk fs.WalkDirFunc) error {
			return walk(filepath.Join(root, "file"), coverageDirEntry{info: coverageFileInfo{mode: os.ModeNamedPipe}}, nil)
		}},
		{"oversize", func(root string, walk fs.WalkDirFunc) error {
			return walk(filepath.Join(root, "file"), coverageDirEntry{info: coverageFileInfo{size: 2}}, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bundleWalkDir = tc.walk
			cfg := testConfig()
			if tc.name == "oversize" {
				cfg.MaxSinglePayloadBytes = 1
			}
			if _, err := ValidateHammer(context.Background(), root, cfg); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	bundleWalkDir = func(root string, walk fs.WalkDirFunc) error {
		return walk(filepath.Join(root, "file"), coverageDirEntry{info: coverageFileInfo{}}, nil)
	}
	bundleCopy = func(io.Writer, io.Reader) (int64, error) { return 0, fail }
	if _, err := ValidateHammer(context.Background(), root, testConfig()); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	bundleCopy = originalCopy
	bundleWalkDir = func(root string, walk fs.WalkDirFunc) error {
		if err := walk(filepath.Join(root, "link-a"), coverageDirEntry{info: coverageFileInfo{mode: os.ModeSymlink}}, nil); err != nil {
			return err
		}
		return walk(filepath.Join(root, "link-b"), coverageDirEntry{info: coverageFileInfo{mode: os.ModeSymlink}}, nil)
	}
	if result, err := ValidateHammer(context.Background(), root, testConfig()); err != nil || len(result.Inventory) != 2 {
		t.Fatalf("symlink inventory = %+v, %v", result.Inventory, err)
	}
}

type coverageDirEntry struct {
	info    fs.FileInfo
	infoErr error
}

func (entry coverageDirEntry) Name() string { return "file" }
func (entry coverageDirEntry) IsDir() bool  { return false }
func (entry coverageDirEntry) Type() fs.FileMode {
	if entry.info == nil {
		return 0
	}
	return entry.info.Mode()
}
func (entry coverageDirEntry) Info() (fs.FileInfo, error) { return entry.info, entry.infoErr }

type coverageFileInfo struct {
	size int64
	mode fs.FileMode
}

func (info coverageFileInfo) Name() string       { return "file" }
func (info coverageFileInfo) Size() int64        { return info.size }
func (info coverageFileInfo) Mode() fs.FileMode  { return info.mode }
func (info coverageFileInfo) ModTime() time.Time { return time.Time{} }
func (info coverageFileInfo) IsDir() bool        { return false }
func (info coverageFileInfo) Sys() any           { return nil }

func writeZstd(t *testing.T, path string, data []byte) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := encoder.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

var _ os.DirEntry = coverageDirEntry{}
var _ = bytes.MinRead
var _ = tar.TypeReg
var _ = config.Default

func TestValidateManifestAndOutcomeBranches(t *testing.T) {
	manifest := Manifest{SchemaVersion: ManifestSchemaVersion, BundleID: "bundle", CaseID: "case"}
	for _, mutate := range []func(*Manifest){
		func(manifest *Manifest) { manifest.CollectionSummary.ErrorCount = 1 },
		func(manifest *Manifest) {
			manifest.CollectionSummary.PartialCount, manifest.CollectionSummary.TaskCount = 1, 2
		},
		func(manifest *Manifest) { manifest.Collection.Status = "failed" },
		func(manifest *Manifest) { manifest.Custody = []CustodyEvent{{Action: "collected"}} },
	} {
		current := manifest
		mutate(&current)
		if _, err := Validate(context.Background(), signedManifest(t, current, nil), testConfig(), Options{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, custody := range [][]byte{[]byte(`{}`), []byte(`{"case_id":"case","host_info":{"name":"host"}}`)} {
		if _, err := Validate(context.Background(), signedManifest(t, manifest, []testEntry{{name: "root/chain_of_custody.json", body: custody}}), testConfig(), Options{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range [][]byte{
		[]byte(`{"schema_version":1}`),
		[]byte(`{"schema_version":"unsupported"}`),
	} {
		canonical, err := Canonicalize(body)
		if err != nil {
			t.Fatal(err)
		}
		entries := []testEntry{{name: "root/octopus_manifest.json", body: body}, {name: "root/octopus_manifest.sha256", body: []byte("sha256:" + digest(canonical))}}
		if _, err := Validate(context.Background(), writeTarZstd(t, entries), testConfig(), Options{}); err == nil {
			t.Fatal("expected manifest failure")
		}
	}
	entries := []testEntry{{name: "root/octopus_manifest.json", body: mustJSON(t, manifest)}, {name: "root/octopus_manifest.sha256", body: []byte("sha256:" + strings.Repeat("0", 64))}}
	if _, err := Validate(context.Background(), writeTarZstd(t, entries), testConfig(), Options{}); err == nil {
		t.Fatal("expected manifest hash mismatch")
	}
}

func signedManifest(t *testing.T, manifest Manifest, extra []testEntry) string {
	t.Helper()
	body := mustJSON(t, manifest)
	canonical, err := Canonicalize(body)
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	meta := mustJSON(t, SignatureMeta{Algorithm: "Ed25519", PublicKey: base64.StdEncoding.EncodeToString(public)})
	entries := []testEntry{
		{name: "root/octopus_manifest.json", body: body},
		{name: "root/octopus_manifest.sha256", body: []byte("sha256:" + digest(canonical))},
		{name: "root/octopus_meta.json", body: meta},
		{name: "root/octopus_manifest.sig", body: ed25519.Sign(private, canonical)},
	}
	return writeTarZstd(t, append(entries, extra...))
}
