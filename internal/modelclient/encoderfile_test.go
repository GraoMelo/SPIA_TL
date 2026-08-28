package modelclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

func TestEncoderfileBatchOrderPreserved(t *testing.T) {
	t.Parallel()
	const n = 500
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			io.WriteString(w, "OK!")
			return
		}
		var req predictRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		results := make([]embedResult, len(req.Inputs))
		for i, text := range req.Inputs {
			var id float32
			fmt.Sscanf(text, "%f", &id)
			results[i] = embedResult{Embedding: []float32{id, 0, 0, 0}}
		}
		json.NewEncoder(w).Encode(embedWire{Results: results})
	}))
	t.Cleanup(srv.Close)
	c := NewEncoderfile(Config{
		BaseURL: srv.URL, Dim: 4, MaxBatch: 32, Concurrency: 4,
		ModelID: "embed", Route: "R1", Timeout: 5 * time.Second,
	})
	texts := make([]string, n)
	for i := range texts {
		texts[i] = fmt.Sprintf("%d", i)
	}
	got, err := c.Embed(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("len=%d", len(got))
	}
	for i, vec := range got {
		if len(vec) != 4 || vec[0] != float32(i) {
			t.Fatalf("order broken at %d: %v", i, vec)
		}
	}
}

func TestEncoderfileDimMismatchFails(t *testing.T) {
	t.Parallel()
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		vec := make([]float32, 512)
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{Embedding: vec}}})
	}, Config{Dim: 384, MaxBatch: 8})
	got, err := c.Embed(context.Background(), []string{"x"})
	if err == nil || got != nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if !strings.Contains(err.Error(), "dim mismatch") {
		t.Fatalf("err=%v", err)
	}
}

func TestEncoderfileShortResponseFails(t *testing.T) {
	t.Parallel()
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		results := make([]embedResult, 9)
		for i := range results {
			results[i] = embedResult{Embedding: []float32{1, 2, 3, 4}}
		}
		json.NewEncoder(w).Encode(embedWire{Results: results})
	}, Config{Dim: 4, MaxBatch: 64})
	texts := make([]string, 10)
	for i := range texts {
		texts[i] = fmt.Sprintf("%d", i)
	}
	got, err := c.Embed(context.Background(), texts)
	if err == nil || got != nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if !strings.Contains(err.Error(), "short response") {
		t.Fatalf("err=%v", err)
	}
}

func TestEncoderfileRetryOn5xx(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 2 {
			http.Error(w, "boom", 500)
			return
		}
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{Embedding: []float32{1, 0, 0, 0}}}})
	}, Config{Dim: 4, Retries: 2})
	got, err := c.Embed(context.Background(), []string{"ok"})
	if err != nil {
		t.Fatal(err)
	}
	if n.Load() != 3 || len(got) != 1 {
		t.Fatalf("calls=%d got=%v", n.Load(), got)
	}
}

func TestEncoderfileNoRetryOn4xx(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, "nope", 400)
	}, Config{Dim: 4, Retries: 2})
	got, err := c.Embed(context.Background(), []string{"x"})
	if err == nil || got != nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if n.Load() != 1 {
		t.Fatalf("calls=%d", n.Load())
	}
}

func TestEncoderfileTimeoutRespectsContext(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	release := make(chan struct{})
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}, Config{Dim: 4, Timeout: 30 * time.Second})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	got, err := c.Embed(ctx, []string{"x"})
	if err == nil || got != nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if ctx.Err() == nil && !strings.Contains(err.Error(), "context") {
		t.Fatalf("err=%v", err)
	}
}

func TestEncoderfileHealthCheckMessage(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	c := NewEncoderfile(Config{BaseURL: url, Route: "R2", Timeout: time.Second})
	err := c.Open(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "R2") {
		t.Fatalf("route missing: %v", err)
	}
}

func TestEncoderfileHappyPathAndNormalize(t *testing.T) {
	t.Parallel()
	var sawNormalize bool
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		var req predictRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Normalize != nil && *req.Normalize {
			sawNormalize = true
		}
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{
			Embeddings: []tokenEmbedding{{Embedding: []float32{0.1, 0.2, 0.3, 0.4}}},
		}}})
	}, Config{Dim: 4, Normalize: true})
	if c.Name() != ProviderEncoderfile || c.ModelID() != "embed" || c.Dim() != 4 || c.MaxBatch() != 64 {
		t.Fatalf("meta %+v", c.cfg)
	}
	if len(c.ModelSHA256()) != 64 {
		t.Fatalf("sha %s", c.ModelSHA256())
	}
	got, err := c.Embed(context.Background(), []string{"hello"})
	if err != nil {
		t.Fatal(err)
	}
	if !sawNormalize || len(got) != 1 || len(got[0]) != 4 {
		t.Fatalf("normalize=%v got=%v", sawNormalize, got)
	}
}

