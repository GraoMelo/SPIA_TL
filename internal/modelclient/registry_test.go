package modelclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestModelRegistryDimMatchesRuntime(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(RuntimeHealth{Dim: 512})
	}))
	t.Cleanup(srv.Close)
	r := NewRegistry([]Entry{{
		ModelID: ModelEmbedMini, Dim: 384, Type: TypeEmbedding, Endpoint: srv.URL,
	}})
	err := r.CheckRuntime(context.Background(), ModelEmbedMini, srv.Client())
	if err == nil || !strings.Contains(err.Error(), "dim mismatch") {
		t.Fatalf("err=%v", err)
	}
	if err := r.ValidateDim(ModelEmbedMini, 512); err == nil {
		t.Fatal("expected declared vs reported mismatch")
	}
	if err := r.ValidateDim(ModelEmbedMini, 384); err != nil {
		t.Fatal(err)
	}
}

func TestModelRegistrySHAMismatchFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	want := filepath.Join(dir, "want.bin")
	got := filepath.Join(dir, "got.bin")
	if err := os.WriteFile(want, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(got, []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := shaFile(t, want)
	r := NewRegistry([]Entry{{
		ModelID: ModelEmbedMini, Dim: 384, SHA256: sum, Type: TypeEmbedding,
	}})
	err := r.VerifyArtifact(ModelEmbedMini, got)
	if err == nil || !strings.Contains(err.Error(), "model_sha256 mismatch") {
		t.Fatalf("err=%v", err)
	}
	if err := r.Open(context.Background(), ModelEmbedMini, got, nil); err == nil {
		t.Fatal("open must refuse swapped artifact")
	}
	if err := r.VerifyArtifact(ModelEmbedMini, want); err != nil {
		t.Fatal(err)
	}
}

func TestModelRegistryNamesSorted(t *testing.T) {
	t.Parallel()
	got := DefaultRegistry().Names()
	want := []string{ModelDoctype, ModelEmbedMini, ModelEmbedMulti, ModelNER}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
	r := NewRegistry([]Entry{{ModelID: "z"}, {ModelID: "a"}, {ModelID: "m"}})
	if got := r.Names(); !reflect.DeepEqual(got, []string{"a", "m", "z"}) {
		t.Fatalf("%v", got)
	}
}

func TestMatryoshkaTruncateRenormalizes(t *testing.T) {
	t.Parallel()
	got, err := TruncateMatryoshka([]float32{3, 4, 12}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
	if math.Abs(l2(got)-1) > 1e-5 {
		t.Fatalf("norm=%f", l2(got))
	}
	if math.Abs(float64(got[0]-0.6)) > 1e-5 || math.Abs(float64(got[1]-0.8)) > 1e-5 {
		t.Fatalf("%v", got)
	}
}

func TestRegistryDefaultSHARegistered(t *testing.T) {
	t.Parallel()
	r := DefaultRegistry()
	for _, id := range []string{ModelEmbedMini, ModelNER} {
		e, ok := r.Get(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		if len(e.SHA256) != 64 {
			t.Fatalf("%s sha %q", id, e.SHA256)
		}
		if _, err := hex.DecodeString(e.SHA256); err != nil {
			t.Fatalf("%s sha not hex: %v", id, err)
		}
	}
}

func TestRegistryLookupAndHealth(t *testing.T) {
	t.Parallel()
	r := DefaultRegistry()
	e, ok := r.Get(ModelEmbedMini)
	if !ok || e.Dim != 384 || e.Type != TypeEmbedding {
		t.Fatalf("%+v", e)
	}
	if _, err := r.lookup("missing"); err == nil {
		t.Fatal("expected unknown")
	}
	if err := r.ValidateDim("missing", 1); err == nil {
		t.Fatal("expected unknown")
	}
	if err := r.VerifyArtifact("missing", "nope"); err == nil {
		t.Fatal("expected unknown")
	}
	if err := r.VerifyArtifact(ModelEmbedMini, filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("expected open error")
	}
	if _, err := ParseHealth([]byte("{")); err == nil {
		t.Fatal("expected malformed")
	}
	if _, err := ParseHealth([]byte(`{"dim":0}`)); err == nil {
		t.Fatal("expected missing dim")
	}
	h, err := ParseHealth([]byte(`{"dim":384}`))
	if err != nil || h.Dim != 384 {
		t.Fatalf("%+v %v", h, err)
	}
}

func TestRegistryCheckRuntimeOKAndErrors(t *testing.T) {
	t.Parallel()
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(RuntimeHealth{Dim: 384})
	}))
	t.Cleanup(okSrv.Close)
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", 503)
	}))
	t.Cleanup(failSrv.Close)
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "OK!")
	}))
	t.Cleanup(plainSrv.Close)
	dir := t.TempDir()
	art := filepath.Join(dir, "m.bin")
	if err := os.WriteFile(art, []byte("mini"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := shaFile(t, art)
	okReg := NewRegistry([]Entry{{
		ModelID: ModelEmbedMini, Dim: 384, SHA256: sum, Type: TypeEmbedding, Endpoint: okSrv.URL,
	}})
	if err := okReg.CheckRuntime(context.Background(), ModelEmbedMini, okSrv.Client()); err != nil {
		t.Fatal(err)
	}
	if err := okReg.Open(context.Background(), ModelEmbedMini, art, okSrv.Client()); err != nil {
		t.Fatal(err)
	}
	failReg := NewRegistry([]Entry{{
		ModelID: ModelEmbedMini, Dim: 384, Type: TypeEmbedding, Endpoint: failSrv.URL,
	}})
	if err := failReg.CheckRuntime(context.Background(), ModelEmbedMini, failSrv.Client()); err == nil {
		t.Fatal("expected health status")
	}
	plainReg := NewRegistry([]Entry{{
		ModelID: ModelEmbedMini, Dim: 384, Type: TypeEmbedding, Endpoint: plainSrv.URL,
	}})
	if err := plainReg.CheckRuntime(context.Background(), ModelEmbedMini, plainSrv.Client()); err == nil {
		t.Fatal("expected parse")
	}
	if err := okReg.CheckRuntime(context.Background(), "missing", okSrv.Client()); err == nil {
		t.Fatal("expected unknown")
	}
	if _, err := FetchHealth(context.Background(), "http://[", okSrv.Client()); err == nil {
		t.Fatal("expected bad url")
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := down.URL
	down.Close()
	if _, err := FetchHealth(context.Background(), url, nil); err == nil {
		t.Fatal("expected down")
	}
}

func TestTruncateMatryoshkaErrorsAndZero(t *testing.T) {
	t.Parallel()
	if _, err := TruncateMatryoshka([]float32{1, 2}, 0); err == nil {
		t.Fatal("expected range")
	}
	if _, err := TruncateMatryoshka([]float32{1, 2}, 3); err == nil {
		t.Fatal("expected range")
	}
	got, err := TruncateMatryoshka([]float32{0, 0, 0}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != 1 || got[1] != 0 {
		t.Fatalf("%v", got)
	}
	same, err := TruncateMatryoshka([]float32{0, 3, 4}, 3)
	if err != nil || math.Abs(l2(same)-1) > 1e-5 {
		t.Fatalf("%v %v", same, err)
	}
}

func shaFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
