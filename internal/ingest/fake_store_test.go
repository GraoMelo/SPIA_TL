package ingest

import (
	"context"
	"sync"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/modelclient"
)

type fakeStore struct {
	mu     sync.Mutex
	chunks []evidence.Chunk
	vecs   [][]float32
}

func newFakeStore() *fakeStore { return &fakeStore{} }

func (f *fakeStore) Open(context.Context, index.StoreConfig) error { return nil }
func (f *fakeStore) EnsureSchema(context.Context, int) error       { return nil }
func (f *fakeStore) BeginBulk(context.Context) error               { return nil }
func (f *fakeStore) EndBulk(context.Context) error                 { return nil }
func (f *fakeStore) Close() error                                  { return nil }

func (f *fakeStore) UpsertChunks(_ context.Context, chunks []evidence.Chunk, vecs [][]float32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chunks = append(f.chunks, chunks...)
	f.vecs = append(f.vecs, vecs...)
	return nil
}

func (f *fakeStore) Search(context.Context, index.Query) ([]index.Hit, error) { return nil, nil }

func (f *fakeStore) Stats(context.Context) (index.Stats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return index.Stats{Chunks: int64(len(f.chunks)), Documents: int64(len(f.chunks)), Dim: 8}, nil
}

func (f *fakeStore) chunkIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, len(f.chunks))
	for i, c := range f.chunks {
		ids[i] = c.ChunkID
	}
	return ids
}

type countingEmbedder struct {
	inner *modelclient.Deterministic
	mu    sync.Mutex
	calls int
	texts int
}

func newCountingEmbedder() *countingEmbedder {
	return &countingEmbedder{inner: modelclient.NewDeterministic(8)}
}

func (c *countingEmbedder) ModelID() string     { return c.inner.ModelID() }
func (c *countingEmbedder) ModelSHA256() string { return c.inner.ModelSHA256() }
func (c *countingEmbedder) Dim() int            { return c.inner.Dim() }
func (c *countingEmbedder) MaxBatch() int       { return c.inner.MaxBatch() }

func (c *countingEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.mu.Lock()
	c.calls++
	c.texts += len(texts)
	c.mu.Unlock()
	return c.inner.Embed(ctx, texts)
}

func (c *countingEmbedder) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}
