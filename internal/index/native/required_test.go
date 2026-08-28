package native

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

func TestSchemaMigrationIdempotent(t *testing.T) {
	s := testStore(t, 4, Options{})
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := s.EnsureSchema(ctx, 4); err != nil {
			t.Fatalf("pass %d: %v", i, err)
		}
	}
}

func TestBulkInsertTransactionBoundary(t *testing.T) {
	s := testStore(t, 2, Options{BulkBatch: 10000, ShardMaxVecs: 20000, DisableInt8: true})
	const n = 25000
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		chunks[i] = mkChunk(i, "t")
		vecs[i] = []float32{1, 0}
	}
	bulkPut(t, s, chunks, vecs)
	st, err := s.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Chunks != n {
		t.Fatalf("chunks=%d want %d", st.Chunks, n)
	}
	if st.Documents != n {
		t.Fatalf("docs=%d", st.Documents)
	}
	if st.Dim != 2 || st.IndexBytes <= 0 {
		t.Fatalf("stats %+v", st)
	}
}

func TestFTS5DiacriticsInsensitive(t *testing.T) {
	s := testStore(t, 2, Options{DisableInt8: true})
	bulkPut(t, s, []evidence.Chunk{mkChunk(1, "sessão de trabalho")}, [][]float32{{1, 0}})
	hits, err := s.Search(context.Background(), index.Query{Text: "sessao", TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ChunkID != "c0001" {
		t.Fatalf("hits %+v", hits)
	}
}

func TestFTS5ExactTokenCVE(t *testing.T) {
	s := testStore(t, 2, Options{DisableInt8: true})
	chunks := []evidence.Chunk{
		mkChunk(1, "advisory CVE-2026-1234 exploited"),
		mkChunk(2, "CVE 2026 1234 split tokens"),
	}
	vecs := [][]float32{{1, 0}, {0, 1}}
	bulkPut(t, s, chunks, vecs)
	hits, err := s.Search(context.Background(), index.Query{Text: "CVE-2026-1234", TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].ChunkID != "c0001" {
		t.Fatalf("hits %+v", hits)
	}
	for _, h := range hits {
		if h.ChunkID == "c0002" {
			t.Fatalf("split tokens matched: %+v", hits)
		}
	}
}

func TestVectorScanTopK(t *testing.T) {
	dim := 8
	s := testStore(t, dim, Options{DisableInt8: true, ShardMaxVecs: 16})
	n := 12
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		chunks[i] = mkChunk(i, "v")
		vecs[i] = unit(dim, i)
	}
	bulkPut(t, s, chunks, vecs)
	q := unit(dim, 3)
	hits, err := s.Search(context.Background(), index.Query{Vector: q, TopK: 3, Mode: "vec"})
	if err != nil {
		t.Fatal(err)
	}
	ref := bruteTopK(vecs, q, 3)
	if len(hits) != 3 {
		t.Fatalf("len=%d", len(hits))
	}
	for i, idx := range ref {
		want := mkChunk(idx, "v").ChunkID
		if hits[i].ChunkID != want {
			t.Fatalf("rank %d got %s want %s (%+v)", i, hits[i].ChunkID, want, hits)
		}
	}
}

func TestVectorScanShardBoundary(t *testing.T) {
	dim := 4
	s := testStore(t, dim, Options{DisableInt8: true, ShardMaxVecs: 3})
	n := 10
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		chunks[i] = mkChunk(i, "s")
		vecs[i] = unit(dim, i%dim)
	}
	bulkPut(t, s, chunks, vecs)
	if len(s.shards) < 3 {
		t.Fatalf("shards=%d", len(s.shards))
	}
	hits, err := s.Search(context.Background(), index.Query{Vector: unit(dim, 0), TopK: 8, Mode: "vec"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 8 {
		t.Fatalf("k>shard: got %d", len(hits))
	}
}

func TestInt8QuantizationRecall(t *testing.T) {
	dim := 16
	s := testStore(t, dim, Options{DisableInt8: false, Int8Refine: 24, ShardMaxVecs: 128})
	n := 64
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	q := l2rand(1, dim)
	for i := 0; i < 10; i++ {
		v := append([]float32(nil), q...)
		v[i%dim] += 0.02 * float32(i+1)
		vecs[i] = normalize(v)
		chunks[i] = mkChunk(i, "near")
	}
	for i := 10; i < n; i++ {
		vecs[i] = l2rand(int64(100+i), dim)
		chunks[i] = mkChunk(i, "far")
	}
	bulkPut(t, s, chunks, vecs)
	hits, err := s.Search(context.Background(), index.Query{Vector: q, TopK: 10, Mode: "vec"})
	if err != nil {
		t.Fatal(err)
	}
	ref := bruteTopK(vecs, q, 10)
	got, want := make([]string, 0, 10), make([]string, 0, 10)
	for _, h := range hits {
		got = append(got, h.ChunkID)
	}
	for _, idx := range ref {
		want = append(want, mkChunk(idx, "").ChunkID)
	}
	if r := recallAt(got, want, 10); r < 0.9 {
		t.Fatalf("recall@10=%v got=%v want=%v", r, got, want)
	}
}

func TestPrefilterReducesScan(t *testing.T) {
	s := testStore(t, 4, Options{DisableInt8: true, ShardMaxVecs: 32})
	n := 20
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		chunks[i] = mkChunk(i, "p")
		vecs[i] = unit(4, 0)
	}
	bulkPut(t, s, chunks, vecs)
	from := time.Unix(1_700_000_000, 0).UTC()
	to := time.Unix(1_700_000_100, 0).UTC()
	_, err := s.db.Exec(`UPDATE chunks SET date_unix=?, source_type='mail' WHERE chunk_id IN ('c0001','c0002')`, from.Unix())
	if err != nil {
		t.Fatal(err)
	}
	s.metaDirty = true
	hits, err := s.Search(context.Background(), index.Query{
		Vector: unit(4, 0), TopK: 10, Mode: "vec", From: &from, To: &to, SourceTypes: []string{"mail"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.lastScanned != 2 {
		t.Fatalf("scanned=%d want 2 hits=%+v", s.lastScanned, hits)
	}
	if len(hits) != 2 {
		t.Fatalf("hits=%+v", hits)
	}
}

func TestFuseRRFSharedWithArmA(t *testing.T) {
	src, err := os.ReadFile("search.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "index.FuseRRF") {
		t.Fatal("native Search must call index.FuseRRF")
	}
	s := testStore(t, 2, Options{DisableInt8: true})
	chunks := []evidence.Chunk{
		mkChunk(1, "alpha session token"),
		mkChunk(2, "beta session token"),
		mkChunk(3, "gamma unrelated"),
	}
	vecs := [][]float32{{1, 0}, {0.9, 0.1}, {0, 1}}
	bulkPut(t, s, chunks, vecs)
	ctx := context.Background()
	q := index.Query{Text: "session", Vector: []float32{1, 0}, TopK: 3}
	vecHits, err := s.Search(ctx, index.Query{Vector: q.Vector, TopK: 3, Mode: "vec"})
	if err != nil {
		t.Fatal(err)
	}
	ftsHits, err := s.Search(ctx, index.Query{Text: q.Text, TopK: 3, Mode: "fts"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	want := index.FuseRRF(vecHits, ftsHits, index.DefaultRRFK)
	if len(want) > q.TopK {
		want = want[:q.TopK]
	}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range got {
		if got[i].ChunkID != want[i].ChunkID {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestWALRecoveryAfterKill(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	s := New(Options{BulkBatch: 10000, ShardMaxVecs: 1000, DisableInt8: true})
	if err := s.Open(ctx, index.StoreConfig{Path: dir}); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	chunks := make([]evidence.Chunk, 10)
	vecs := make([][]float32, 10)
	for i := 0; i < 10; i++ {
		chunks[i] = mkChunk(i, "w")
		vecs[i] = []float32{1, 0}
	}
	bulkPut(t, s, chunks, vecs)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(filteredEnv(), "SEPIA_WAL_DIR="+dir, "SEPIA_WAL_CHILD=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "ready")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(ready); err != nil {
		_ = killProcess(cmd.Process)
		_ = cmd.Wait()
		t.Fatal("child did not become ready")
	}
	_ = killProcess(cmd.Process)
	_ = cmd.Wait()
	time.Sleep(50 * time.Millisecond)
	s2 := New(Options{DisableInt8: true})
	var err error
	for i := 0; i < 20; i++ {
		err = s2.Open(ctx, index.StoreConfig{Path: dir})
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	if err := s2.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	st, err := s2.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Chunks != 10 {
		t.Fatalf("after kill chunks=%d", st.Chunks)
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("SEPIA_WAL_CHILD") == "1" {
		walChild(os.Getenv("SEPIA_WAL_DIR"))
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func filteredEnv() []string {
	out := make([]string, 0, 16)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "SEPIA_WAL_") {
			continue
		}
		out = append(out, e)
	}
	return out
}

func killProcess(p *os.Process) error {
	if p == nil {
		return nil
	}
	if err := p.Kill(); err == nil {
		return nil
	}
	return exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(p.Pid)).Run()
}

func walChild(dir string) {
	ctx := context.Background()
	s := New(Options{BulkBatch: 10000, ShardMaxVecs: 1000, DisableInt8: true})
	if err := s.Open(ctx, index.StoreConfig{Path: dir}); err != nil {
		os.Exit(2)
	}
	if err := s.EnsureSchema(ctx, 2); err != nil {
		os.Exit(2)
	}
	if err := s.BeginBulk(ctx); err != nil {
		os.Exit(2)
	}
	chunks := make([]evidence.Chunk, 40)
	vecs := make([][]float32, 40)
	for i := 0; i < 40; i++ {
		chunks[i] = mkChunk(100+i, "uncommitted")
		vecs[i] = []float32{0, 1}
	}
	if err := s.UpsertChunks(ctx, chunks, vecs); err != nil {
		os.Exit(2)
	}
	if err := os.WriteFile(filepath.Join(dir, "ready"), []byte("1"), 0o644); err != nil {
		os.Exit(2)
	}
}

func TestNoCGO(t *testing.T) {
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			if im.Path.Value == `"C"` {
				t.Errorf("%s imports C", e.Name())
			}
		}
	}
}
