package native

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/armorking/sepia/internal/index"
)

type mappedShard struct {
	id    int
	count int
	dim   int
	base  int
	f32   *mappedFile
	i8    *mappedFile
	scale *mappedFile
}

type shardWriter struct {
	id, count, dim, max, base int
	dir                       string
	f32, i8f, scf             *os.File
	bw32, bw8, bwsc           *bufio.Writer
}

type scored struct {
	row   int
	score float32
}

type rowFilter struct {
	active bool
	rows   map[int]struct{}
}

func (f rowFilter) ok(row int) bool {
	if !f.active {
		return true
	}
	_, ok := f.rows[row]
	return ok
}

func shardFile(dir string, id int, ext string) string {
	return filepath.Join(dir, "shards", fmt.Sprintf("vec-%04d.%s", id, ext))
}

func maxVecs(opts Options, dim int) int {
	if opts.ShardMaxVecs > 0 {
		return opts.ShardMaxVecs
	}
	if dim <= 0 {
		return 1
	}
	n := int(opts.ShardMaxBytes / int64(dim*4))
	if n < 1 {
		return 1
	}
	return n
}

func normalize(v []float32) []float32 {
	out := append([]float32(nil), v...)
	var sum float64
	for _, x := range out {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return out
	}
	inv := float32(1 / math.Sqrt(sum))
	for i := range out {
		out[i] *= inv
	}
	return out
}

func quantize(v []float32) ([]int8, float32) {
	var maxAbs float32
	for _, x := range v {
		if x < 0 {
			x = -x
		}
		if x > maxAbs {
			maxAbs = x
		}
	}
	q := make([]int8, len(v))
	if maxAbs == 0 {
		return q, 1
	}
	scale := maxAbs / 127
	for i, x := range v {
		r := int(math.Round(float64(x / scale)))
		if r > 127 {
			r = 127
		}
		if r < -127 {
			r = -127
		}
		q[i] = int8(r)
	}
	return q, scale
}

func dot(a, b []float32, n int) float32 {
	var s float32
	for i := 0; i < n; i++ {
		s += a[i] * b[i]
	}
	return s
}

func dotI8(q []float32, v []int8, scale float32, n int) float32 {
	var s float32
	for i := 0; i < n; i++ {
		s += q[i] * float32(v[i])
	}
	return s * scale
}

func asF32(b []byte) []float32 {
	if len(b) < 4 {
		return nil
	}
	return unsafe.Slice((*float32)(unsafe.Pointer(&b[0])), len(b)/4)
}

func asI8(b []byte) []int8 {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Slice((*int8)(unsafe.Pointer(&b[0])), len(b))
}

func unmapShards(shards []mappedShard) {
	for i := range shards {
		if shards[i].f32 != nil {
			_ = shards[i].f32.unmap()
		}
		if shards[i].i8 != nil {
			_ = shards[i].i8.unmap()
		}
		if shards[i].scale != nil {
			_ = shards[i].scale.unmap()
		}
	}
}

func closeWriter(w *shardWriter) error {
	if w == nil {
		return nil
	}
	var errs []error
	for _, bw := range []*bufio.Writer{w.bw32, w.bw8, w.bwsc} {
		if bw != nil {
			errs = append(errs, bw.Flush())
		}
	}
	for _, f := range []*os.File{w.f32, w.i8f, w.scf} {
		if f != nil {
			errs = append(errs, f.Close())
		}
	}
	return joinNonNil(errs)
}

func (w *shardWriter) flush() error {
	if w == nil {
		return nil
	}
	var errs []error
	for _, bw := range []*bufio.Writer{w.bw32, w.bw8, w.bwsc} {
		if bw != nil {
			errs = append(errs, bw.Flush())
		}
	}
	for _, f := range []*os.File{w.f32, w.i8f, w.scf} {
		if f != nil {
			errs = append(errs, f.Sync())
		}
	}
	return joinNonNil(errs)
}

