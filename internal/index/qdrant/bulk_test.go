package qdrant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func TestBulkDisablesAndRestoresHNSW(t *testing.T) {
	fake := &fakeQdrant{}
	st, _ := newTestStore(t, fake, Config{HNSWM: 16})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if err := st.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	var ms []int
	for _, rec := range fake.records() {
		if rec.Method != http.MethodPatch {
			continue
		}
		ms = append(ms, hnswM(t, rec.Body))
	}
	if len(ms) < 2 || ms[0] != 0 || ms[len(ms)-1] != 16 {
		t.Fatalf("hnsw m order %v", ms)
	}
}

func TestBulkBatchSizeRespected(t *testing.T) {
	fake := &fakeQdrant{}
	st, _ := newTestStore(t, fake, Config{BatchSize: 512, Workers: 4, Dim: 2})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	n := 10000
	chunks := make([]evidence.Chunk, n)
	vecs := make([][]float32, n)
	for i := 0; i < n; i++ {
		chunks[i] = evidence.Chunk{ChunkID: fmt.Sprintf("c%05d", i), DocID: "d", ContentID: "x"}
		vecs[i] = []float32{1, 0}
	}
	if err := st.UpsertChunks(ctx, chunks, vecs); err != nil {
		t.Fatal(err)
	}
	var sizes []int
	sum := 0
	for _, rec := range fake.records() {
		if rec.Method != http.MethodPut || !strings.HasSuffix(rec.Path, "/points") {
			continue
		}
		k := pointCount(t, rec.Body)
		if k == 0 {
			continue
		}
		if !strings.Contains(rec.Query, "wait=false") {
			t.Fatalf("bulk upsert wait query %q", rec.Query)
		}
		if k > 512 {
			t.Fatalf("batch %d > 512", k)
		}
		sizes = append(sizes, k)
		sum += k
	}
	if sum != n {
		t.Fatalf("sum=%d want %d batches=%v", sum, n, sizes)
	}
	if len(sizes) != 20 {
		t.Fatalf("batches=%d want 20 sizes=%v", len(sizes), sizes)
	}
}

func TestRetryOn429(t *testing.T) {
	fake := &fakeQdrant{upsertCodes: []int{http.StatusTooManyRequests, http.StatusTooManyRequests, http.StatusOK}}
	var sleeps []time.Duration
	st, _ := newTestStore(t, fake, Config{Retries: 3, Workers: 1, BatchSize: 256})
	st.cfg.Sleep = func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	err := st.UpsertChunks(ctx, []evidence.Chunk{{ChunkID: "c", DocID: "d"}}, [][]float32{{1, 0}})
	if err != nil {
		t.Fatal(err)
	}
	if fake.upsertIdx != 3 {
		t.Fatalf("attempts=%d want 3", fake.upsertIdx)
	}
	if len(sleeps) != 2 || sleeps[0] >= sleeps[1] {
		t.Fatalf("backoff sleeps %v", sleeps)
	}
}

func TestNoRetryOn400(t *testing.T) {
	fake := &fakeQdrant{upsertCodes: []int{http.StatusBadRequest}}
	st, _ := newTestStore(t, fake, Config{Retries: 5, Workers: 1, BatchSize: 256})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	err := st.UpsertChunks(ctx, []evidence.Chunk{{ChunkID: "c", DocID: "d"}}, [][]float32{{1, 0}})
	if err == nil {
		t.Fatal("expected error")
	}
	if fake.upsertIdx != 1 {
		t.Fatalf("attempts=%d want 1", fake.upsertIdx)
	}
}

func TestEndBulkWaitsForGreen(t *testing.T) {
	fake := &fakeQdrant{statuses: []string{"yellow", "yellow", "green"}}
	st, _ := newTestStore(t, fake, Config{MaxPolls: 8})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, rec := range fake.records() {
		if rec.Method == http.MethodGet && strings.HasSuffix(rec.Path, "/collections/sepia") {
			got = append(got, "get")
		}
	}
	if len(got) < 3 {
		t.Fatalf("collection polls=%d want >=3", len(got))
	}
	if fake.statusIdx != 3 {
		t.Fatalf("status consumes=%d", fake.statusIdx)
	}
}

func TestEndBulkNoEmptyPointFlush(t *testing.T) {
	fake := &fakeQdrant{statuses: []string{"green"}}
	st, _ := newTestStore(t, fake, Config{HNSWM: 16})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	for _, rec := range fake.records() {
		if rec.Method == http.MethodPut && strings.HasSuffix(rec.Path, "/points") && pointCount(t, rec.Body) == 0 {
			t.Fatalf("EndBulk issued an empty points update (rejected by Qdrant as Empty update request)")
		}
	}
}

func hnswM(t *testing.T, body []byte) int {
	t.Helper()
	var wrap struct {
		HnswConfig struct {
			M int `json:"m"`
		} `json:"hnsw_config"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		t.Fatal(err)
	}
	return wrap.HnswConfig.M
}

func pointCount(t *testing.T, body []byte) int {
	t.Helper()
	var wrap struct {
		Points []json.RawMessage `json:"points"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		t.Fatal(err)
	}
	return len(wrap.Points)
}
