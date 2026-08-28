package native

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

func testStore(t *testing.T, dim int, opts Options) *Store {
	t.Helper()
	opts.apply()
	if opts.ShardMaxVecs == 0 {
		opts.ShardMaxVecs = 64
	}
	s := New(opts)
	ctx := context.Background()
	if err := s.Open(ctx, index.StoreConfig{Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureSchema(ctx, dim); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func bulkPut(t *testing.T, s *Store, chunks []evidence.Chunk, vecs [][]float32) {
	t.Helper()
	ctx := context.Background()
	if err := s.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertChunks(ctx, chunks, vecs); err != nil {
		t.Fatal(err)
	}
	if err := s.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
}

func mkChunk(i int, text string) evidence.Chunk {
	id := fmt.Sprintf("c%04d", i)
	return evidence.Chunk{
		ChunkID:   id,
		DocID:     fmt.Sprintf("d%04d", i),
		ContentID: id,
		Ordinal:   i,
		Text:      text,
	}
}

func unit(dim int, hot int) []float32 {
	v := make([]float32, dim)
	if dim == 0 {
		return v
	}
	v[hot%dim] = 1
	return v
}

func bruteTopK(vecs [][]float32, q []float32, k int) []int {
	qn := normalize(q)
	sc := make([]scored, len(vecs))
	n := len(qn)
	for i, v := range vecs {
		vn := normalize(v)
		nn := n
		if len(vn) < nn {
			nn = len(vn)
		}
		sc[i] = scored{row: i, score: dot(qn, vn, nn)}
	}
	top := takeTop(sc, k)
	out := make([]int, len(top))
	for i, h := range top {
		out[i] = h.row
	}
	return out
}

func recallAt(got, want []string, k int) float64 {
	if k <= 0 {
		return 1
	}
	set := map[string]struct{}{}
	for i, id := range want {
		if i >= k {
			break
		}
		set[id] = struct{}{}
	}
	var hit int
	for i, id := range got {
		if i >= k {
			break
		}
		if _, ok := set[id]; ok {
			hit++
		}
	}
	return float64(hit) / float64(k)
}

func l2rand(seed int64, dim int) []float32 {
	v := make([]float32, dim)
	x := uint64(seed)*6364136223846793005 + 1
	var sum float64
	for i := range v {
		x = x*6364136223846793005 + 1
		f := float32(int64(x>>33)%2001-1000) / 1000
		v[i] = f
		sum += float64(f) * float64(f)
	}
	if sum == 0 {
		v[0] = 1
		return v
	}
	inv := float32(1 / math.Sqrt(sum))
	for i := range v {
		v[i] *= inv
	}
	return v
}
