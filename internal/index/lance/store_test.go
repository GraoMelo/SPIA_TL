package lance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

func testStore(t *testing.T, f *fakeConn) *Store {
	t.Helper()
	s := New()
	s.conn = f
	s.killPID = func(int) error { return nil }
	s.stopProc = func(int) error { return nil }
	dir := t.TempDir()
	if err := s.Open(context.Background(), index.StoreConfig{Path: dir}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func makeChunks(n int) ([]evidence.Chunk, [][]float32) {
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("c-%05d", i)
		chunks[i] = evidence.Chunk{ChunkID: id, DocID: "d", ContentID: "h", Ordinal: i, Text: id}
		vecs[i] = []float32{float32(i)}
	}
	return chunks, vecs
}

func TestUpsertStreamsInBatches(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	chunks, vecs := makeChunks(10000)
	if err := s.UpsertChunks(context.Background(), chunks, vecs); err != nil {
		t.Fatal(err)
	}
	calls, accepted, _, _, _ := f.snapshot()
	if calls != 10 {
		t.Fatalf("messages=%d want 10", calls)
	}
	if accepted != 10000 {
		t.Fatalf("ack=%d want 10000", accepted)
	}
}

func TestUpsertOrderPreserved(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	chunks, vecs := makeChunks(250)
	if err := s.UpsertChunks(context.Background(), chunks, vecs); err != nil {
		t.Fatal(err)
	}
	_, _, order, _, _ := f.snapshot()
	if len(order) != 250 {
		t.Fatalf("len=%d", len(order))
	}
	for i, id := range order {
		want := fmt.Sprintf("c-%05d", i)
		if id != want {
			t.Fatalf("order[%d]=%s want %s", i, id, want)
		}
	}
}

func TestSidecarDownClassifiedError(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	f.down = true
	err := s.UpsertChunks(context.Background(), []evidence.Chunk{{ChunkID: "a"}}, [][]float32{{1}})
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, errors.New("connection refused")) {
		t.Fatal("generic error leaked")
	}
}

func TestBeginEndBulkCalledOnce(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	ctx := context.Background()
	if err := s.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, _, begin, end := f.snapshot()
	if begin != 1 || end != 1 {
		t.Fatalf("begin=%d end=%d", begin, end)
	}
}

func TestSearchAppliesDateFilter(t *testing.T) {
	from := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	f := &fakeConn{
		vecHits: []searchHit{{ChunkID: "a", DocID: "d", Score: 1, Source: "vec"}},
		ftsHits: []searchHit{{ChunkID: "b", DocID: "d", Score: 1, Source: "fts"}},
	}
	s := testStore(t, f)
	hits, err := s.Search(context.Background(), index.Query{From: &from, To: &to, TopK: 1, Text: "q", Mode: "hybrid"})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("topk len=%d", len(hits))
	}
	req := f.lastReq()
	if !req.HasFrom || !req.HasTo || req.FromUnixMs != from.UnixMilli() || req.ToUnixMs != to.UnixMilli() {
		t.Fatalf("filter %+v", req)
	}
}

