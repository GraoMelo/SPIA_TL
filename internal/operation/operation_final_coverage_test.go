package operation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

func TestManifestAndAnalyzeSeamFailures(t *testing.T) {
	fail := errors.New("injected failure")
	readAll, unmarshal, abs, stat, openFile := operationReadAll, operationUnmarshal, operationAbs, operationStat, operationOpenFile
	t.Cleanup(func() {
		operationReadAll, operationUnmarshal, operationAbs, operationStat, operationOpenFile = readAll, unmarshal, abs, stat, openFile
	})

	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	operationReadAll = func(io.Reader) ([]byte, error) { return nil, fail }
	if _, err := LoadManifest(path); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationReadAll = readAll
	operationUnmarshal = func([]byte, any) error { return fail }
	if _, err := LoadManifest(path); !strings.Contains(err.Error(), fail.Error()) {
		t.Fatal(err)
	}
	operationUnmarshal = unmarshal

	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "BUNDLE", "event\n")
	manifest := Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP", Bundles: []Bundle{{Path: bundle}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}}
	operationAbs = func(string) (string, error) { return "", fail }
	withRoot := manifest
	withRoot.WorkspaceRoot = "relative"
	if err := validateManifest(&withRoot, base); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if err := validateManifest(&manifest, base); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	manifestPath := writeManifest(t, base, manifest)
	operationAbs = abs
	calls := 0
	operationAbs = func(path string) (string, error) {
		calls++
		if calls == 2 {
			return "", fail
		}
		return abs(path)
	}
	if _, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	relative := manifest
	relative.Bundles[0].Path = filepath.Base(bundle)
	if err := validateManifest(&relative, base); err != nil {
		t.Fatal(err)
	}
	operationStat = func(string) (os.FileInfo, error) { return fakeFileInfo{}, nil }
	if err := validateManifest(&manifest, base); err == nil {
		t.Fatal("expected special-file rejection")
	}
	operationStat = stat
	operationAbs = abs
	operationOpenFile = func(string, int, os.FileMode) (*os.File, error) { return nil, fail }
	if _, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationOpenFile = openFile
	createTemp := operationCreateTemp
	operationCreateTemp = func(string, string) (*os.File, error) { return nil, fail }
	if _, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "summary-failure")}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationCreateTemp = createTemp
}

