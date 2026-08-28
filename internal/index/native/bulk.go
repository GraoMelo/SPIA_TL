package native

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"

	"github.com/armorking/sepia/internal/evidence"
)

func (s *Store) BeginBulk(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return errors.New("native: not open")
	}
	if s.dim == 0 {
		return errors.New("native: schema not ensured")
	}
	if s.bulk {
		return errors.New("native: bulk already started")
	}
	if err := setSynchronous(ctx, s.db, "NORMAL"); err != nil {
		return err
	}
	w, err := s.openWriter()
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		_ = closeWriter(w)
		return err
	}
	s.tx = tx
	if err := s.prepare(); err != nil {
		s.tx.Rollback()
		s.tx = nil
		_ = closeWriter(w)
		return err
	}
	s.writer = w
	s.bulk = true
	s.bulkSeen = 0
	return nil
}

func (s *Store) EndBulk(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.bulk {
		return errors.New("native: bulk not started")
	}
	if err := s.finishBulk(ctx); err != nil {
		return err
	}
	if err := setSynchronous(ctx, s.db, "FULL"); err != nil {
		return err
	}
	s.metaDirty = true
	return s.reloadLocked(ctx)
}

func (s *Store) UpsertChunks(ctx context.Context, chunks []evidence.Chunk, vecs [][]float32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.bulk || s.tx == nil {
		return errors.New("native: bulk not started")
	}
	if len(chunks) != len(vecs) {
		return errors.New("native: chunks/vecs length mismatch")
	}
	var errs []error
	for i := range chunks {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if err := s.insertOne(chunks[i], vecs[i]); err != nil {
			errs = append(errs, err)
			break
		}
		s.bulkSeen++
		if s.opts.BulkBatch > 0 && s.bulkSeen%s.opts.BulkBatch == 0 {
			if err := s.commitBatch(ctx); err != nil {
				errs = append(errs, err)
				break
			}
		}
	}
	return joinNonNil(errs)
}

func (s *Store) insertOne(ch evidence.Chunk, vec []float32) error {
	if len(vec) != s.dim {
		return errors.New("native: vector dim mismatch")
	}
	vn := normalize(vec)
	res, err := s.insChunk.Exec(ch.ChunkID, ch.DocID, ch.ContentID, ch.Page, ch.Ordinal, ch.Section, ch.ByteStart, ch.ByteEnd, s.nextRow, "", nil)
	if err != nil {
		return err
	}
	rid, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := s.insFTS.Exec(rid, ch.Text); err != nil {
		return err
	}
	if err := s.writeVec(vn); err != nil {
		return err
	}
	s.nextRow++
	return nil
}

