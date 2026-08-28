package native

import (
	"context"
	"errors"
	"strings"

	"github.com/armorking/sepia/internal/index"
)

func (s *Store) Search(ctx context.Context, q index.Query) ([]index.Hit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.db == nil {
		return nil, errors.New("native: not open")
	}
	if s.metaDirty {
		if err := s.reloadLocked(ctx); err != nil {
			return nil, err
		}
	}
	if q.TopK <= 0 {
		q.TopK = 10
	}
	filt := s.prefilter(q)
	wantVec := len(q.Vector) > 0 && q.Mode != "fts"
	wantFTS := q.Mode != "vec" && (strings.TrimSpace(q.Text) != "" || len(q.Keywords) > 0)
	var vecHits, ftsHits []index.Hit
	if wantVec {
		vecHits = s.vecSearch(ctx, q.Vector, q.TopK, filt)
	}
	if wantFTS {
		var err error
		ftsHits, err = s.ftsSearch(ctx, q, filt)
		if err != nil {
			return nil, err
		}
	}
	var out []index.Hit
	switch {
	case wantVec && wantFTS:
		out = index.FuseRRF(vecHits, ftsHits, index.DefaultRRFK)
	case wantVec:
		out = vecHits
	default:
		out = ftsHits
	}
	if len(out) > q.TopK {
		out = out[:q.TopK]
	}
	return out, ctx.Err()
}

func (s *Store) prefilter(q index.Query) rowFilter {
	if q.From == nil && q.To == nil && len(q.SourceTypes) == 0 {
		return rowFilter{}
	}
	want := map[string]struct{}{}
	for _, st := range q.SourceTypes {
		want[st] = struct{}{}
	}
	rows := map[int]struct{}{}
	for row, meta := range s.byRow {
		if !matchFilter(meta, q, want) {
			continue
		}
		rows[row] = struct{}{}
	}
	return rowFilter{active: true, rows: rows}
}

func matchFilter(meta chunkRow, q index.Query, want map[string]struct{}) bool {
	if len(want) > 0 {
		if _, ok := want[meta.sourceType]; !ok {
			return false
		}
	}
	if q.From != nil || q.To != nil {
		if !meta.hasDate {
			return false
		}
		if q.From != nil && meta.dateUnix < q.From.Unix() {
			return false
		}
		if q.To != nil && meta.dateUnix > q.To.Unix() {
			return false
		}
	}
	return true
}

func (s *Store) ftsSearch(ctx context.Context, q index.Query, filt rowFilter) ([]index.Hit, error) {
	match := buildMatch(q)
	if match == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT c.chunk_id, c.doc_id, bm25(chunks_fts) AS s, c.vec_row
FROM chunks_fts
JOIN chunks c ON c.rowid = chunks_fts.rowid
WHERE chunks_fts MATCH ?
ORDER BY s
LIMIT ?`, match, q.TopK*4+16)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []index.Hit
	for rows.Next() {
		var h index.Hit
		var vecRow int
		var bm float64
		if err := rows.Scan(&h.ChunkID, &h.DocID, &bm, &vecRow); err != nil {
			return nil, err
		}
		if !filt.ok(vecRow) {
			continue
		}
		h.Score = -bm
		h.Source = "fts"
		out = append(out, h)
		if len(out) >= q.TopK {
			break
		}
	}
	return out, rows.Err()
}

func buildMatch(q index.Query) string {
	parts := make([]string, 0, 1+len(q.Keywords))
	if t := strings.TrimSpace(q.Text); t != "" {
		parts = append(parts, quoteFTS(t))
	}
	for _, kw := range q.Keywords {
		kw = strings.TrimSpace(kw)
		if kw == "" {
			continue
		}
		parts = append(parts, quoteFTS(kw))
	}
	return strings.Join(parts, " AND ")
}

func quoteFTS(t string) string {
	if strings.ContainsAny(t, `- "`) {
		return `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
	}
	return t
}