func TestInitializeAndHostRemainingBranches(t *testing.T) {
	fail := errors.New("injected failure")
	readFile := operationReadFile
	t.Cleanup(func() { operationReadFile = readFile })
	operationReadFile = func(string) ([]byte, error) { return nil, fail }
	if _, err := initialize(t.TempDir(), Manifest{OperationID: "OP"}); !errors.Is(err, fail) {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "manifest.snapshot.json"), []byte(`{"operation_id":"OP"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	operationReadFile = func(path string) ([]byte, error) {
		if strings.HasSuffix(path, "operation-state.json") {
			return nil, fail
		}
		return readFile(path)
	}
	if _, err := initialize(root, Manifest{OperationID: "OP"}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationReadFile = readFile

	base := t.TempDir()
	bundle := makeHammer(t, base, "bundle", "ACTUAL", "event\n")
	manifestPath := writeManifest(t, base, Manifest{SchemaVersion: ManifestSchemaVersion, OperationID: "OP-HOST", Bundles: []Bundle{{Path: bundle}}, Policy: Policy{Verification: "full", MaxParallelHosts: 1, EncoderMode: "disabled"}})
	summary, err := Analyze(context.Background(), Options{ManifestPath: manifestPath, WorkspaceRoot: filepath.Join(base, "workspace")})
	if err != nil {
		t.Fatal(err)
	}
	logger, err := newStatusLog(filepath.Join(base, "status"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.close()
	host := analyzeHost(context.Background(), Manifest{OperationID: "OP-HOST"}, preparedBundle{Bundle: Bundle{ExpectedSHA256: strings.Repeat("0", 64)}, child: summary.Hosts[0].Workspace}, Options{}, logger)
	if host.Error == "" {
		t.Fatal("expected reused-child hash mismatch")
	}
	host = loadHost(HostSummary{BundleID: "DECLARED", Workspace: summary.Hosts[0].Workspace})
	if host.Error == "" {
		t.Fatal("expected loaded bundle ID mismatch")
	}
}

func TestConsolidateAndIOSeamFailures(t *testing.T) {
	fail := errors.New("injected failure")
	copyFile, encode, createTemp, syncFile, closeFile, writeJSON := operationCopy, operationEncode, operationCreateTemp, operationFileSync, operationFileClose, operationWriteJSON
	t.Cleanup(func() {
		operationCopy, operationEncode, operationCreateTemp, operationFileSync, operationFileClose, operationWriteJSON = copyFile, encode, createTemp, syncFile, closeFile, writeJSON
	})

	root := t.TempDir()
	if err := writeJSONL(filepath.Join(root, "events.jsonl"), []domain.EventRecord{{EventID: "one"}}); err != nil {
		t.Fatal(err)
	}
	operationEncode = func(*json.Encoder, any) error { return fail }
	if err := writeJSONL(filepath.Join(root, "bad.jsonl"), []domain.EventRecord{{}}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationEncode = encode
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	operationCopy = func(io.Writer, io.Reader) (int64, error) { return 0, fail }
	if _, err := hashFile(file); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationCopy = copyFile

	operationCreateTemp = func(string, string) (*os.File, error) { return nil, fail }
	if err := writeSummary(root, Summary{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationCreateTemp = createTemp
	operationEncode = func(*json.Encoder, any) error { return fail }
	if err := writeSummary(root, Summary{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationEncode = encode
	operationFileSync = func(*os.File) error { return fail }
	if err := writeSummary(root, Summary{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationFileSync = syncFile
	operationFileClose = func(file *os.File) error { _ = file.Close(); return fail }
	if err := writeSummary(root, Summary{}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationFileClose = closeFile

	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "data", "events"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "data", "events", "part.jsonl"), []byte(`{"event_id":"one"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "exports", "errors.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := consolidate(context.Background(), Manifest{OperationID: "OP"}, &Summary{Workspace: root, Hosts: []HostSummary{{State: domain.JobComplete, Workspace: workspace}}}); err == nil {
		t.Fatal("expected export error read failure")
	}
	if err := os.RemoveAll(filepath.Join(workspace, "exports", "errors.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "exports", "errors.jsonl"), []byte(`{"message":"child error"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withChildError := Summary{Workspace: t.TempDir(), Hosts: []HostSummary{{State: domain.JobComplete, Workspace: workspace}}}
	if err := consolidate(context.Background(), Manifest{OperationID: "OP"}, &withChildError); err != nil {
		t.Fatal(err)
	}
	operationWriteJSON = func(string, any, os.FileMode) error { return fail }
	if err := consolidate(context.Background(), Manifest{OperationID: "OP"}, &Summary{Workspace: t.TempDir(), CreatedAtUTC: time.Now()}); !errors.Is(err, fail) {
		t.Fatal(err)
	}
}

func TestConsolidateRemainingGenerationBranches(t *testing.T) {
	fail := errors.New("injected failure")
	originalCopy, originalRename, originalWriteJSON := operationCopy, operationRename, operationWriteJSON
	t.Cleanup(func() {
		operationCopy, operationRename, operationWriteJSON = originalCopy, originalRename, originalWriteJSON
	})
	manifest := Manifest{OperationID: "OP-GENERATION"}

	newSummary := func(root string, created time.Time) Summary { return Summary{Workspace: root, CreatedAtUTC: created} }
	root, created := t.TempDir(), time.Now().UTC()
	summary := newSummary(root, created)
	if err := consolidate(context.Background(), manifest, &summary); err != nil {
		t.Fatal(err)
	}
	markerPath := filepath.Join(summary.Generation, "generation.json")
	var marker generationMarker
	data, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &marker); err != nil {
		t.Fatal(err)
	}
	marker.InputHash = "wrong"
	data, _ = json.Marshal(marker)
	if err := os.WriteFile(markerPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := consolidate(context.Background(), manifest, func() *Summary { value := newSummary(root, created); return &value }()); err == nil {
		t.Fatal("expected input mismatch")
	}

	root, created = t.TempDir(), time.Now().UTC()
	summary = newSummary(root, created)
	if err := consolidate(context.Background(), manifest, &summary); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(summary.Generation, "events.jsonl"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := consolidate(context.Background(), manifest, func() *Summary { value := newSummary(root, created); return &value }()); err == nil {
		t.Fatal("expected generation verification error")
	}

	root, created = t.TempDir(), time.Now().UTC()
	summary = newSummary(root, created)
	if err := consolidate(context.Background(), manifest, &summary); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(summary.Generation, "generation.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(summary.Generation, "generation.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := consolidate(context.Background(), manifest, func() *Summary { value := newSummary(root, created); return &value }()); err == nil {
		t.Fatal("expected generation read error")
	}

	operationCopy = func(io.Writer, io.Reader) (int64, error) { return 0, fail }
	value := newSummary(t.TempDir(), time.Now().UTC())
	if err := consolidate(context.Background(), manifest, &value); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationCopy = originalCopy
	operationWriteJSON = func(path string, value any, mode os.FileMode) error {
		if strings.HasSuffix(path, "generation.json") {
			return fail
		}
		return originalWriteJSON(path, value, mode)
	}
	value = newSummary(t.TempDir(), time.Now().UTC())
	if err := consolidate(context.Background(), manifest, &value); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	operationWriteJSON = originalWriteJSON

	root, created = t.TempDir(), time.Now().UTC()
	summary = newSummary(root, created)
	if err := consolidate(context.Background(), manifest, &summary); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(summary.Generation, "generation.json")); err != nil {
		t.Fatal(err)
	}
	operationRename = func(string, string) error { return fail }
	value = newSummary(root, created)
	if err := consolidate(context.Background(), manifest, &value); err == nil || !strings.Contains(err.Error(), "appeared concurrently") {
		t.Fatal(err)
	}
}

type fakeFileInfo struct{}

func (fakeFileInfo) Name() string       { return "special" }
func (fakeFileInfo) Size() int64        { return 0 }
func (fakeFileInfo) Mode() os.FileMode  { return os.ModeNamedPipe }
func (fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (fakeFileInfo) IsDir() bool        { return false }
func (fakeFileInfo) Sys() any           { return nil }
