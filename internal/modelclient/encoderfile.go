package modelclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

var (
	_ evidence.Embedder = (*Encoderfile)(nil)
	_ evidence.Tagger   = (*Encoderfile)(nil)
	_ Provider          = (*Encoderfile)(nil)
)

type Config struct {
	BaseURL     string
	Timeout     time.Duration
	MaxBatch    int
	Retries     int
	ModelID     string
	ModelSHA256 string
	Route       string
	Concurrency int
	Dim         int
	Normalize   bool
}

type Encoderfile struct {
	cfg       Config
	http      *http.Client
	sem       chan struct{}
	jitterSeq uint64
}

type predictRequest struct {
	Inputs    []string `json:"inputs"`
	Normalize *bool    `json:"normalize,omitempty"`
}

type embedWire struct {
	Results []embedResult `json:"results"`
}

type embedResult struct {
	Embedding  []float32        `json:"embedding"`
	Embeddings []tokenEmbedding `json:"embeddings"`
}

type tokenEmbedding struct {
	Embedding []float32 `json:"embedding"`
}

type tagWire struct {
	Results []tagResult `json:"results"`
}

type tagResult struct {
	Tokens []tokenClass `json:"tokens"`
}

type tokenClass struct {
	TokenInfo tokenInfo `json:"token_info"`
	Label     string    `json:"label"`
	Score     float64   `json:"score"`
}

