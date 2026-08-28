package index

import (
	"context"
	"testing"

	"github.com/armorking/sepia/internal/evidence"
)

type stubStore struct{}

func (stubStore) Open(context.Context, StoreConfig) error { return nil }
func (stubStore) EnsureSchema(context.Context, int) error { return nil }
func (stubStore) BeginBulk(context.Context) error         { return nil }
func (stubStore) UpsertChunks(context.Context, []evidence.Chunk, [][]float32) error {
	return nil
}
func (stubStore) EndBulk(context.Context) error                { return nil }
func (stubStore) Search(context.Context, Query) ([]Hit, error) { return nil, nil }
func (stubStore) Stats(context.Context) (Stats, error)         { return Stats{}, nil }
func (stubStore) Close() error                                 { return nil }

func TestRegistryNamesSorted(t *testing.T) {
	resetRegistry()
	t.Cleanup(resetRegistry)
	Register("zeta", func() Store { return stubStore{} })
	Register("alpha", func() Store { return stubStore{} })
	Register("mu", func() Store { return stubStore{} })
	got := Names()
	want := []string{"alpha", "mu", "zeta"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	s, err := Get("mu")
	if err != nil || s == nil {
		t.Fatalf("Get: %v %v", s, err)
	}
	if _, err := Get("missing"); err == nil {
		t.Fatal("expected error")
	}
}

func TestRegistryDuplicatePanics(t *testing.T) {
	resetRegistry()
	t.Cleanup(resetRegistry)
	Register("dup", func() Store { return stubStore{} })
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	Register("dup", func() Store { return stubStore{} })
}

func resetRegistry() {
	regMu.Lock()
	factories = map[string]func() Store{}
	regMu.Unlock()
}
