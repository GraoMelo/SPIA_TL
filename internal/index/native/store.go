package native

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/armorking/sepia/internal/index"
	_ "modernc.org/sqlite"
)

func init() {
	index.Register("native", func() index.Store { return New(Options{}) })
}

type Options struct {
	ShardMaxBytes int64
	ShardMaxVecs  int
	BulkBatch     int
	Int8Refine    int
	TruncateDim   int
	CacheKiB      int
	MmapSize      int64
	DisableInt8   bool
}

func (o *Options) apply() {
	if o.ShardMaxBytes <= 0 {
		o.ShardMaxBytes = 256 << 20
	}
	if o.BulkBatch <= 0 {
		o.BulkBatch = 10000
	}
	if o.Int8Refine <= 0 {
		o.Int8Refine = 100
	}
	if o.CacheKiB == 0 {
		o.CacheKiB = 65536
	}
	if o.MmapSize == 0 {
		o.MmapSize = 256 << 20
	}
}

type chunkRow struct {
	chunkID    string
	docID      string
	sourceType string
	dateUnix   int64
	hasDate    bool
}

type Store struct {
	opts        Options
	mu          sync.Mutex
	db          *sql.DB
	dir         string
	dim         int
	bulk        bool
	bulkSeen    int
	nextRow     int
	tx          *sql.Tx
	insChunk    *sql.Stmt
	insFTS      *sql.Stmt
	writer      *shardWriter
	shards      []mappedShard
	byRow       map[int]chunkRow
	metaDirty   bool
	lastScanned int
}

func New(opts Options) *Store {
	opts.apply()
	return &Store{opts: opts, byRow: map[int]chunkRow{}}
}

func (s *Store) Open(ctx context.Context, cfg index.StoreConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return errors.New("native: already open")
	}
	if cfg.Path == "" {
		return errors.New("native: empty path")
	}
	if err := os.MkdirAll(cfg.Path, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(cfg.Path, "shards"), 0o755); err != nil {
		return err
	}
	dbPath := filepath.Join(cfg.Path, "index.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return err
	}
	s.db = db
	s.dir = cfg.Path
	if err := applyOpenPragmas(ctx, db, s.opts); err != nil {
		s.db.Close()
		s.db = nil
		return err
	}
	return nil
}

func (s *Store) Stats(ctx context.Context) (index.Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return index.Stats{}, errors.New("native: not open")
	}
	var st index.Stats
	st.Dim = s.dim
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chunks`).Scan(&st.Chunks); err != nil {
		return index.Stats{}, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT doc_id) FROM chunks`).Scan(&st.Documents); err != nil {
		return index.Stats{}, err
	}
	var bytes int64
	_ = filepath.Walk(s.dir, func(_ string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return err
		}
		bytes += info.Size()
		return nil
	})
	st.IndexBytes = bytes
	return st, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Store) closeLocked() error {
	var errs []error
	s.closeStmts()
	if s.tx != nil {
		errs = append(errs, s.tx.Rollback())
		s.tx = nil
	}
	if err := closeWriter(s.writer); err != nil {
		errs = append(errs, err)
	}
	s.writer = nil
	unmapShards(s.shards)
	s.shards = nil
	if s.db != nil {
		errs = append(errs, s.db.Close())
		s.db = nil
	}
	s.bulk = false
	return errors.Join(errs...)
}
