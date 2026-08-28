package index

import (
	"context"
	"errors"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

var ErrSidecarDown = errors.New("index: sidecar down")

type StoreConfig struct {
	Path      string
	AutoStart bool
	Endpoint  string
}

type Query struct {
	Text        string
	Vector      []float32
	Keywords    []string
	From        *time.Time
	To          *time.Time
	Entities    []string
	SourceTypes []string
	TopK        int
	Mode        string
}

type Hit struct {
	ChunkID string  `json:"chunk_id"`
	DocID   string  `json:"doc_id"`
	Score   float64 `json:"score"`
	Source  string  `json:"source"`
}

type Stats struct {
	Chunks     int64 `json:"chunks"`
	Documents  int64 `json:"documents"`
	Dim        int   `json:"dim"`
	IndexBytes int64 `json:"index_bytes"`
}

type Store interface {
	Open(ctx context.Context, cfg StoreConfig) error
	EnsureSchema(ctx context.Context, dim int) error
	BeginBulk(ctx context.Context) error
	UpsertChunks(ctx context.Context, chunks []evidence.Chunk, vecs [][]float32) error
	EndBulk(ctx context.Context) error
	Search(ctx context.Context, q Query) ([]Hit, error)
	Stats(ctx context.Context) (Stats, error)
	Close() error
}
