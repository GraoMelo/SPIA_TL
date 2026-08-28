package native

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

func TestStoreErrorPaths(t *testing.T) {
	ctx := context.Background()
	s := New(Options{})
	if _, err := s.Stats(ctx); err == nil {
		t.Fatal("stats closed")
	}
	if _, err := s.Search(ctx, index.Query{Text: "x"}); err == nil {
		t.Fatal("search closed")
	}
	if err := s.EnsureSchema(ctx, 4); err == nil {
		t.Fatal("schema closed")
	}
	if err := s.BeginBulk(ctx); err == nil {
		t.Fatal("bulk closed")
	}
	if err := s.Open(ctx, index.StoreConfig{}); err == nil {
		t.Fatal("empty path")
	}
	s = testStore(t, 4, Options{DisableInt8: true})
	if err := s.Open(ctx, index.StoreConfig{Path: t.TempDir()}); err == nil {
		t.Fatal("already open")
	}
	if err := s.EnsureSchema(ctx, 0); err == nil {
		t.Fatal("dim 0")
	}
	if err := s.EnsureSchema(ctx, 8); err == nil {
		t.Fatal("dim mismatch")
	}
	if err := s.EndBulk(ctx); err == nil {
		t.Fatal("end without begin")
	}
	if err := s.UpsertChunks(ctx, nil, nil); err == nil {
		t.Fatal("upsert without bulk")
	}
	if err := s.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginBulk(ctx); err == nil {
		t.Fatal("double begin")
	}
	if err := s.UpsertChunks(ctx, []evidence.Chunk{mkChunk(0, "a")}, nil); err == nil {
		t.Fatal("len mismatch")
	}
	if err := s.UpsertChunks(ctx, []evidence.Chunk{mkChunk(0, "a")}, [][]float32{{1, 0, 0, 0, 0}}); err == nil {
		t.Fatal("dim mismatch")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.UpsertChunks(canceled, []evidence.Chunk{mkChunk(1, "a")}, [][]float32{{1, 0, 0, 0}}); err == nil {
		t.Fatal("canceled upsert")
	}
	if err := s.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search(canceled, index.Query{Text: "a"}); err == nil {
		t.Fatal("canceled search")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSearchKeywordsAndEmpty(t *testing.T) {
	s := testStore(t, 2, Options{DisableInt8: true, TruncateDim: 1})
	bulkPut(t, s, []evidence.Chunk{mkChunk(1, "alpha beta"), mkChunk(2, "gamma")}, [][]float32{{1, 0}, {0, 1}})
	ctx := context.Background()
	hits, err := s.Search(ctx, index.Query{Keywords: []string{"alpha"}, TopK: 5})
	if err != nil || len(hits) != 1 {
		t.Fatalf("kw %+v %v", hits, err)
	}
	hits, err = s.Search(ctx, index.Query{Text: `say "hi"`, TopK: 3})
	if err != nil {
		t.Fatal(err)
	}
	hits, err = s.Search(ctx, index.Query{Vector: []float32{1, 0}, TopK: 1, Mode: "vec"})
	if err != nil || len(hits) != 1 {
		t.Fatalf("vec %+v %v", hits, err)
	}
	hits, err = s.Search(ctx, index.Query{})
	if err != nil || len(hits) != 0 {
		t.Fatalf("empty %+v %v", hits, err)
	}
	st, err := index.Get("native")
	if err != nil || st == nil {
		t.Fatal(err)
	}
}

func TestReopenAppendsShard(t *testing.T) {
	s := testStore(t, 2, Options{ShardMaxVecs: 10, DisableInt8: true, BulkBatch: 100})
	ctx := context.Background()
	bulkPut(t, s, []evidence.Chunk{mkChunk(1, "a"), mkChunk(2, "b")}, [][]float32{{1, 0}, {0, 1}})
	w, err := s.openWriter()
	if err != nil {
		t.Fatal(err)
	}
	if w.count != 2 {
		t.Fatalf("append count=%d", w.count)
	}
	if err := closeWriter(w); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertChunks(ctx, []evidence.Chunk{mkChunk(3, "c")}, [][]float32{{1, 0}}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := s.Stats(ctx)
	if err != nil || st.Chunks != 3 {
		t.Fatalf("chunks %+v %v", st, err)
	}
	from := time.Unix(50, 0).UTC()
	to := time.Unix(60, 0).UTC()
	hits, err := s.Search(ctx, index.Query{Vector: []float32{1, 0}, Mode: "vec", From: &from, To: &to})
	if err != nil || len(hits) != 0 {
		t.Fatalf("no-date filter %+v %v", hits, err)
	}
	if _, err := s.Search(ctx, index.Query{Vector: []float32{1}, Mode: "vec"}); err != nil {
		t.Fatal(err)
	}
	empty := testStore(t, 2, Options{DisableInt8: true})
	hits, err = empty.Search(ctx, index.Query{Vector: []float32{1, 0}, Mode: "vec", TopK: 3})
	if err != nil || len(hits) != 0 {
		t.Fatalf("empty %+v %v", hits, err)
	}
	_, _ = s.Search(ctx, index.Query{Text: "a", Keywords: []string{"", "a"}, TopK: 2})
	emptyPath := filepath.Join(t.TempDir(), "empty.bin")
	if err := os.WriteFile(emptyPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := mapRO(emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.unmap(); err != nil {
		t.Fatal(err)
	}
	if _, err := mapRO(filepath.Join(t.TempDir(), "missing.bin")); err == nil {
		t.Fatal("missing map")
	}
}

func TestHelpers(t *testing.T) {
	if maxVecs(Options{ShardMaxBytes: 10}, 0) != 1 {
		t.Fatal("maxVecs dim0")
	}
	if maxVecs(Options{ShardMaxBytes: 8}, 4) != 1 {
		t.Fatal("maxVecs tiny")
	}
	z := normalize(make([]float32, 3))
	if z[0] != 0 {
		t.Fatal(z)
	}
	q, scale := quantize(nil)
	if len(q) != 0 || scale != 1 {
		t.Fatalf("%v %v", q, scale)
	}
	q, scale = quantize([]float32{0, 0})
	if scale != 1 || q[0] != 0 {
		t.Fatal(q, scale)
	}
	q, _ = quantize([]float32{10, -10})
	if q[0] != 127 || q[1] != -127 {
		t.Fatal(q)
	}
	if asF32(nil) != nil || asI8(nil) != nil {
		t.Fatal("nil")
	}
	if err := closeWriter(nil); err != nil {
		t.Fatal(err)
	}
	if err := joinNonNil(nil); err != nil {
		t.Fatal(err)
	}
	if err := joinNonNil([]error{nil, context.Canceled}); err == nil {
		t.Fatal("join")
	}
	h := newTopK(0)
	h.push(scored{row: 1, score: 1})
	if len(h.sorted()) != 0 {
		t.Fatal("k0")
	}
	tied := takeTop([]scored{{row: 2, score: 1}, {row: 1, score: 1}}, 2)
	if tied[0].row != 1 {
		t.Fatal(tied)
	}
	f := rowFilter{}
	if !f.ok(9) {
		t.Fatal("inactive")
	}
	if quoteFTS(`a"b`) == `a"b` {
		t.Fatal("quote")
	}
	if dataOf(nil) != nil {
		t.Fatal("dataOf")
	}
	if len(int8Bytes(nil)) != 0 {
		t.Fatal("i8")
	}
	_ = newTopK(-1)
	if shardOrEmpty(nil).count != 0 {
		t.Fatal("empty shard")
	}
	s := &Store{shards: []mappedShard{{count: 1}}}
	if s.hasInt8() {
		t.Fatal("missing i8")
	}
	if _, ok := s.floatRow(99); ok {
		t.Fatal("floatRow")
	}
}

func TestRecordScanBreakpoint(t *testing.T) {
	dim := 32
	n := 1024
	s := testStore(t, dim, Options{DisableInt8: true, ShardMaxVecs: 256})
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		chunks[i] = mkChunk(i, "b")
		vecs[i] = l2rand(int64(i+2), dim)
	}
	bulkPut(t, s, chunks, vecs)
	q := l2rand(7, dim)
	start := time.Now()
	if _, err := s.Search(context.Background(), index.Query{Vector: q, TopK: 10, Mode: "vec"}); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	nsPer := float64(elapsed.Nanoseconds()) / float64(n)
	report := map[string]any{
		"n": n, "dim": dim, "elapsed_ns": elapsed.Nanoseconds(),
		"ns_per_vec":  nsPer,
		"est_ms_200k": nsPer * 200000 / 1e6,
		"est_ms_2m":   nsPer * 2000000 / 1e6,
		"note":        "linear extrapolation from mmap scan; 200k often <50ms, 2M usually not",
	}
	root := filepath.Clean(filepath.Join("..", "..", "..", "reports", "bench", "arm-c"))
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scan-break.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}
