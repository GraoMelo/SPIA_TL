package qdrant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/modelclient"
)

func TestPayloadIndexesCreatedBeforeUpsert(t *testing.T) {
	fake := &fakeQdrant{}
	st, _ := newTestStore(t, fake, Config{BatchSize: 256})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 4); err != nil {
		t.Fatal(err)
	}
	err := st.UpsertChunks(ctx, []evidence.Chunk{{ChunkID: "c", DocID: "d", ContentID: "x"}}, [][]float32{{1, 0, 0, 0}})
	if err != nil {
		t.Fatal(err)
	}
	recs := fake.records()
	firstIndex, firstUpsert := -1, -1
	var fields []string
	for i, rec := range recs {
		if rec.Method == http.MethodPut && strings.HasSuffix(rec.Path, "/index") {
			if firstIndex < 0 {
				firstIndex = i
			}
			fields = append(fields, indexField(t, rec.Body))
		}
		if rec.Method == http.MethodPut && strings.HasSuffix(rec.Path, "/points") && pointCount(t, rec.Body) > 0 {
			if firstUpsert < 0 {
				firstUpsert = i
			}
		}
	}
	if firstIndex < 0 || firstUpsert < 0 || firstIndex >= firstUpsert {
		t.Fatalf("index@%d upsert@%d", firstIndex, firstUpsert)
	}
	want := []string{"doc_id", "source_type", "event_date_start", "entities", "content_id"}
	if strings.Join(fields, ",") != strings.Join(want, ",") {
		t.Fatalf("fields %v", fields)
	}
}

func TestDimFromRegistryNotHardcoded(t *testing.T) {
	models := []struct {
		id  string
		dim int
	}{
		{modelclient.ModelEmbedMini, 384},
		{modelclient.ModelEmbedMulti, 1024},
	}
	reg := modelclient.DefaultRegistry()
	for _, tc := range models {
		fake := &fakeQdrant{}
		st, _ := newTestStore(t, fake, Config{Registry: reg, ModelID: tc.id})
		if err := st.EnsureSchema(context.Background(), 0); err != nil {
			t.Fatalf("%s: %v", tc.id, err)
		}
		got := collectionDim(t, fake)
		if got != tc.dim {
			t.Fatalf("%s dim=%d want %d", tc.id, got, tc.dim)
		}
	}
}

