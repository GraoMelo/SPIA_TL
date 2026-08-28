package qdrant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorded struct {
	Method string
	Path   string
	Query  string
	Body   []byte
}

type fakeQdrant struct {
	mu          sync.Mutex
	rec         []recorded
	upsertCodes []int
	upsertIdx   int
	statuses    []string
	statusIdx   int
}

func (f *fakeQdrant) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.rec = append(f.rec, recorded{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: append([]byte(nil), body...)})
	code := http.StatusOK
	if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/points") && !emptyPoints(body) {
		if f.upsertIdx < len(f.upsertCodes) {
			code = f.upsertCodes[f.upsertIdx]
			f.upsertIdx++
		}
	}
	status := "green"
	if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/collections/") && !strings.Contains(r.URL.Path, "/points") {
		if f.statusIdx < len(f.statuses) {
			status = f.statuses[f.statusIdx]
			f.statusIdx++
		}
	}
	f.mu.Unlock()
	if code != http.StatusOK {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(`{"status":{"error":"rejected"}}`))
		return
	}
	if r.URL.Path == "/readyz" {
		_, _ = w.Write([]byte("ok"))
		return
	}
	if strings.HasSuffix(r.URL.Path, "/search") {
		_ = json.NewEncoder(w).Encode(searchReply{Result: []searchPoint{{
			Score:   0.91,
			Payload: map[string]any{"chunk_id": "c1", "doc_id": "d1"},
		}}})
		return
	}
	_ = json.NewEncoder(w).Encode(collectionReply{Result: collectionResult{Status: status, PointsCount: 3}})
}

func (f *fakeQdrant) records() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recorded, len(f.rec))
	copy(out, f.rec)
	return out
}

func emptyPoints(body []byte) bool {
	var wrap struct {
		Points []json.RawMessage `json:"points"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return false
	}
	return len(wrap.Points) == 0
}

func nopSleep(context.Context, time.Duration) error { return nil }

func newTestStore(t *testing.T, fake *fakeQdrant, cfg Config) (*Store, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg.Endpoint = srv.URL
	cfg.Sleep = nopSleep
	cfg.HTTPClient = srv.Client()
	if cfg.Collection == "" {
		cfg.Collection = "sepia"
	}
	return New(cfg), srv
}
