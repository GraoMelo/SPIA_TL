package lance

import (
	"testing"

	"github.com/armorking/sepia/internal/index"
)

func TestFuseRRFDeterministic(t *testing.T) {
	vec := []index.Hit{{ChunkID: "b", DocID: "db", Score: 0.9}}
	fts := []index.Hit{{ChunkID: "a", DocID: "da", Score: 0.9}}
	got := index.FuseRRF(vec, fts, 60)
	again := index.FuseRRF(vec, fts, 60)
	if len(got) != 2 || got[0].ChunkID != "a" || got[1].ChunkID != "b" {
		t.Fatalf("got %#v", got)
	}
	if got[0].ChunkID != again[0].ChunkID || got[0].Score != again[0].Score {
		t.Fatalf("not deterministic %#v %#v", got, again)
	}
}

func TestFuseRRFEmptyLists(t *testing.T) {
	if len(index.FuseRRF(nil, nil, 60)) != 0 {
		t.Fatal("both empty")
	}
	onlyFTS := index.FuseRRF(nil, []index.Hit{{ChunkID: "z"}}, 60)
	if len(onlyFTS) != 1 || onlyFTS[0].ChunkID != "z" || onlyFTS[0].Source != "rrf" {
		t.Fatalf("%#v", onlyFTS)
	}
	onlyVec := index.FuseRRF([]index.Hit{{ChunkID: "y"}}, nil, 60)
	if len(onlyVec) != 1 || onlyVec[0].ChunkID != "y" || onlyVec[0].Source != "rrf" {
		t.Fatalf("%#v", onlyVec)
	}
	dup := index.FuseRRF([]index.Hit{{ChunkID: "x"}, {ChunkID: "x"}, {ChunkID: ""}}, nil, 60)
	if len(dup) != 1 {
		t.Fatalf("%#v", dup)
	}
}
