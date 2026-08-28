package index

import "testing"

func TestFuseRRFDeterministic(t *testing.T) {
	vec := []Hit{{ChunkID: "b", DocID: "d1", Score: 0.9}, {ChunkID: "a", DocID: "d2", Score: 0.8}}
	fts := []Hit{{ChunkID: "a", DocID: "d2", Score: 0.7}, {ChunkID: "c", DocID: "d3", Score: 0.1}}
	got := FuseRRF(vec, fts, 60)
	if len(got) != 3 {
		t.Fatalf("len=%d", len(got))
	}
	again := FuseRRF(vec, fts, 60)
	for i := range got {
		if got[i] != again[i] {
			t.Fatalf("unstable %v vs %v", got, again)
		}
	}
	if got[0].Source != "rrf" {
		t.Fatalf("source %q", got[0].Source)
	}
	tied := FuseRRF(
		[]Hit{{ChunkID: "z"}, {ChunkID: "a"}},
		[]Hit{{ChunkID: "a"}, {ChunkID: "z"}},
		60,
	)
	if len(tied) != 2 || tied[0].ChunkID != "a" || tied[1].ChunkID != "z" {
		t.Fatalf("tie-break: %+v", tied)
	}
}

func TestFuseRRFEmptyLists(t *testing.T) {
	if got := FuseRRF(nil, nil, 60); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	only := FuseRRF([]Hit{{ChunkID: "x", DocID: "d"}}, nil, 0)
	if len(only) != 1 || only[0].ChunkID != "x" || only[0].Score <= 0 {
		t.Fatalf("vec-only %+v", only)
	}
	skip := FuseRRF([]Hit{{ChunkID: ""}, {ChunkID: "x"}, {ChunkID: "x"}}, nil, 60)
	if len(skip) != 1 || skip[0].ChunkID != "x" {
		t.Fatalf("dup %+v", skip)
	}
}