func TestOpenKillsOrphanPID(t *testing.T) {
	dir := t.TempDir()
	if err := writePIDFile(pidPath(dir), 4242); err != nil {
		t.Fatal(err)
	}
	f := &fakeConn{}
	s := New()
	var killed int
	s.killPID = func(pid int) error { killed = pid; return nil }
	s.stopProc = func(int) error { return nil }
	s.startSidecar = func(context.Context, Config) (indexConn, int, error) { return f, 99, nil }
	if err := s.Open(context.Background(), index.StoreConfig{Path: dir, AutoStart: true}); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if killed != 4242 {
		t.Fatalf("killed=%d", killed)
	}
	data, err := os.ReadFile(pidPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "99" {
		t.Fatalf("pid file %q", data)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	s := testStore(t, &fakeConn{})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRegisteredName(t *testing.T) {
	st, err := index.Get("lance")
	if err != nil || st == nil {
		t.Fatalf("%v %v", st, err)
	}
}

func TestOpenNoConnection(t *testing.T) {
	s := New()
	s.killPID = func(int) error { return nil }
	err := s.Open(context.Background(), index.StoreConfig{Path: t.TempDir()})
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenAutoStartDefault(t *testing.T) {
	s := New()
	s.killPID = func(int) error { return nil }
	err := s.Open(context.Background(), index.StoreConfig{Path: t.TempDir(), AutoStart: true})
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	s.cfg.Binary = "sepia-index"
	_, _, err = defaultStart(context.Background(), s.cfg)
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenEndpointDial(t *testing.T) {
	f := &fakeConn{}
	s := New()
	s.killPID = func(int) error { return nil }
	s.stopProc = func(int) error { return nil }
	s.dial = func(_ context.Context, ep string) (indexConn, error) {
		if ep != "127.0.0.1:9" {
			t.Fatalf("ep %s", ep)
		}
		return f, nil
	}
	if err := s.Open(context.Background(), index.StoreConfig{Path: t.TempDir(), Endpoint: "127.0.0.1:9"}); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err := defaultDial(context.Background(), "")
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	_, err = defaultDial(context.Background(), "x")
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenHealthFailAborts(t *testing.T) {
	f := &fakeConn{statsErr: errors.New("boom")}
	s := New()
	s.conn = f
	s.killPID = func(int) error { return nil }
	s.stopProc = func(int) error { return nil }
	err := s.Open(context.Background(), index.StoreConfig{Path: t.TempDir()})
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if s.conn != nil {
		t.Fatal("conn not cleared")
	}
}

func TestOpenKillOrphanError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(pidPath(dir), []byte("7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.killPID = func(int) error { return errors.New("nope") }
	if err := s.Open(context.Background(), index.StoreConfig{Path: dir}); err == nil {
		t.Fatal("expected error")
	}
}

func TestOpenInvalidPIDFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(pidPath(dir), []byte("nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New()
	if err := s.Open(context.Background(), index.StoreConfig{Path: dir}); err == nil {
		t.Fatal("expected error")
	}
}

func TestEnsureSchemaStats(t *testing.T) {
	f := &fakeConn{stats: statsResponse{Chunks: 3, Documents: 2, Dim: 8, IndexBytes: 11}}
	s := testStore(t, f)
	if err := s.EnsureSchema(context.Background(), 8); err != nil {
		t.Fatal(err)
	}
	if f.schemaDim != 8 {
		t.Fatalf("dim=%d", f.schemaDim)
	}
	st, err := s.Stats(context.Background())
	if err != nil || st.Chunks != 3 || st.Dim != 8 {
		t.Fatalf("%v %+v", err, st)
	}
}

func TestUpsertMismatchAndAck(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	if err := s.UpsertChunks(context.Background(), []evidence.Chunk{{ChunkID: "a"}}, nil); err == nil {
		t.Fatal("expected mismatch")
	}
	f.ackWrong = true
	if err := s.UpsertChunks(context.Background(), []evidence.Chunk{{ChunkID: "a"}}, [][]float32{{1}}); err == nil {
		t.Fatal("expected ack")
	}
}

func TestUpsertCanceled(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	chunks, vecs := makeChunks(1)
	if err := s.UpsertChunks(ctx, chunks, vecs); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestMethodsAfterClose(t *testing.T) {
	s := testStore(t, &fakeConn{})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureSchema(context.Background(), 1); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if err := s.BeginBulk(context.Background()); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if err := s.EndBulk(context.Background()); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Search(context.Background(), index.Query{}); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Stats(context.Background()); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestSearchSidecarDown(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	f.down = true
	if _, err := s.Search(context.Background(), index.Query{}); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Stats(context.Background()); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestCloseJoinsConnError(t *testing.T) {
	boom := errors.New("close fail")
	s := testStore(t, &fakeConn{closeErr: boom})
	if err := s.Close(); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestClassify(t *testing.T) {
	if classify(nil) != nil {
		t.Fatal("nil")
	}
	if !errors.Is(classify(ErrSidecarDown), ErrSidecarDown) {
		t.Fatal("passthrough")
	}
	if !errors.Is(classify(context.Canceled), context.Canceled) {
		t.Fatal("cancel")
	}
	if !errors.Is(classify(context.DeadlineExceeded), context.DeadlineExceeded) {
		t.Fatal("deadline")
	}
}

func TestEmptyPIDFileAndWrite(t *testing.T) {
	dir := t.TempDir()
	p := pidPath(dir)
	if err := os.WriteFile(p, []byte(" \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pid, err := readPIDFile(p)
	if err != nil || pid != 0 {
		t.Fatalf("%d %v", pid, err)
	}
	if _, err := readPIDFile(filepath.Join(dir, "missing.pid")); err != nil {
		t.Fatal(err)
	}
	if err := writePIDFile(p, 3); err != nil {
		t.Fatal(err)
	}
}

func TestBeginBulkDown(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	f.down = true
	if err := s.BeginBulk(context.Background()); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if err := s.EndBulk(context.Background()); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
	if err := s.EnsureSchema(context.Background(), 4); !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenDialError(t *testing.T) {
	s := New()
	s.killPID = func(int) error { return nil }
	s.dial = func(context.Context, string) (indexConn, error) { return nil, errors.New("dial") }
	err := s.Open(context.Background(), index.StoreConfig{Path: t.TempDir(), Endpoint: "127.0.0.1:1"})
	if !errors.Is(err, ErrSidecarDown) {
		t.Fatalf("got %v", err)
	}
}

func TestEmptyUpsert(t *testing.T) {
	f := &fakeConn{}
	s := testStore(t, f)
	if err := s.UpsertChunks(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	calls, _, _, _, _ := f.snapshot()
	if calls != 0 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestQueryToSearchAndHits(t *testing.T) {
	from := time.Unix(1, 0).UTC()
	q := index.Query{Text: "t", Vector: []float32{1}, Keywords: []string{"k"}, From: &from, Entities: []string{"e"}, SourceTypes: []string{"s"}, TopK: 5, Mode: "m"}
	req := queryToSearch(q)
	if !req.HasFrom || req.HasTo || req.Text != "t" {
		t.Fatalf("%+v", req)
	}
	hits := toHits([]searchHit{{ChunkID: "c", DocID: "d", Score: 1.5, Source: "vec"}})
	if hits[0].ChunkID != "c" || hits[0].Score != 1.5 {
		t.Fatalf("%v", hits)
	}
}
