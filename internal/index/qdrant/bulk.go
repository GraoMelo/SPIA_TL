package qdrant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

type point struct {
	ID      string         `json:"id"`
	Vector  []float32      `json:"vector"`
	Payload map[string]any `json:"payload"`
}

func (s *Store) BeginBulk(ctx context.Context) error {
	s.ensureClient()
	if err := s.patchHNSW(ctx, 0); err != nil {
		return err
	}
	s.bulk = true
	return nil
}

func (s *Store) EndBulk(ctx context.Context) error {
	s.ensureClient()
	m := s.spec.HNSWM
	if m <= 0 {
		m = s.cfg.HNSWM
	}
	var acc error
	if err := s.patchHNSW(ctx, m); err != nil {
		acc = err
	}
	if err := s.waitGreen(ctx); acc == nil && err != nil {
		acc = err
	}
	s.bulk = false
	return acc
}

func (s *Store) UpsertChunks(ctx context.Context, chunks []evidence.Chunk, vecs [][]float32) error {
	s.ensureClient()
	points, err := buildPoints(chunks, vecs)
	if err != nil {
		return err
	}
	if len(points) == 0 {
		return nil
	}
	return s.upsertBatches(ctx, splitPoints(points, s.cfg.BatchSize))
}

func (s *Store) patchHNSW(ctx context.Context, m int) error {
	payload, err := json.Marshal(map[string]any{"hnsw_config": map[string]any{"m": m}})
	if err != nil {
		return err
	}
	_, err = s.requestRetry(ctx, http.MethodPatch, s.collectionPath(), nil, payload)
	return err
}

func (s *Store) waitGreen(ctx context.Context) error {
	for i := 0; i < s.cfg.MaxPolls; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := s.collectionInfo(ctx)
		if err != nil {
			return err
		}
		if info.Result.Status == "green" {
			return nil
		}
		if err := s.cfg.Sleep(ctx, s.cfg.PollInterval); err != nil {
			return err
		}
	}
	return fmt.Errorf("qdrant: collection status not green")
}

func (s *Store) upsertBatches(ctx context.Context, batches [][]point) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sem := make(chan struct{}, s.cfg.Workers)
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
	for _, batch := range batches {
		if ctx.Err() != nil {
			setErr(ctx.Err())
			break
		}
		select {
		case <-ctx.Done():
			setErr(ctx.Err())
			continue
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(batch []point) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := s.upsertBatch(ctx, batch); err != nil {
				setErr(err)
			}
		}(batch)
	}
	wg.Wait()
	return first
}

func (s *Store) upsertBatch(ctx context.Context, batch []point) error {
	payload, err := json.Marshal(map[string]any{"points": batch})
	if err != nil {
		return err
	}
	_, err = s.requestRetry(ctx, http.MethodPut, s.pointsPath(), s.upsertWait(), payload)
	return err
}

func (s *Store) upsertWait() url.Values {
	if s.bulk {
		return url.Values{"wait": {"false"}}
	}
	return url.Values{"wait": {"true"}}
}

func buildPoints(chunks []evidence.Chunk, vecs [][]float32) ([]point, error) {
	if len(chunks) != len(vecs) {
		return nil, fmt.Errorf("qdrant: chunks %d != vectors %d", len(chunks), len(vecs))
	}
	out := make([]point, len(chunks))
	for i, c := range chunks {
		text := index.WireText(c.Text)
		out[i] = point{
			ID:     pointID(c.ChunkID),
			Vector: vecs[i],
			Payload: map[string]any{
				"chunk_id":   c.ChunkID,
				"doc_id":     c.DocID,
				"content_id": c.ContentID,
				"text":       text,
				"tokens":     tokenize(text),
			},
		}
	}
	return out, nil
}

func tokenize(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range s {
		if isTokenRune(r) {
			cur = append(cur, r)
			continue
		}
		flush()
	}
	flush()
	return out
}

func isTokenRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

func splitPoints(points []point, size int) [][]point {
	size = firstPositive(size, defaultBatchSize)
	var out [][]point
	for i := 0; i < len(points); i += size {
		end := i + size
		if end > len(points) {
			end = len(points)
		}
		out = append(out, points[i:end])
	}
	return out
}