func TestEncoderfileMalformedBody(t *testing.T) {
	t.Parallel()
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "{not-json")
	}, Config{Dim: 4})
	if _, err := c.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected malformed")
	}
}

func TestEncoderfileRetryOn429(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			http.Error(w, "slow", 429)
			return
		}
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{Embedding: []float32{1, 2, 3, 4}}}})
	}, Config{Dim: 4, Retries: 2})
	if _, err := c.Embed(context.Background(), []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 2 {
		t.Fatalf("calls=%d", n.Load())
	}
}

func TestEncoderfileEmptyInput(t *testing.T) {
	t.Parallel()
	c := NewEncoderfile(Config{BaseURL: "http://127.0.0.1:1", Dim: 4})
	got, err := c.Embed(context.Background(), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got=%v err=%v", got, err)
	}
	tags, err := c.Tag(context.Background(), nil)
	if err != nil || len(tags) != 0 {
		t.Fatalf("tags=%v err=%v", tags, err)
	}
}

func TestEncoderfileOpenOKAndHealthStatus(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "OK!")
	})
	mux.HandleFunc("/predict", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{Embedding: []float32{1, 2, 3, 4}}}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := Open(context.Background(), Config{BaseURL: srv.URL, Dim: 4, ModelID: "m", ModelSHA256: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Open(context.Background()); err != nil {
		t.Fatal(err)
	}
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", 503)
	}))
	t.Cleanup(fail.Close)
	bad := NewEncoderfile(Config{BaseURL: fail.URL, Route: "R3"})
	err = bad.Open(context.Background())
	if err == nil || !strings.Contains(err.Error(), "R3") {
		t.Fatalf("err=%v", err)
	}
}

func TestEncoderfileMissingEmbedding(t *testing.T) {
	t.Parallel()
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{}}})
	}, Config{Dim: 4})
	if _, err := c.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected missing")
	}
}

func TestEncoderfilePartialBatchFails(t *testing.T) {
	t.Parallel()
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		var req predictRequest
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.Inputs) > 0 && req.Inputs[0] == "2" {
			http.Error(w, "mid", 500)
			return
		}
		results := make([]embedResult, len(req.Inputs))
		for i := range results {
			results[i] = embedResult{Embedding: []float32{1, 0, 0, 0}}
		}
		json.NewEncoder(w).Encode(embedWire{Results: results})
	}, Config{Dim: 4, MaxBatch: 2, Concurrency: 2, Retries: 0})
	got, err := c.Embed(context.Background(), []string{"0", "1", "2", "3", "4", "5"})
	if err == nil || got != nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

func TestEncoderfileTagBIO(t *testing.T) {
	t.Parallel()
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(tagWire{Results: []tagResult{{
			Tokens: []tokenClass{
				{TokenInfo: tokenInfo{Token: "[CLS]"}, Label: "O"},
				{TokenInfo: tokenInfo{Token: "John", Start: 0, End: 4}, Label: "B-PER", Score: 0.9},
				{TokenInfo: tokenInfo{Token: "Smith", Start: 5, End: 10}, Label: "I-PER", Score: 0.8},
				{TokenInfo: tokenInfo{Token: "in", Start: 11, End: 13}, Label: "O"},
				{TokenInfo: tokenInfo{Token: "Paris", Start: 14, End: 19}, Label: "B-LOC", Score: 0.7},
				{TokenInfo: tokenInfo{Token: "##ville", Start: 19, End: 24}, Label: "I-LOC", Score: 0.6},
				{TokenInfo: tokenInfo{Token: "ORG", Start: 25, End: 28}, Label: "ORG", Score: 0.5},
				{TokenInfo: tokenInfo{Token: "[SEP]"}, Label: "O"},
			},
		}}})
	}, Config{Dim: 4})
	got, err := c.Tag(context.Background(), []string{"John Smith in Parisville ORG"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0]) != 3 {
		t.Fatalf("%+v", got)
	}
	if got[0][0].Type != "PER" || got[0][0].Value != "John Smith" {
		t.Fatalf("per=%+v", got[0][0])
	}
	if got[0][1].Type != "LOC" || got[0][1].Value != "Parisville" {
		t.Fatalf("loc=%+v", got[0][1])
	}
	if got[0][2].Type != "ORG" || got[0][2].Value != "ORG" {
		t.Fatalf("org=%+v", got[0][2])
	}
}

func TestEncoderfileTagShortAndMalformed(t *testing.T) {
	t.Parallel()
	short := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(tagWire{Results: []tagResult{{}}})
	}, Config{Dim: 4})
	if _, err := short.Tag(context.Background(), []string{"a", "b"}); err == nil {
		t.Fatal("expected short")
	}
	bad := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "[]")
	}, Config{Dim: 4})
	if _, err := bad.Tag(context.Background(), []string{"a"}); err == nil {
		t.Fatal("expected malformed")
	}
}

