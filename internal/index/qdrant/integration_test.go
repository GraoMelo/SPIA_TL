//go:build integration

package qdrant

// Real end-to-end ingest of corpus-mini into a live Qdrant instance
// (127.0.0.1:6333). Run with:
//
//	go test -tags integration -run TestQdrantIngestCorpusMini -v ./internal/index/qdrant/
//
// Requires `docker compose up -d` in deploy/qdrant first. Uses the
// deterministic embedder (384d) so no model download is needed; this is a
// smoke/throughput measurement of the arm-B store, not a recall measurement.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/ingest"
	"github.com/armorking/sepia/internal/modelclient"
	"github.com/armorking/sepia/internal/testdata/gen"
)

const benchCollection = "sepia-bench-mini"

func TestQdrantIngestCorpusMini(t *testing.T) {
	dir := t.TempDir()
	if err := gen.Generate(gen.KindMini, 42, dir); err != nil {
		t.Fatal(err)
	}

	deleteCollection(t, benchCollection)

	st := New(Config{Collection: benchCollection})
	ctx := context.Background()
	if err := st.Open(ctx, index.StoreConfig{}); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.EnsureSchema(ctx, 384); err != nil {
		t.Fatal(err)
	}

	p := &ingest.Pipeline{
		Store:    st,
		Embedder: modelclient.NewDeterministic(384),
		Clock:    evidence.FixedClock{T: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		Opts: ingest.Options{
			Roots:         []string{dir},
			SkipSlowQueue: true,
			StatePath:     filepath.Join(dir, "ingest-state.json"),
		},
	}

	t0 := time.Now()
	sum, runErr := p.Run(ctx, nil)
	elapsed := time.Since(t0)

	stats, statsErr := st.Stats(ctx)

	report := map[string]any{
		"arm":              "b",
		"corpus":           "corpus-mini",
		"seed":             42,
		"embedder":         "deterministic",
		"dim":              384,
		"status":           statusOf(runErr),
		"files_walked":     sum.Walked,
		"documents":        sum.Documents,
		"chunks":           sum.Chunks,
		"doc_dedup_hits":   sum.DocDedupHits,
		"embed_dedup_hits": sum.EmbedDedupHits,
		"elapsed_seconds":  elapsed.Seconds(),
		"store_points":     stats.Chunks,
		"store_documents":  stats.Documents,
		"failed":           len(sum.Failed),
		"deferred":         len(sum.Deferred),
		"error":            errString(runErr),
		"stats_error":      errString(statsErr),
	}

	js, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("--- QDRANT INGEST REPORT ---\n%s\n", js)
	t.Logf("files=%d documents=%d chunks=%d store_points=%d elapsed=%.3fs err=%v",
		sum.Walked, sum.Documents, sum.Chunks, stats.Chunks, elapsed.Seconds(), runErr)
}

func statusOf(err error) string {
	if err == nil {
		return "ok"
	}
	return "partial_failure"
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func deleteCollection(t *testing.T, name string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, "http://127.0.0.1:6333/collections/"+name, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// 200/404 both mean "collection is gone"; anything else is unexpected.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("delete collection %s: HTTP %d", name, resp.StatusCode)
	}
}