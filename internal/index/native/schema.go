package native

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

const (
	ddlChunks = `CREATE TABLE IF NOT EXISTS chunks(
  chunk_id TEXT PRIMARY KEY, doc_id TEXT NOT NULL, content_id TEXT NOT NULL,
  page INTEGER, ordinal INTEGER, section TEXT,
  byte_start INTEGER, byte_end INTEGER, vec_row INTEGER,
  source_type TEXT NOT NULL DEFAULT '', date_unix INTEGER
)`
	ddlFTS        = `CREATE VIRTUAL TABLE IF NOT EXISTS chunks_fts USING fts5(text, content='', tokenize="unicode61 remove_diacritics 2 tokenchars '-'")`
	ddlVec        = `CREATE TABLE IF NOT EXISTS vec_shards(shard_id INTEGER PRIMARY KEY, path TEXT, count INTEGER, dim INTEGER)`
	ddlIdxDoc     = `CREATE INDEX IF NOT EXISTS idx_chunks_doc ON chunks(doc_id)`
	ddlIdxContent = `CREATE INDEX IF NOT EXISTS idx_chunks_content ON chunks(content_id)`
	ddlMeta       = `CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)`
	ddlEvents     = `CREATE TABLE IF NOT EXISTS timeline_events(
  event_id TEXT PRIMARY KEY,
  doc_id TEXT NOT NULL,
  chunk_id TEXT NOT NULL,
  event_date_start INTEGER NOT NULL,
  event_date_end INTEGER,
  date_precision TEXT NOT NULL,
  tz_source TEXT NOT NULL,
  event_type TEXT NOT NULL,
  event_summary TEXT NOT NULL,
  evidence_text TEXT NOT NULL,
  confidence REAL NOT NULL,
  provenance TEXT NOT NULL DEFAULT '[]'
)`
	ddlEvStart = `CREATE INDEX IF NOT EXISTS idx_ev_start ON timeline_events(event_date_start)`
	ddlEvType  = `CREATE INDEX IF NOT EXISTS idx_ev_type ON timeline_events(event_type, event_date_start)`
	ddlEvDoc   = `CREATE INDEX IF NOT EXISTS idx_ev_doc ON timeline_events(doc_id)`
	ddlEntities = `CREATE TABLE IF NOT EXISTS timeline_event_entities(
  event_id TEXT NOT NULL,
  entity_norm TEXT NOT NULL,
  event_date_start INTEGER NOT NULL,
  PRIMARY KEY (event_id, entity_norm)
)`
	ddlEvEnt = `CREATE INDEX IF NOT EXISTS idx_ev_entity ON timeline_event_entities(entity_norm, event_date_start)`
)

func (s *Store) EnsureSchema(ctx context.Context, dim int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return errors.New("native: not open")
	}
	if dim <= 0 {
		return errors.New("native: dim must be positive")
	}
	for _, q := range []string{
		ddlChunks, ddlFTS, ddlVec, ddlIdxDoc, ddlIdxContent, ddlMeta,
		ddlEvents, ddlEvStart, ddlEvType, ddlEvDoc, ddlEntities, ddlEvEnt,
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	var stored string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key='dim'`).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES ('dim', ?)`, strconv.Itoa(dim)); err != nil {
			return err
		}
		s.dim = dim
		return s.reloadLocked(ctx)
	}
	if err != nil {
		return err
	}
	have, err := strconv.Atoi(stored)
	if err != nil {
		return err
	}
	if have != dim {
		return fmt.Errorf("native: dim %d does not match stored %d", dim, have)
	}
	s.dim = dim
	return s.reloadLocked(ctx)
}

func applyOpenPragmas(ctx context.Context, db *sql.DB, opts Options) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA temp_store=MEMORY",
		fmt.Sprintf("PRAGMA mmap_size=%d", opts.MmapSize),
		fmt.Sprintf("PRAGMA cache_size=%d", -opts.CacheKiB),
		"PRAGMA busy_timeout=5000",
		"PRAGMA synchronous=FULL",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func setSynchronous(ctx context.Context, db *sql.DB, mode string) error {
	_, err := db.ExecContext(ctx, "PRAGMA synchronous="+mode)
	return err
}
