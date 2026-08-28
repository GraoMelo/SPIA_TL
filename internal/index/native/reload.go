package native

import (
	"context"
	"database/sql"
	"path/filepath"
)

func (s *Store) reloadLocked(ctx context.Context) error {
	unmapShards(s.shards)
	s.shards = nil
	s.byRow = map[int]chunkRow{}
	if err := s.loadMeta(ctx); err != nil {
		return err
	}
	if err := s.loadShards(ctx); err != nil {
		return err
	}
	s.metaDirty = false
	return nil
}

func (s *Store) loadMeta(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT chunk_id, doc_id, vec_row, source_type, date_unix FROM chunks`)
	if err != nil {
		return err
	}
	defer rows.Close()
	maxRow := -1
	for rows.Next() {
		var row chunkRow
		var vecRow int
		var date sql.NullInt64
		if err := rows.Scan(&row.chunkID, &row.docID, &vecRow, &row.sourceType, &date); err != nil {
			return err
		}
		row.hasDate = date.Valid
		row.dateUnix = date.Int64
		s.byRow[vecRow] = row
		if vecRow > maxRow {
			maxRow = vecRow
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.nextRow = maxRow + 1
	if maxRow < 0 {
		s.nextRow = 0
	}
	return nil
}

func (s *Store) loadShards(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT shard_id, path, count, dim FROM vec_shards ORDER BY shard_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	base := 0
	var shards []mappedShard
	for rows.Next() {
		var id, count, dim int
		var rel string
		if err := rows.Scan(&id, &rel, &count, &dim); err != nil {
			unmapShards(shards)
			return err
		}
		sh := mappedShard{id: id, count: count, dim: dim, base: base}
		f32, err := mapRO(filepath.Join(s.dir, filepath.FromSlash(rel)))
		if err != nil {
			unmapShards(shards)
			return err
		}
		sh.f32 = f32
		if m, err := mapRO(shardFile(s.dir, id, "i8")); err == nil {
			sh.i8 = m
		}
		if m, err := mapRO(shardFile(s.dir, id, "scale")); err == nil {
			sh.scale = m
		}
		shards = append(shards, sh)
		base += count
	}
	if err := rows.Err(); err != nil {
		unmapShards(shards)
		return err
	}
	s.shards = shards
	return nil
}
