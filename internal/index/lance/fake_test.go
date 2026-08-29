package lance

import (
	"context"
	"errors"
	"sync"
)

type fakeConn struct {
	mu          sync.Mutex
	upsertCalls int
	accepted    int64
	order       []string
	beginCalls  int
	endCalls    int
	schemaDim   int
	schemaPath  string
	down        bool
	ackWrong    bool
	closeErr    error
	statsErr    error
	lastSearch  searchRequest
	vecHits     []searchHit
	ftsHits     []searchHit
	stats       statsResponse
	closed      bool
}

func (f *fakeConn) fail() error {
	if f.down {
		return errors.New("connection refused")
	}
	return nil
}

func (f *fakeConn) EnsureSchema(_ context.Context, dim int, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return err
	}
	f.schemaDim = dim
	f.schemaPath = path
	return nil
}

func (f *fakeConn) BeginBulk(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return err
	}
	f.beginCalls++
	return nil
}

func (f *fakeConn) Upsert(_ context.Context, batch []upsertChunk) (upsertSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return upsertSummary{}, err
	}
	f.upsertCalls++
	ids := make([]string, len(batch))
	for i, c := range batch {
		ids[i] = c.ChunkID
		f.order = append(f.order, c.ChunkID)
	}
	n := int64(len(batch))
	if f.ackWrong {
		n = 0
	}
	f.accepted += n
	return upsertSummary{Accepted: n, ChunkIDs: ids}, nil
}

func (f *fakeConn) EndBulk(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return err
	}
	f.endCalls++
	return nil
}

func (f *fakeConn) Search(_ context.Context, req searchRequest) (searchResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail(); err != nil {
		return searchResponse{}, err
	}
	f.lastSearch = req
	return searchResponse{Vec: append([]searchHit(nil), f.vecHits...), FTS: append([]searchHit(nil), f.ftsHits...)}, nil
}

func (f *fakeConn) Stats(context.Context) (statsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statsErr != nil {
		return statsResponse{}, f.statsErr
	}
	if err := f.fail(); err != nil {
		return statsResponse{}, err
	}
	return f.stats, nil
}

func (f *fakeConn) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return f.closeErr
}

func (f *fakeConn) snapshot() (calls int, accepted int64, order []string, begin, end int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order = append([]string(nil), f.order...)
	return f.upsertCalls, f.accepted, order, f.beginCalls, f.endCalls
}

var _ indexConn = (*fakeConn)(nil)

func (f *fakeConn) lastReq() searchRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastSearch
}