func (s *Store) prepare() error {
	var err error
	s.insChunk, err = s.tx.Prepare(`INSERT INTO chunks(chunk_id, doc_id, content_id, page, ordinal, section, byte_start, byte_end, vec_row, source_type, date_unix) VALUES (?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	s.insFTS, err = s.tx.Prepare(`INSERT INTO chunks_fts(rowid, text) VALUES (?, ?)`)
	return err
}

func (s *Store) closeStmts() {
	if s.insChunk != nil {
		_ = s.insChunk.Close()
		s.insChunk = nil
	}
	if s.insFTS != nil {
		_ = s.insFTS.Close()
		s.insFTS = nil
	}
}

func (s *Store) commitBatch(ctx context.Context) error {
	if err := s.flushAndPersist(); err != nil {
		return err
	}
	s.closeStmts()
	if err := s.tx.Commit(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.tx = nil
		return err
	}
	s.tx = tx
	return s.prepare()
}

func (s *Store) finishBulk(ctx context.Context) error {
	_ = ctx
	if err := s.flushAndPersist(); err != nil {
		return err
	}
	s.closeStmts()
	if s.tx != nil {
		if err := s.tx.Commit(); err != nil {
			return err
		}
		s.tx = nil
	}
	if err := closeWriter(s.writer); err != nil {
		return err
	}
	s.writer = nil
	s.bulk = false
	return nil
}

func (s *Store) flushAndPersist() error {
	if s.writer != nil {
		if err := s.writer.flush(); err != nil {
			return err
		}
	}
	return s.persistShardMeta()
}

func (s *Store) persistShardMeta() error {
	w := s.writer
	if w == nil || w.count == 0 {
		return nil
	}
	rel := filepath.ToSlash(filepath.Join("shards", filepath.Base(w.f32.Name())))
	_, err := s.tx.Exec(`INSERT INTO vec_shards(shard_id, path, count, dim) VALUES (?,?,?,?)
ON CONFLICT(shard_id) DO UPDATE SET path=excluded.path, count=excluded.count, dim=excluded.dim`,
		w.id, rel, w.count, w.dim)
	return err
}

func (s *Store) writeVec(v []float32) error {
	if s.writer.count >= s.writer.max && s.writer.count > 0 {
		if err := s.rotate(); err != nil {
			return err
		}
	}
	q, scale := quantize(v)
	if err := writeF32s(s.writer.bw32, v); err != nil {
		return err
	}
	if _, err := s.writer.bw8.Write(int8Bytes(q)); err != nil {
		return err
	}
	if err := writeF32s(s.writer.bwsc, []float32{scale}); err != nil {
		return err
	}
	s.writer.count++
	return nil
}

func (s *Store) rotate() error {
	if err := s.flushAndPersist(); err != nil {
		return err
	}
	if err := closeWriter(s.writer); err != nil {
		return err
	}
	nextID := s.writer.id + 1
	base := s.writer.base + s.writer.count
	w, err := newShardWriter(s.dir, nextID, base, s.dim, s.writer.max)
	if err != nil {
		s.writer = nil
		return err
	}
	s.writer = w
	return nil
}

func (s *Store) openWriter() (*shardWriter, error) {
	max := maxVecs(s.opts, s.dim)
	rows, err := s.db.Query(`SELECT shard_id, count FROM vec_shards ORDER BY shard_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lastID, lastCount, lastBase, n := -1, 0, 0, 0
	for rows.Next() {
		var id, count int
		if err := rows.Scan(&id, &count); err != nil {
			return nil, err
		}
		lastID, lastCount = id, count
		lastBase = n
		n += count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.nextRow = n
	if lastID >= 0 && lastCount < max {
		return openShardWriterAppend(s.dir, lastID, lastBase, lastCount, s.dim, max)
	}
	return newShardWriter(s.dir, lastID+1, n, s.dim, max)
}

func newShardWriter(dir string, id, base, dim, max int) (*shardWriter, error) {
	if err := os.MkdirAll(filepath.Join(dir, "shards"), 0o755); err != nil {
		return nil, err
	}
	f32, err := os.OpenFile(shardFile(dir, id, "f32"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	i8f, err := os.OpenFile(shardFile(dir, id, "i8"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		f32.Close()
		return nil, err
	}
	scf, err := os.OpenFile(shardFile(dir, id, "scale"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		f32.Close()
		i8f.Close()
		return nil, err
	}
	return wrapWriter(id, 0, base, dim, max, dir, f32, i8f, scf), nil
}

func openShardWriterAppend(dir string, id, base, count, dim, max int) (*shardWriter, error) {
	f32, err := os.OpenFile(shardFile(dir, id, "f32"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	i8f, err := os.OpenFile(shardFile(dir, id, "i8"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		f32.Close()
		return nil, err
	}
	scf, err := os.OpenFile(shardFile(dir, id, "scale"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		f32.Close()
		i8f.Close()
		return nil, err
	}
	return wrapWriter(id, count, base, dim, max, dir, f32, i8f, scf), nil
}

func wrapWriter(id, count, base, dim, max int, dir string, f32, i8f, scf *os.File) *shardWriter {
	const buf = 4 << 20
	return &shardWriter{
		id: id, count: count, dim: dim, max: max, base: base, dir: dir,
		f32: f32, i8f: i8f, scf: scf,
		bw32: bufio.NewWriterSize(f32, buf),
		bw8:  bufio.NewWriterSize(i8f, buf),
		bwsc: bufio.NewWriterSize(scf, buf),
	}
}

func writeF32s(w *bufio.Writer, v []float32) error {
	var b [4]byte
	for _, x := range v {
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(x))
		if _, err := w.Write(b[:]); err != nil {
			return err
		}
	}
	return nil
}

func int8Bytes(q []int8) []byte {
	if len(q) == 0 {
		return nil
	}
	out := make([]byte, len(q))
	for i, v := range q {
		out[i] = byte(v)
	}
	return out
}
