package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/ingest"
	"github.com/armorking/sepia/internal/modelclient"
	"github.com/armorking/sepia/internal/testdata/golden"
)

func TestHashWalkOK(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, bytes, err := hashWalk(dir)
	if err != nil || n != 1 || bytes != 2 {
		t.Fatalf("n=%d bytes=%d err=%v", n, bytes, err)
	}
}

func TestSetupRunStoreMkdirFail(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := setupRunStore("c", filepath.Join(f, "sub")); err == nil {
		t.Fatal("expected mkdir error")
	}
}

func TestExecuteRunStoreOpenFail(t *testing.T) {
	t.Setenv("SEPIA_LANCE_ENDPOINT", "127.0.0.1:1")
	var out, errBuf bytes.Buffer
	if code := run([]string{"run", "--arm", "a", "--corpus", t.TempDir(), "--out", t.TempDir(), "--runs", "1"}, &out, &errBuf); code == 0 {
		t.Fatal("expected failure")
	}
}

func TestParseQueryFlagsBad(t *testing.T) {
	t.Parallel()
	var errBuf bytes.Buffer
	if _, err := parseQueryFlags([]string{"--repeat", "nope"}, &errBuf); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestQueryBadFlag(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"query", "--nope"}, &out, &errBuf); code == 0 {
		t.Fatal("expected error")
	}
}

func TestMeasureIngestNativeTiny(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	root := t.TempDir()
	corpus := filepath.Join(root, "mini")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "mini", "--seed", "42", "--out", corpus}, &stdout, &stderr); code != 0 {
		t.Fatalf("gen: %s", stderr.String())
	}
	out := filepath.Join(root, "out")
	r, err := measureIngest(runOpts{arm: "c", corpus: corpus, out: out, runs: 1}, CollectMachine(), 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Ingest.Files <= 0 || r.Ingest.Chunks <= 0 || r.Ingest.FilesPerSec <= 0 {
		t.Fatalf("%+v", r.Ingest)
	}
	st, closer, err := openNativeAt(filepath.Join(out, "index-run-1", "native-index"))
	if err != nil {
		t.Fatal(err)
	}
	defer closer()
	stats, err := st.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Chunks <= 0 {
		t.Fatal("store empty; measureIngest did not ingest")
	}
}

func TestMeasureIngestStoreOpenFail(t *testing.T) {
	t.Setenv("SEPIA_LANCE_ENDPOINT", "127.0.0.1:1")
	_, err := measureIngest(runOpts{arm: "a", corpus: t.TempDir(), out: t.TempDir(), runs: 1}, CollectMachine(), 1, "")
	if err == nil {
		t.Fatal("expected store open error")
	}
}

func TestMeasureIngestPipelineFail(t *testing.T) {
	_, err := measureIngest(runOpts{
		arm:    "c",
		corpus: filepath.Join(t.TempDir(), "missing"),
		out:    t.TempDir(),
		runs:   1,
	}, CollectMachine(), 1, "")
	if err == nil {
		t.Fatal("expected pipeline error")
	}
}

func TestFillIngestMetricsElapsedZero(t *testing.T) {
	t.Parallel()
	var r Report
	fillIngestMetrics(&r, ingest.Summary{Documents: 2, Chunks: 4}, 0, 1024, index.Stats{IndexBytes: 10})
	if r.Ingest.Files != 2 || r.Ingest.Chunks != 4 || r.Ingest.IndexBytes != 10 {
		t.Fatalf("%+v", r.Ingest)
	}
	if r.Ingest.FilesPerSec <= 0 || r.Ingest.ChunksPerSec <= 0 {
		t.Fatalf("%+v", r.Ingest)
	}
}

func TestDirBytesMissing(t *testing.T) {
	t.Parallel()
	if _, err := dirBytes(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error")
	}
}

func TestStatsOrDirFallback(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := statsOrDir(&recStore{}, dir)
	if st.IndexBytes < 0 {
		t.Fatalf("%+v", st)
	}
	st2 := statsOrDir(&failStatsStore{}, dir)
	if st2.IndexBytes < 0 {
		t.Fatalf("%+v", st2)
	}
}

func TestQueryWithIndexTiny(t *testing.T) {
	t.Setenv("SEPIA_BENCH_TINY", "1")
	dir := t.TempDir()
	corpus := filepath.Join(dir, "c")
	chunks := filepath.Join(dir, "chunks.jsonl")
	var buf, errBuf bytes.Buffer
	if code := run([]string{"gen-corpus", "--kind", "mini", "--seed", "42", "--out", corpus}, &buf, &errBuf); code != 0 {
		t.Fatalf("gen: %s", errBuf.String())
	}
	buf.Reset()
	errBuf.Reset()
	if code := run([]string{"dump-chunks", "--corpus", corpus, "--out", chunks, "--arm", "c"}, &buf, &errBuf); code != 0 {
		t.Fatalf("dump: %s", errBuf.String())
	}
	idx := filepath.Join(dir, "native-index")
	buf.Reset()
	errBuf.Reset()
	if code := run([]string{"query", "--arm", "c", "--index", idx, "--repeat", "1"}, &buf, &errBuf); code != 0 {
		t.Fatalf("query: code err=%s out=%s", errBuf.String(), buf.String())
	}
}

