package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
)

func TestDumpChunksNativeArm(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	dir := t.TempDir()
	corpus := filepath.Join(dir, "c")
	out := filepath.Join(dir, "chunks.jsonl")
	var buf, errBuf bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "mini", "--seed", "42", "--out", corpus}, &buf, &errBuf); code != 0 {
		t.Fatalf("gen: %s", errBuf.String())
	}
	buf.Reset()
	errBuf.Reset()
	if code := run([]string{"dump-chunks", "--corpus", corpus, "--out", out, "--arm", "c"}, &buf, &errBuf); code != 0 {
		t.Fatalf("dump native: code=%d err=%s out=%s", code, errBuf.String(), buf.String())
	}
}

func TestDumpChunksMissingArgs(t *testing.T) {
	var buf, errBuf bytes.Buffer
	if err := cmdDumpChunks(nil, &buf, &errBuf); err == nil {
		t.Fatal("expected error")
	}
}

func TestRecStoreImplementsStore(t *testing.T) {
	ctx := context.Background()
	r := &recStore{}
	if err := r.Open(ctx, index.StoreConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := r.EnsureSchema(ctx, 8); err != nil {
		t.Fatal(err)
	}
	if err := r.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.UpsertChunks(ctx, []evidence.Chunk{{ChunkID: "a", DocID: "d"}}, [][]float32{{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if err := r.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Search(ctx, index.Query{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Stats(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFileSHAError(t *testing.T) {
	if _, err := fileSHA(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected error")
	}
}

func TestOpenDumpLanceUnreachable(t *testing.T) {
	t.Setenv("SEPIA_LANCE_ENDPOINT", "127.0.0.1:1")
	if _, _, err := openDumpStore("a", t.TempDir()); err == nil {
		t.Fatal("expected lance open error")
	}
}

func TestOpenDumpQdrantUnreachable(t *testing.T) {
	t.Setenv("SEPIA_QDRANT_ENDPOINT", "http://127.0.0.1:1")
	if _, _, err := openDumpStore("b", t.TempDir()); err == nil {
		t.Fatal("expected qdrant open error")
	}
}

func TestOpenDumpDefaultRecStore(t *testing.T) {
	st, closer, err := openDumpStore("z", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer closer()
	if _, ok := st.(*recStore); !ok {
		t.Fatalf("type %T", st)
	}
}

type failEnsureStore struct{ *recStore }

func (failEnsureStore) EnsureSchema(context.Context, int) error { return errors.New("no schema") }

func TestOpenAndEnsureSchemaFails(t *testing.T) {
	if _, _, err := openAndEnsure(context.Background(), failEnsureStore{recStore: &recStore{}}); err == nil {
		t.Fatal("expected error")
	}
}