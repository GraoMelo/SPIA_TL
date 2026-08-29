package lance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

var (
	ErrSidecarDown             = index.ErrSidecarDown
	_              index.Store = (*Store)(nil)
)

func init() {
	index.Register("lance", func() index.Store { return New() })
}

type Store struct {
	mu     sync.Mutex
	cfg    Config
	conn   indexConn
	pid    int
	closed bool
	bulk   bulkGate

	killPID      func(int) error
	startSidecar func(context.Context, Config) (indexConn, int, error)
	stopProc     func(int) error
	dial         func(context.Context, string) (indexConn, error)
}

type bulkGate struct {
	began bool
	ended bool
}

func New() *Store {
	return &Store{
		cfg:          Config{}.withDefaults(),
		killPID:      defaultKill,
		startSidecar: defaultStart,
		stopProc:     defaultStop,
		dial:         defaultDial,
	}
}

func (s *Store) Open(ctx context.Context, cfg index.StoreConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = false
	s.cfg = configFrom(cfg, s.cfg)
	if err := os.MkdirAll(s.cfg.Path, 0o755); err != nil {
		return err
	}
	if err := s.killOrphanLocked(); err != nil {
		return err
	}
	if err := s.connectLocked(ctx); err != nil {
		s.abortLocked()
		return err
	}
	if err := s.healthLocked(ctx); err != nil {
		s.abortLocked()
		return err
	}
	return s.persistPIDLocked()
}

func (s *Store) EnsureSchema(ctx context.Context, dim int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireConnLocked(); err != nil {
		return err
	}
	return classify(s.conn.EnsureSchema(ctx, dim, s.cfg.Path))
}

func (s *Store) BeginBulk(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireConnLocked(); err != nil {
		return err
	}
	if s.bulk.began {
		return nil
	}
	if err := classify(s.conn.BeginBulk(ctx)); err != nil {
		return err
	}
	s.bulk.began = true
	s.bulk.ended = false
	return nil
}

func (s *Store) UpsertChunks(ctx context.Context, chunks []evidence.Chunk, vecs [][]float32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireConnLocked(); err != nil {
		return err
	}
	if len(chunks) != len(vecs) {
		return fmt.Errorf("lance: chunks and vectors length mismatch")
	}
	batchSize := s.cfg.BatchSize
	for start := 0; start < len(chunks); start += batchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+batchSize, len(chunks))
		if err := s.upsertBatch(ctx, chunks[start:end], vecs[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) EndBulk(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireConnLocked(); err != nil {
		return err
	}
	if s.bulk.ended {
		return nil
	}
	if err := classify(s.conn.EndBulk(ctx)); err != nil {
		return err
	}
	s.bulk.ended = true
	s.bulk.began = false
	return nil
}

func (s *Store) Search(ctx context.Context, q index.Query) ([]index.Hit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireConnLocked(); err != nil {
		return nil, err
	}
	resp, err := s.conn.Search(ctx, queryToSearch(q))
	if err != nil {
		return nil, classify(err)
	}
	hits := index.FuseRRF(toHits(resp.Vec), toHits(resp.FTS), s.cfg.RRFK)
	if q.TopK > 0 && len(hits) > q.TopK {
		hits = hits[:q.TopK]
	}
	return hits, nil
}

func (s *Store) Stats(ctx context.Context) (index.Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireConnLocked(); err != nil {
		return index.Stats{}, err
	}
	resp, err := s.conn.Stats(ctx)
	if err != nil {
		return index.Stats{}, classify(err)
	}
	return statsFrom(resp), nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return s.abortLocked()
}

func (s *Store) upsertBatch(ctx context.Context, chunks []evidence.Chunk, vecs [][]float32) error {
	batch := make([]upsertChunk, len(chunks))
	for i := range chunks {
		batch[i] = chunkToUpsert(chunks[i], vecs[i])
	}
	sum, err := s.conn.Upsert(ctx, batch)
	if err != nil {
		return classify(err)
	}
	if sum.Accepted != int64(len(batch)) {
		return fmt.Errorf("lance: upsert ack mismatch: accepted %d want %d", sum.Accepted, len(batch))
	}
	return nil
}

func (s *Store) requireConnLocked() error {
	if s.closed || s.conn == nil {
		return ErrSidecarDown
	}
	return nil
}

func (s *Store) connectLocked(ctx context.Context) error {
	if s.conn != nil {
		return nil
	}
	if s.cfg.AutoStart {
		conn, pid, err := s.startSidecar(ctx, s.cfg)
		if err != nil {
			return classify(err)
		}
		s.conn = conn
		s.pid = pid
		return nil
	}
	if s.cfg.Endpoint == "" {
		return fmt.Errorf("%w: no endpoint and AutoStart is false", ErrSidecarDown)
	}
	conn, err := s.dial(ctx, s.cfg.Endpoint)
	if err != nil {
		return classify(err)
	}
	s.conn = conn
	return nil
}

func (s *Store) healthLocked(ctx context.Context) error {
	wait := s.cfg.HealthWait
	hctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	_, err := s.conn.Stats(hctx)
	return classify(err)
}

func (s *Store) killOrphanLocked() error {
	pid, err := readPIDFile(pidPath(s.cfg.Path))
	if err != nil {
		return err
	}
	if pid == 0 {
		return nil
	}
	if err := s.killPID(pid); err != nil {
		return fmt.Errorf("lance: kill orphan pid %d: %w", pid, err)
	}
	_ = os.Remove(pidPath(s.cfg.Path))
	return nil
}

func (s *Store) persistPIDLocked() error {
	if s.pid == 0 || s.cfg.Path == "" {
		return nil
	}
	return writePIDFile(pidPath(s.cfg.Path), s.pid)
}

func (s *Store) abortLocked() error {
	var err error
	if s.conn != nil {
		err = errors.Join(err, s.conn.Close())
		s.conn = nil
	}
	if s.pid != 0 {
		err = errors.Join(err, s.stopProc(s.pid))
		s.pid = 0
	}
	if s.cfg.Path != "" {
		_ = os.Remove(pidPath(s.cfg.Path))
	}
	return err
}

func classify(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrSidecarDown) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrSidecarDown, err)
}
