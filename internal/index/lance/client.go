package lance

import (
	"context"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

type indexConn interface {
	EnsureSchema(ctx context.Context, dim int, path string) error
	BeginBulk(ctx context.Context) error
	Upsert(ctx context.Context, batch []upsertChunk) (upsertSummary, error)
	EndBulk(ctx context.Context) error
	Search(ctx context.Context, req searchRequest) (searchResponse, error)
	Stats(ctx context.Context) (statsResponse, error)
	Close() error
}

type upsertChunk struct {
	ChunkID   string
	DocID     string
	ContentID string
	Ordinal   int
	Page      int
	Section   string
	ByteStart int64
	ByteEnd   int64
	Text      string
	Vector    []float32
}

type upsertSummary struct {
	Accepted int64
	ChunkIDs []string
}

type searchRequest struct {
	Text        string
	Vector      []float32
	Keywords    []string
	FromUnixMs  int64
	ToUnixMs    int64
	HasFrom     bool
	HasTo       bool
	Entities    []string
	SourceTypes []string
	TopK        int
	Mode        string
}

type searchHit struct {
	ChunkID string
	DocID   string
	Score   float64
	Source  string
}

type searchResponse struct {
	Vec []searchHit
	FTS []searchHit
}

type statsResponse struct {
	Chunks     int64
	Documents  int64
	Dim        int
	IndexBytes int64
}

func chunkToUpsert(c evidence.Chunk, vec []float32) upsertChunk {
	return upsertChunk{
		ChunkID:   c.ChunkID,
		DocID:     c.DocID,
		ContentID: c.ContentID,
		Ordinal:   c.Ordinal,
		Page:      c.Page,
		Section:   c.Section,
		ByteStart: c.ByteStart,
		ByteEnd:   c.ByteEnd,
		Text:      c.Text,
		Vector:    vec,
	}
}

func queryToSearch(q index.Query) searchRequest {
	req := searchRequest{
		Text:        q.Text,
		Vector:      q.Vector,
		Keywords:    q.Keywords,
		Entities:    q.Entities,
		SourceTypes: q.SourceTypes,
		TopK:        q.TopK,
		Mode:        q.Mode,
	}
	if q.From != nil {
		req.HasFrom = true
		req.FromUnixMs = q.From.UTC().UnixMilli()
	}
	if q.To != nil {
		req.HasTo = true
		req.ToUnixMs = q.To.UTC().UnixMilli()
	}
	return req
}

func toHits(in []searchHit) []index.Hit {
	out := make([]index.Hit, len(in))
	for i, h := range in {
		out[i] = index.Hit{ChunkID: h.ChunkID, DocID: h.DocID, Score: h.Score, Source: h.Source}
	}
	return out
}

func statsFrom(r statsResponse) index.Stats {
	return index.Stats{Chunks: r.Chunks, Documents: r.Documents, Dim: r.Dim, IndexBytes: r.IndexBytes}
}
