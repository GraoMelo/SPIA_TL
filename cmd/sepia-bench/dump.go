package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/index/lance"
	"github.com/armorking/sepia/internal/index/native"
	"github.com/armorking/sepia/internal/index/qdrant"
	"github.com/armorking/sepia/internal/ingest"
	"github.com/armorking/sepia/internal/modelclient"
)

func cmdDumpChunks(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("dump-chunks", stderr)
	corpus := fs.String("corpus", "", "corpus directory")
	out := fs.String("out", "", "chunks.jsonl path")
	arm := fs.String("arm", "", "optional index arm: a (lance), b (qdrant), c (native)")
	if err := fs.Parse(reorderArgs(args)); err != nil {
		return err
	}
	if *corpus == "" || *out == "" {
		return fmt.Errorf("%w: dump-chunks requires --corpus and --out", errUsage)
	}
	absCorpus, err := filepath.Abs(*corpus)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	store, closer, err := openDumpStore(*arm, filepath.Dir(*out))
	if err != nil {
		return err
	}
	defer closer()
	p := &ingest.Pipeline{
		Store:    store,
		Embedder: modelclient.NewDeterministic(384),
		Clock:    evidence.FixedClock{T: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		Opts: ingest.Options{
			Roots:         []string{absCorpus},
			SkipSlowQueue: true,
			StatePath:     filepath.Join(filepath.Dir(*out), "ingest-state.json"),
		},
	}
	t0 := time.Now()
	sum, err := p.Run(context.Background(), nil)
	elapsed := time.Since(t0)
	ids := append([]string(nil), sum.ChunkIDs...)
	sort.Strings(ids)
	f, err2 := os.Create(*out)
	if err2 != nil {
		return err2
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, id := range ids {
		if werr := enc.Encode(map[string]string{"chunk_id": id}); werr != nil {
			return werr
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	h, herr := fileSHA(*out)
	if herr != nil {
		return herr
	}
	fps := 0.0
	if elapsed.Seconds() > 0 {
		fps = float64(sum.Documents) / elapsed.Seconds()
	}
	st, serr := store.Stats(context.Background())
	hits := 0
	if serr == nil {
		qvec, _ := modelclient.NewDeterministic(384).Embed(context.Background(), []string{"CVE-2026-1234 credentials"})
		if len(qvec) == 1 {
			found, qerr := store.Search(context.Background(), index.Query{Text: "CVE-2026-1234", Vector: qvec[0], Keywords: []string{"CVE-2026-1234"}, TopK: 10, Mode: "hybrid"})
			if qerr == nil {
				hits = len(found)
			}
		}
	}
	fmt.Fprintf(stdout, "arm=%s chunks=%d docs=%d sha256=%s elapsed_ms=%d files_per_sec=%.2f store_chunks=%d search_hits=%d err=%v\n",
		*arm, sum.Chunks, sum.Documents, h, elapsed.Milliseconds(), fps, st.Chunks, hits, err)
	return err
}

func openDumpStore(arm, dir string) (index.Store, func(), error) {
	switch arm {
	case "a":
		return openDumpLance(dir)
	case "b":
		return openDumpQdrant()
	case "c":
		return openDumpNative(dir)
	default:
		return &recStore{}, func() {}, nil
	}
}

func openDumpNative(dir string) (index.Store, func(), error) {
	ctx := context.Background()
	st := native.New(native.Options{})
	if err := st.Open(ctx, index.StoreConfig{Path: filepath.Join(dir, "native-index")}); err != nil {
		return nil, func() {}, err
	}
	return openAndEnsure(ctx, st)
}

func openDumpLance(dir string) (index.Store, func(), error) {
	ctx := context.Background()
	ep := os.Getenv("SEPIA_LANCE_ENDPOINT")
	if ep == "" {
		ep = "127.0.0.1:50099"
	}
	st := lance.New()
	if err := st.Open(ctx, index.StoreConfig{Path: filepath.Join(dir, "lance-index"), Endpoint: ep}); err != nil {
		return nil, func() {}, err
	}
	return openAndEnsure(ctx, st)
}

func openDumpQdrant() (index.Store, func(), error) {
	ctx := context.Background()
	ep := os.Getenv("SEPIA_QDRANT_ENDPOINT")
	if ep == "" {
		ep = "http://127.0.0.1:6333"
	}
	st := qdrant.New(qdrant.Config{Endpoint: ep, Collection: "sepia-tl-mini"})
	if err := st.Open(ctx, index.StoreConfig{Endpoint: ep}); err != nil {
		return nil, func() {}, err
	}
	return openAndEnsure(ctx, st)
}

func openAndEnsure(ctx context.Context, st index.Store) (index.Store, func(), error) {
	if err := st.EnsureSchema(ctx, 384); err != nil {
		_ = st.Close()
		return nil, func() {}, err
	}
	return st, func() { _ = st.Close() }, nil
}

func fileSHA(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

type recStore struct {
	mu     sync.Mutex
	chunks []evidence.Chunk
}

func (r *recStore) Open(context.Context, index.StoreConfig) error { return nil }
func (r *recStore) EnsureSchema(context.Context, int) error       { return nil }
func (r *recStore) BeginBulk(context.Context) error               { return nil }
func (r *recStore) EndBulk(context.Context) error                 { return nil }
func (r *recStore) Close() error                                  { return nil }
func (r *recStore) UpsertChunks(_ context.Context, chunks []evidence.Chunk, _ [][]float32) error {
	r.mu.Lock()
	r.chunks = append(r.chunks, chunks...)
	r.mu.Unlock()
	return nil
}
func (r *recStore) Search(context.Context, index.Query) ([]index.Hit, error) { return nil, nil }
func (r *recStore) Stats(context.Context) (index.Stats, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return index.Stats{Chunks: int64(len(r.chunks))}, nil
}