func joinNonNil(errs []error) error {
	var out []error
	for _, e := range errs {
		if e != nil {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil
	}
	err := out[0]
	for i := 1; i < len(out); i++ {
		err = fmt.Errorf("%v; %w", err, out[i])
	}
	return err
}

func (s *Store) scanDim() int {
	n := s.dim
	if s.opts.TruncateDim > 0 && s.opts.TruncateDim < n {
		return s.opts.TruncateDim
	}
	return n
}

func (s *Store) vecSearch(ctx context.Context, q []float32, k int, filt rowFilter) []index.Hit {
	qn := normalize(q)
	n := s.scanDim()
	if len(qn) < n {
		return nil
	}
	useI8 := !s.opts.DisableInt8 && s.hasInt8()
	candK := k
	if useI8 {
		candK = s.opts.Int8Refine
		if candK < k {
			candK = k
		}
	}
	var hits []scored
	if useI8 {
		hits = s.scanShards(ctx, qn, n, candK, filt, true)
		hits = s.rescore(qn, n, hits)
		if k < len(hits) {
			hits = takeTop(hits, k)
		}
	} else {
		hits = s.scanShards(ctx, qn, n, k, filt, false)
	}
	return s.toHits(hits)
}

func (s *Store) hasInt8() bool {
	if len(s.shards) == 0 {
		return false
	}
	for i := range s.shards {
		if s.shards[i].i8 == nil || s.shards[i].scale == nil {
			return false
		}
	}
	return true
}

func (s *Store) scanShards(ctx context.Context, q []float32, n, k int, filt rowFilter, int8mode bool) []scored {
	var scanned atomic.Int64
	if len(s.shards) <= 1 {
		h := s.scanOne(ctx, shardOrEmpty(s.shards), q, n, k, filt, int8mode, &scanned)
		s.lastScanned = int(scanned.Load())
		return h
	}
	var mu sync.Mutex
	merged := make([]scored, 0, k*len(s.shards))
	var wg sync.WaitGroup
	for i := range s.shards {
		wg.Add(1)
		go func(sh mappedShard) {
			defer wg.Done()
			part := s.scanOne(ctx, sh, q, n, k, filt, int8mode, &scanned)
			mu.Lock()
			merged = append(merged, part...)
			mu.Unlock()
		}(s.shards[i])
	}
	wg.Wait()
	s.lastScanned = int(scanned.Load())
	return takeTop(merged, k)
}

func shardOrEmpty(shards []mappedShard) mappedShard {
	if len(shards) == 0 {
		return mappedShard{}
	}
	return shards[0]
}

func (s *Store) scanOne(ctx context.Context, sh mappedShard, q []float32, n, k int, filt rowFilter, int8mode bool, scanned *atomic.Int64) []scored {
	if sh.count == 0 || k <= 0 {
		return nil
	}
	h := newTopK(k)
	f32 := asF32(dataOf(sh.f32))
	i8 := asI8(dataOf(sh.i8))
	sc := asF32(dataOf(sh.scale))
	for i := 0; i < sh.count; i++ {
		if i&63 == 0 && ctx.Err() != nil {
			break
		}
		row := sh.base + i
		if !filt.ok(row) {
			continue
		}
		scanned.Add(1)
		var score float32
		if int8mode && len(i8) >= (i+1)*sh.dim && len(sc) > i {
			score = dotI8(q, i8[i*sh.dim:i*sh.dim+n], sc[i], n)
		} else if len(f32) >= (i+1)*sh.dim {
			score = dot(q, f32[i*sh.dim:i*sh.dim+n], n)
		}
		h.push(scored{row: row, score: score})
	}
	return h.sorted()
}

func dataOf(m *mappedFile) []byte {
	if m == nil {
		return nil
	}
	return m.data
}

func (s *Store) rescore(q []float32, n int, hits []scored) []scored {
	out := make([]scored, 0, len(hits))
	for _, h := range hits {
		vec, ok := s.floatRow(h.row)
		if !ok {
			continue
		}
		out = append(out, scored{row: h.row, score: dot(q, vec[:n], n)})
	}
	return takeTop(out, len(out))
}

func (s *Store) floatRow(row int) ([]float32, bool) {
	for i := range s.shards {
		sh := s.shards[i]
		if row < sh.base || row >= sh.base+sh.count {
			continue
		}
		f32 := asF32(dataOf(sh.f32))
		off := (row - sh.base) * sh.dim
		if off+sh.dim > len(f32) {
			return nil, false
		}
		return f32[off : off+sh.dim], true
	}
	return nil, false
}

func (s *Store) toHits(hits []scored) []index.Hit {
	out := make([]index.Hit, 0, len(hits))
	for _, h := range hits {
		row, ok := s.byRow[h.row]
		if !ok {
			continue
		}
		out = append(out, index.Hit{
			ChunkID: row.chunkID,
			DocID:   row.docID,
			Score:   float64(h.score),
			Source:  "vec",
		})
	}
	return out
}