type tokenInfo struct {
	Token string `json:"token"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

func NewEncoderfile(cfg Config) *Encoderfile {
	cfg = applyDefaults(cfg)
	return &Encoderfile{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
		sem:  make(chan struct{}, cfg.Concurrency),
	}
}

func Open(ctx context.Context, cfg Config) (*Encoderfile, error) {
	c := NewEncoderfile(cfg)
	if err := c.Open(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

func applyDefaults(cfg Config) Config {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxBatch <= 0 {
		cfg.MaxBatch = 64
	}
	if cfg.Retries <= 0 {
		cfg.Retries = 2
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 4
	}
	if cfg.Dim <= 0 {
		cfg.Dim = 384
	}
	if cfg.Route == "" {
		cfg.Route = "R1"
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:8080"
	}
	return cfg
}

func (c *Encoderfile) Name() string        { return ProviderEncoderfile }
func (c *Encoderfile) ModelID() string     { return c.cfg.ModelID }
func (c *Encoderfile) ModelSHA256() string { return c.cfg.ModelSHA256 }
func (c *Encoderfile) Dim() int            { return c.cfg.Dim }
func (c *Encoderfile) MaxBatch() int       { return c.cfg.MaxBatch }

func (c *Encoderfile) Open(ctx context.Context) error {
	code, _, err := c.roundTrip(ctx, http.MethodGet, "/health", nil)
	if err != nil {
		return fmt.Errorf("encoderfile sidecar down on route %s: %w", c.cfg.Route, err)
	}
	if code != http.StatusOK {
		return fmt.Errorf("encoderfile sidecar down on route %s: health status %d", c.cfg.Route, code)
	}
	return nil
}

func (c *Encoderfile) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	err := c.mapBatches(ctx, len(texts), func(ctx context.Context, start, end int) error {
		body, err := c.predictBytes(ctx, texts[start:end])
		if err != nil {
			return err
		}
		vecs, err := parseEmbeddings(body, end-start, c.cfg.Dim)
		if err != nil {
			return err
		}
		copy(out[start:end], vecs)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Encoderfile) Tag(ctx context.Context, texts []string) ([][]evidence.Entity, error) {
	out := make([][]evidence.Entity, len(texts))
	err := c.mapBatches(ctx, len(texts), func(ctx context.Context, start, end int) error {
		body, err := c.predictBytes(ctx, texts[start:end])
		if err != nil {
			return err
		}
		tags, err := parseTags(body, end-start)
		if err != nil {
			return err
		}
		copy(out[start:end], tags)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Encoderfile) mapBatches(ctx context.Context, n int, fn func(context.Context, int, int) error) error {
	if n == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	setErr := func(err error) {
		mu.Lock()
		if first == nil {
			first = err
			cancel()
		}
		mu.Unlock()
	}
	for start := 0; start < n; start += c.cfg.MaxBatch {
		end := min(start+c.cfg.MaxBatch, n)
		if ctx.Err() != nil {
			setErr(ctx.Err())
			break
		}
		select {
		case <-ctx.Done():
			setErr(ctx.Err())
			continue
		case c.sem <- struct{}{}:
		}
		wg.Add(1)
		go func(start, end int) {
			defer wg.Done()
			defer func() { <-c.sem }()
			if err := fn(ctx, start, end); err != nil {
				setErr(err)
			}
		}(start, end)
	}
	wg.Wait()
	return first
}

func (c *Encoderfile) predictBytes(ctx context.Context, texts []string) ([]byte, error) {
	req := predictRequest{Inputs: texts}
	if c.cfg.Normalize {
		flag := true
		req.Normalize = &flag
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return c.postPredict(ctx, payload)
}

func (c *Encoderfile) postPredict(ctx context.Context, payload []byte) ([]byte, error) {
	var last error
	attempts := c.cfg.Retries + 1
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if i > 0 {
			if err := c.waitRetry(ctx, i); err != nil {
				return nil, err
			}
		}
		code, body, err := c.roundTrip(ctx, http.MethodPost, "/predict", payload)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = err
			continue
		}
		if code >= 200 && code < 300 {
			return body, nil
		}
		last = fmt.Errorf("encoderfile HTTP %d", code)
		if !retryableStatus(code) {
			return nil, last
		}
	}
	return nil, last
}

func retryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

func (c *Encoderfile) waitRetry(ctx context.Context, attempt int) error {
	timer := time.NewTimer(c.backoffDuration(attempt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *Encoderfile) backoffDuration(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	base := time.Duration(1<<uint(attempt-1)) * 20 * time.Millisecond
	n := atomic.AddUint64(&c.jitterSeq, 1)
	r := rand.New(rand.NewSource(int64(n)))
	jitter := time.Duration(r.Int63n(int64(base) + 1))
	return base + jitter
}

func (c *Encoderfile) roundTrip(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	url := strings.TrimRight(c.cfg.BaseURL, "/") + path
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

func parseEmbeddings(data []byte, want, dim int) ([][]float32, error) {
	var wire embedWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return nil, fmt.Errorf("malformed encoderfile body: %w", err)
	}
	if len(wire.Results) != want {
		return nil, fmt.Errorf("encoderfile short response: got %d want %d", len(wire.Results), want)
	}
	out := make([][]float32, want)
	for i, result := range wire.Results {
		vec, err := embeddingVector(result)
		if err != nil {
			return nil, err
		}
		if len(vec) != dim {
			return nil, fmt.Errorf("encoderfile dim mismatch: got %d want %d", len(vec), dim)
		}
		out[i] = vec
	}
	return out, nil
}

func embeddingVector(result embedResult) ([]float32, error) {
	if len(result.Embedding) > 0 {
		return result.Embedding, nil
	}
	if len(result.Embeddings) == 0 {
		return nil, fmt.Errorf("encoderfile missing embedding")
	}
	return result.Embeddings[0].Embedding, nil
}

func parseTags(data []byte, want int) ([][]evidence.Entity, error) {
	var wire tagWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return nil, fmt.Errorf("malformed encoderfile body: %w", err)
	}
	if len(wire.Results) != want {
		return nil, fmt.Errorf("encoderfile short response: got %d want %d", len(wire.Results), want)
	}
	out := make([][]evidence.Entity, want)
	for i, result := range wire.Results {
		out[i] = entitiesFromTokens(result.Tokens)
	}
	return out, nil
}

func entitiesFromTokens(tokens []tokenClass) []evidence.Entity {
	var out []evidence.Entity
	var cur evidence.Entity
	open := false
	for _, tok := range tokens {
		if skipToken(tok.TokenInfo.Token) {
			if open {
				out = append(out, cur)
				open = false
			}
			continue
		}
		prefix, typ, ok := bioSplit(tok.Label)
		if !ok {
			if open {
				out = append(out, cur)
				open = false
			}
			continue
		}
		if prefix == "B" || !open || cur.Type != typ {
			if open {
				out = append(out, cur)
			}
			cur = evidence.Entity{
				Type:       typ,
				Value:      tok.TokenInfo.Token,
				Start:      tok.TokenInfo.Start,
				End:        tok.TokenInfo.End,
				Confidence: tok.Score,
			}
			open = true
			continue
		}
		cur.Value = joinToken(cur.Value, tok.TokenInfo.Token)
		cur.End = tok.TokenInfo.End
		if tok.Score < cur.Confidence {
			cur.Confidence = tok.Score
		}
	}
	if open {
		out = append(out, cur)
	}
	return out
}

func skipToken(tok string) bool {
	return tok == "[CLS]" || tok == "[SEP]" || tok == "[PAD]"
}

func bioSplit(label string) (prefix, typ string, ok bool) {
	if label == "" || label == "O" {
		return "", "", false
	}
	i := strings.IndexByte(label, '-')
	if i <= 0 {
		return "B", label, true
	}
	return label[:i], label[i+1:], true
}

func joinToken(prev, tok string) string {
	if strings.HasPrefix(tok, "##") {
		return prev + strings.TrimPrefix(tok, "##")
	}
	return prev + " " + tok
}
