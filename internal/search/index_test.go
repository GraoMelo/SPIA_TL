package search

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestQueryAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	x := New()
	for _, e := range []domain.EventRecord{{EventID: "2", Description: "curl payload"}, {EventID: "1", Description: "curl payload into tmp"}, {EventID: "3", Description: "unrelated"}} {
		if err := x.Add(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := x.Query(ctx, "curl payload", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].EventID != "1" {
		t.Fatalf("query: %#v", got)
	}
	path := filepath.Join(t.TempDir(), "index.jsonl")
	if err := x.Save(ctx, path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	got, err = loaded.Query(ctx, "unrelated", 0)
	if err != nil || len(got) != 1 || got[0].EventID != "3" {
		t.Fatalf("round trip: %#v, %v", got, err)
	}
}