func TestQueryIndexOpenFail(t *testing.T) {
	t.Setenv("SEPIA_LANCE_ENDPOINT", "127.0.0.1:1")
	var buf, errBuf bytes.Buffer
	if code := run([]string{"query", "--arm", "a", "--index", t.TempDir(), "--repeat", "1"}, &buf, &errBuf); code == 0 {
		t.Fatal("expected open error")
	}
}

func TestEvalGoldenLookupError(t *testing.T) {
	t.Parallel()
	_, _, err := evalGolden([]golden.Query{{ID: "q", Query: "x"}}, 1, func(golden.Query, int) ([]string, error) {
		return nil, errors.New("boom")
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestHitIDsAndStoreHits(t *testing.T) {
	t.Parallel()
	got := hitIDs([]index.Hit{
		{ChunkID: "c1", DocID: "d1"},
		{ChunkID: "c2", DocID: "c2"},
		{ChunkID: "", DocID: ""},
	})
	if len(got) != 3 || got[0] != "c1" || got[1] != "d1" || got[2] != "c2" {
		t.Fatalf("%v", got)
	}
	fn := storeHits(&recStore{}, modelclient.NewDeterministic(384))
	ids, err := fn(golden.Query{Query: "hello"}, 10)
	if err != nil || len(ids) != 0 {
		t.Fatalf("%v %v", ids, err)
	}
	_, err = storeHits(&failSearchStore{}, modelclient.NewDeterministic(384))(golden.Query{Query: "x"}, 10)
	if err == nil {
		t.Fatal("expected search error")
	}
	_, err = storeHits(&recStore{}, failEmbed{})(golden.Query{Query: "x"}, 10)
	if err == nil {
		t.Fatal("expected embed error")
	}
	_, err = storeHits(&recStore{}, emptyEmbed{})(golden.Query{Query: "x"}, 10)
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenQueryStoreUnknownArm(t *testing.T) {
	t.Parallel()
	if _, _, err := openQueryStore("z", t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestDumpStorePath(t *testing.T) {
	t.Parallel()
	if dumpStorePath("a", "d") != filepath.Join("d", "lance-index") {
		t.Fatal(dumpStorePath("a", "d"))
	}
	if dumpStorePath("c", "d") != filepath.Join("d", "native-index") {
		t.Fatal(dumpStorePath("c", "d"))
	}
	if dumpStorePath("b", "d") != "d" {
		t.Fatal(dumpStorePath("b", "d"))
	}
}

func TestEnvOr(t *testing.T) {
	t.Setenv("SEPIA_BENCH_ENVOR", "set")
	if got := envOr("SEPIA_BENCH_ENVOR", "fb"); got != "set" {
		t.Fatal(got)
	}
	if got := envOr("SEPIA_BENCH_ENVOR_MISSING", "fb"); got != "fb" {
		t.Fatal(got)
	}
}

func TestOpenQueryStoreQdrantFail(t *testing.T) {
	t.Setenv("SEPIA_QDRANT_ENDPOINT", "http://127.0.0.1:1")
	if _, _, err := openQueryStore("b", t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestQueryLookupEmpty(t *testing.T) {
	t.Parallel()
	fn, closer, err := queryLookup("c", "")
	if err != nil || fn != nil {
		t.Fatalf("fn=%v err=%v", fn != nil, err)
	}
	closer()
}

func TestHitsForSynthetic(t *testing.T) {
	t.Parallel()
	q := golden.Query{ID: "q", Class: "exact_term", Relevant: []string{"d1"}}
	hits, err := hitsFor(q, nil)
	if err != nil || hits[0] != "d1" {
		t.Fatalf("%v %v", hits, err)
	}
}

func TestRunPipelineMissingCorpus(t *testing.T) {
	t.Parallel()
	_, _, err := runPipeline(&recStore{}, filepath.Join(t.TempDir(), "nope"), filepath.Join(t.TempDir(), "state.json"))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestFillIngestMetricsPositiveElapsed(t *testing.T) {
	t.Parallel()
	var r Report
	fillIngestMetrics(&r, ingest.Summary{Documents: 8, Chunks: 16}, time.Second, 2<<20, index.Stats{IndexBytes: 9})
	if r.Ingest.FilesPerSec != 8 || r.Ingest.ChunksPerSec != 16 {
		t.Fatalf("%+v", r.Ingest)
	}
}

type failStatsStore struct{ recStore }

func (*failStatsStore) Stats(context.Context) (index.Stats, error) {
	return index.Stats{}, errors.New("stats fail")
}

type failSearchStore struct{ recStore }

func (*failSearchStore) Search(context.Context, index.Query) ([]index.Hit, error) {
	return nil, errors.New("search fail")
}

type failEmbed struct{}

func (failEmbed) ModelID() string     { return "x" }
func (failEmbed) ModelSHA256() string { return "y" }
func (failEmbed) Dim() int            { return 384 }
func (failEmbed) MaxBatch() int       { return 8 }
func (failEmbed) Embed(context.Context, []string) ([][]float32, error) {
	return nil, errors.New("embed fail")
}

type emptyEmbed struct{}

func (emptyEmbed) ModelID() string     { return "x" }
func (emptyEmbed) ModelSHA256() string { return "y" }
func (emptyEmbed) Dim() int            { return 384 }
func (emptyEmbed) MaxBatch() int       { return 8 }
func (emptyEmbed) Embed(context.Context, []string) ([][]float32, error) {
	return nil, nil
}

var _ evidence.Embedder = failEmbed{}
var _ evidence.Embedder = emptyEmbed{}