func TestEncoderfileDefaultsAndBackoff(t *testing.T) {
	t.Parallel()
	c := NewEncoderfile(Config{})
	if c.Dim() != 384 || c.MaxBatch() != 64 || c.cfg.Retries != 2 || c.cfg.Concurrency != 4 {
		t.Fatalf("%+v", c.cfg)
	}
	if c.cfg.Route != "R1" || c.cfg.Timeout != 30*time.Second {
		t.Fatalf("%+v", c.cfg)
	}
	d := c.backoffDuration(0)
	if d <= 0 {
		t.Fatalf("backoff %s", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.waitRetry(ctx, 1); err == nil {
		t.Fatal("expected cancel")
	}
}

func TestEncoderfileCancelledBeforeRetry(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := NewEncoderfile(Config{BaseURL: "http://127.0.0.1:1", Dim: 4})
	if _, err := c.Embed(ctx, []string{"x"}); err == nil {
		t.Fatal("expected ctx err")
	}
}

func TestEncoderfileOpenConstructorFails(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", 503)
	}))
	url := srv.URL
	srv.Close()
	c, err := Open(context.Background(), Config{BaseURL: url, Route: "R1"})
	if err == nil || c != nil || !strings.Contains(err.Error(), "R1") {
		t.Fatalf("c=%v err=%v", c, err)
	}
}

func TestEncoderfileRetriesExhaustedAndTagError(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, "down", 500)
	}, Config{Dim: 4, Retries: 2})
	if _, err := c.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected exhaust")
	}
	if n.Load() != 3 {
		t.Fatalf("calls=%d", n.Load())
	}
	tagger := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", 400)
	}, Config{Dim: 4})
	if _, err := tagger.Tag(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected tag http")
	}
}

func TestEncoderfileCancelAfter5xx(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		http.Error(w, "boom", 500)
	}, Config{Dim: 4, Retries: 2})
	if _, err := c.Embed(ctx, []string{"x"}); err == nil {
		t.Fatal("expected cancel")
	}
}

func TestEncoderfileNetworkError(t *testing.T) {
	t.Parallel()
	c := NewEncoderfile(Config{BaseURL: "http://127.0.0.1:1", Dim: 4, Timeout: 200 * time.Millisecond, Retries: 1})
	if _, err := c.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected network")
	}
}

func TestEncoderfileNormalizeOff(t *testing.T) {
	t.Parallel()
	var saw *bool
	c := clientAgainst(t, func(w http.ResponseWriter, r *http.Request) {
		var req predictRequest
		json.NewDecoder(r.Body).Decode(&req)
		saw = req.Normalize
		json.NewEncoder(w).Encode(embedWire{Results: []embedResult{{Embedding: []float32{1, 2, 3, 4}}}})
	}, Config{Dim: 4, Normalize: false})
	if _, err := c.Embed(context.Background(), []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if saw != nil {
		t.Fatalf("normalize sent %v", *saw)
	}
}

func TestEncoderfileRoundTripBadURL(t *testing.T) {
	t.Parallel()
	c := NewEncoderfile(Config{BaseURL: "http://[", Route: "R1"})
	err := c.Open(context.Background())
	if err == nil || !strings.Contains(err.Error(), "R1") {
		t.Fatalf("err=%v", err)
	}
}

func TestJoinAndBioHelpers(t *testing.T) {
	t.Parallel()
	if joinToken("ab", "##cd") != "abcd" {
		t.Fatal("wordpiece")
	}
	p, typ, ok := bioSplit("")
	if ok || p != "" || typ != "" {
		t.Fatal("empty")
	}
	p, typ, ok = bioSplit("O")
	if ok {
		t.Fatal("O")
	}
	p, typ, ok = bioSplit("MISC")
	if !ok || p != "B" || typ != "MISC" {
		t.Fatalf("%s %s", p, typ)
	}
	if skipToken("hello") {
		t.Fatal("hello")
	}
	ents := entitiesFromTokens([]tokenClass{
		{TokenInfo: tokenInfo{Token: "A", Start: 0, End: 1}, Label: "B-PER", Score: 0.9},
		{TokenInfo: tokenInfo{Token: "B", Start: 2, End: 3}, Label: "B-PER", Score: 0.4},
	})
	if len(ents) != 2 {
		t.Fatalf("%+v", ents)
	}
}

func clientAgainst(t *testing.T, predict http.HandlerFunc, cfg Config) *Encoderfile {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "OK!")
	})
	mux.HandleFunc("/predict", predict)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg.BaseURL = srv.URL
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.ModelID == "" {
		cfg.ModelID = "embed"
	}
	if cfg.ModelSHA256 == "" {
		cfg.ModelSHA256 = strings.Repeat("a", 64)
	}
	return NewEncoderfile(cfg)
}

var _ evidence.Embedder = (*Encoderfile)(nil)
var _ evidence.Tagger = (*Encoderfile)(nil)