func TestOpenSearchStatsClose(t *testing.T) {
	fake := &fakeQdrant{}
	st, srv := newTestStore(t, fake, Config{Dim: 3})
	ctx := context.Background()
	if err := st.Open(ctx, index.StoreConfig{Endpoint: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureSchema(ctx, 3); err != nil {
		t.Fatal(err)
	}
	hits, err := st.Search(ctx, index.Query{Vector: []float32{1, 0, 0}, TopK: 5, Mode: "hybrid", Keywords: []string{"k"}})
	if err != nil || len(hits) != 1 || hits[0].ChunkID != "c1" || hits[0].Source != "qdrant-dense-keyword" {
		t.Fatalf("hits=%v err=%v", hits, err)
	}
	st.dim = 3
	stats, err := st.Stats(ctx)
	if err != nil || stats.Chunks != 3 || stats.Dim != 3 {
		t.Fatalf("stats=%v err=%v", stats, err)
	}
	if err := st.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureSchemaRejectsUnknownModel(t *testing.T) {
	st := New(Config{Registry: modelclient.DefaultRegistry(), ModelID: "missing", Sleep: nopSleep})
	if err := st.EnsureSchema(context.Background(), 0); err == nil {
		t.Fatal("expected error")
	}
}

func TestEnsureSchemaDimMismatch(t *testing.T) {
	st := New(Config{Registry: modelclient.DefaultRegistry(), ModelID: modelclient.ModelEmbedMini, Sleep: nopSleep})
	if err := st.EnsureSchema(context.Background(), 12); err == nil {
		t.Fatal("expected mismatch")
	}
}

func TestUpsertLengthMismatchAndEmpty(t *testing.T) {
	fake := &fakeQdrant{}
	st, _ := newTestStore(t, fake, Config{})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertChunks(ctx, []evidence.Chunk{{ChunkID: "a"}}, nil); err == nil {
		t.Fatal("expected mismatch")
	}
	if err := st.UpsertChunks(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSearchRequiresVector(t *testing.T) {
	fake := &fakeQdrant{}
	st, _ := newTestStore(t, fake, Config{})
	if _, err := st.Search(context.Background(), index.Query{Text: "x"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestWaitGreenGivesUp(t *testing.T) {
	fake := &fakeQdrant{statuses: []string{"yellow", "yellow", "yellow"}}
	st, _ := newTestStore(t, fake, Config{MaxPolls: 2})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.EndBulk(ctx); err == nil {
		t.Fatal("expected not green")
	}
}

func TestCreateCollectionConflictOK(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && !strings.Contains(r.URL.Path, "/index") && !strings.Contains(r.URL.Path, "/points") {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result":{"status":"green"}}`))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	st := New(Config{Endpoint: ts.URL, Sleep: nopSleep, HTTPClient: ts.Client(), Dim: 4})
	if err := st.EnsureSchema(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
}

func TestOpenReadyFailure(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(ts.Close)
	st := New(Config{Endpoint: ts.URL, Sleep: nopSleep, HTTPClient: ts.Client()})
	if err := st.Open(context.Background(), index.StoreConfig{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestRetryableAndBackoff(t *testing.T) {
	if !retryable(429) || !retryable(503) || retryable(400) || retryable(404) {
		t.Fatal("retryable")
	}
	if backoff(0) != 5*time.Millisecond || backoff(1) != 5*time.Millisecond || backoff(2) != 10*time.Millisecond {
		t.Fatalf("backoff")
	}
	if backoff(99) != backoff(8) {
		t.Fatal("cap")
	}
}

func TestApplyDefaultsClampAndResolveDim(t *testing.T) {
	c := applyDefaults(Config{BatchSize: 10, Endpoint: "", Collection: ""})
	if c.BatchSize != minBatchSize || c.Endpoint != defaultEndpoint || c.Collection != defaultCollection {
		t.Fatalf("%+v", c)
	}
	c = applyDefaults(Config{BatchSize: 9000})
	if c.BatchSize != maxBatchSize {
		t.Fatalf("batch %d", c.BatchSize)
	}
	d, err := resolveDim(Config{Dim: 77}, 0)
	if err != nil || d != 77 {
		t.Fatalf("dim %d %v", d, err)
	}
	d, err = resolveDim(Config{}, 12)
	if err != nil || d != 12 {
		t.Fatalf("schema dim %d %v", d, err)
	}
	if _, err := resolveDim(Config{}, 0); err == nil {
		t.Fatal("expected missing dim")
	}
	reg := modelclient.NewRegistry([]modelclient.Entry{{ModelID: "ner", Dim: 0}})
	if _, err := resolveDim(Config{Registry: reg, ModelID: "ner"}, 0); err == nil {
		t.Fatal("expected missing registry dim")
	}
}

func TestArmRegistered(t *testing.T) {
	s, err := index.Get(ArmName)
	if err != nil || s == nil {
		t.Fatalf("%v %v", s, err)
	}
}

func TestSourceForAndPayloadString(t *testing.T) {
	if sourceFor("hybrid") != "qdrant-dense-keyword" || sourceFor("") != "qdrant-dense" {
		t.Fatal("source")
	}
	if payloadString(nil, "x") != "" || payloadString(map[string]any{"a": 1}, "a") != "" {
		t.Fatal("payload")
	}
}

func TestParseHitsMalformed(t *testing.T) {
	if _, err := parseHits([]byte("{"), "s"); err == nil {
		t.Fatal("expected error")
	}
	hits, err := parseHits([]byte(`{"result":[{"score":1,"payload":{"chunk_id":"c"}}]}`), "s")
	if err != nil || hits[0].ChunkID != "c" {
		t.Fatalf("%v %v", hits, err)
	}
}

func TestSleepCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepWithContext(ctx, time.Hour); err == nil {
		t.Fatal("expected cancel")
	}
}

func TestRequestRetryContextCanceled(t *testing.T) {
	fake := &fakeQdrant{}
	st, _ := newTestStore(t, fake, Config{})
	st.ensureClient()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := st.requestRetry(ctx, http.MethodGet, "/readyz", nil, nil); err == nil {
		t.Fatal("expected cancel")
	}
}

func TestCreateCollectionHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("e", 240)))
	}))
	t.Cleanup(ts.Close)
	st := New(Config{Endpoint: ts.URL, Sleep: nopSleep, HTTPClient: ts.Client(), Dim: 4})
	if err := st.EnsureSchema(context.Background(), 4); err == nil {
		t.Fatal("expected error")
	}
}

func TestStatsMalformedCollection(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"result":true}`))
			return
		}
		_, _ = w.Write([]byte("{"))
	}))
	t.Cleanup(ts.Close)
	st := New(Config{Endpoint: ts.URL, Sleep: nopSleep, HTTPClient: ts.Client(), Dim: 4})
	ctx := context.Background()
	if err := st.EnsureSchema(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Stats(ctx); err == nil {
		t.Fatal("expected error")
	}
}

func TestWaitGreenCanceled(t *testing.T) {
	fake := &fakeQdrant{statuses: []string{"yellow", "yellow"}}
	st, _ := newTestStore(t, fake, Config{MaxPolls: 8})
	st.ensureClient()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := st.waitGreen(ctx); err == nil {
		t.Fatal("expected cancel")
	}
}

func TestRequestRetrySleepError(t *testing.T) {
	fake := &fakeQdrant{upsertCodes: []int{http.StatusTooManyRequests}}
	st, _ := newTestStore(t, fake, Config{Retries: 3, Workers: 1, BatchSize: 256})
	st.cfg.Sleep = func(context.Context, time.Duration) error { return context.Canceled }
	err := st.UpsertChunks(context.Background(), []evidence.Chunk{{ChunkID: "c", DocID: "d"}}, [][]float32{{1, 0}})
	if err == nil {
		t.Fatal("expected sleep error")
	}
}

func TestOpenDialError(t *testing.T) {
	st := New(Config{Endpoint: "http://127.0.0.1:1", Sleep: nopSleep, Timeout: time.Millisecond})
	if err := st.Open(context.Background(), index.StoreConfig{}); err == nil {
		t.Fatal("expected dial error")
	}
}

func TestSleepCompletes(t *testing.T) {
	if err := sleepWithContext(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func collectionDim(t *testing.T, fake *fakeQdrant) int {
	t.Helper()
	for _, rec := range fake.records() {
		if rec.Method != http.MethodPut || strings.Contains(rec.Path, "/index") || strings.Contains(rec.Path, "/points") {
			continue
		}
		var wrap struct {
			Vectors struct {
				Size int `json:"size"`
			} `json:"vectors"`
		}
		if err := json.Unmarshal(rec.Body, &wrap); err != nil {
			t.Fatal(err)
		}
		return wrap.Vectors.Size
	}
	t.Fatal("no create collection")
	return 0
}

func indexField(t *testing.T, body []byte) string {
	t.Helper()
	var wrap payloadIndexBody
	if err := json.Unmarshal(body, &wrap); err != nil {
		t.Fatal(err)
	}
	return wrap.FieldName
}
