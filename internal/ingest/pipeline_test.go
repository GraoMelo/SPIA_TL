package ingest

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/modelclient"
	"github.com/armorking/sepia/internal/platform"
)

func TestMain(m *testing.M) {
	_ = modelclient.NewDeterministic(8)
	os.Exit(m.Run())
}

func testPipe(t *testing.T, root string, store *fakeStore, emb evidence.Embedder) *Pipeline {
	t.Helper()
	if store == nil {
		store = newFakeStore()
	}
	if emb == nil {
		emb = modelclient.NewDeterministic(8)
	}
	return &Pipeline{
		Store:    store,
		Embedder: emb,
		Clock:    evidence.FixedClock{T: time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)},
		Opts: Options{
			Roots:          []string{root},
			HotWorkers:     2,
			StructWorkers:  1,
			SlowWorkers:    1,
			EmbedBatch:     16,
			SlowItemBudget: 2 * time.Second,
			StatePath:      filepath.Join(t.TempDir(), "state.json"),
			StateEvery:     1,
		},
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(platform.LongPath(path), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDocIDDedupSkipsReparse(t *testing.T) {
	root := t.TempDir()
	body := "same bytes for both copies\n"
	writeFile(t, filepath.Join(root, "a.txt"), body)
	writeFile(t, filepath.Join(root, "sub", "b.txt"), body)
	store := newFakeStore()
	p := testPipe(t, root, store, nil)
	sum, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Parsed != 1 {
		t.Fatalf("parsed=%d", sum.Parsed)
	}
	if sum.DocDedupHits != 1 {
		t.Fatalf("dedup=%d", sum.DocDedupHits)
	}
	found := false
	for _, paths := range sum.SourcePaths {
		if len(paths) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("source paths %+v", sum.SourcePaths)
	}
}

func TestContentIDDedupSkipsEmbed(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.csv"), "col\nsame\nalpha\n")
	writeFile(t, filepath.Join(root, "b.csv"), "col\nsame\nbeta\n")
	emb := newCountingEmbedder()
	store := newFakeStore()
	p := testPipe(t, root, store, emb)
	sum, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if emb.callCount() != 1 {
		t.Fatalf("embed calls=%d", emb.callCount())
	}
	if sum.EmbedDedupHits < 1 {
		t.Fatalf("embed dedup=%d chunks=%d", sum.EmbedDedupHits, sum.Chunks)
	}
}

func TestSlowQueueDoesNotBlockHot(t *testing.T) {
	slowItemHook = func(ctx context.Context, _ string) error {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() { slowItemHook = nil }()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "hot.txt"), "hot content here\n")
	writeFile(t, filepath.Join(root, "pic.png"), "not-a-real-png")
	store := newFakeStore()
	p := testPipe(t, root, store, nil)
	p.Opts.SlowItemBudget = time.Second
	p.Opts.HotWorkers = 1
	p.Opts.SlowWorkers = 1
	start := time.Now()
	sum, err := p.Run(context.Background(), nil)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 2500*time.Millisecond {
		t.Fatalf("elapsed %s", elapsed)
	}
	if len(sum.Deferred) != 1 {
		t.Fatalf("deferred=%v", sum.Deferred)
	}
	if len(store.chunkIDs()) == 0 {
		t.Fatal("hot missing")
	}
}

func TestResumeConvergence(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 12; i++ {
		writeFile(t, filepath.Join(root, "f"+itoa(i)+".txt"), "doc "+itoa(i)+" unique payload\n")
	}
	baseStore := newFakeStore()
	base := testPipe(t, root, baseStore, nil)
	want, err := base.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	wantSet := idSet(want.ChunkIDs)
	for point := 1; point <= 10; point++ {
		st := filepath.Join(t.TempDir(), "state.json")
		store := newFakeStore()
		p := testPipe(t, root, store, nil)
		p.Opts.StatePath = st
		p.Opts.HotWorkers = 1
		ctx, cancel := context.WithCancel(context.Background())
		n := 0
		_, _ = p.Run(ctx, func(Progress) {
			n++
			if n >= point {
				cancel()
			}
		})
		cancel()
		p2 := testPipe(t, root, store, nil)
		p2.Opts.StatePath = st
		p2.Opts.HotWorkers = 1
		got, err := p2.Run(context.Background(), nil)
		if err != nil {
			t.Fatalf("point %d: %v", point, err)
		}
		if !sameSet(wantSet, idSet(storeSet(store, got))) {
			t.Fatalf("point %d diverged want %d got %d", point, len(wantSet), len(idSet(storeSet(store, got))))
		}
	}
}

func storeSet(store *fakeStore, sum Summary) []string {
	ids := store.chunkIDs()
	if len(ids) == 0 {
		return sum.ChunkIDs
	}
	return ids
}

func TestSymlinkLoopDetected(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "A")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := makeLoopLink(filepath.Join(dir, "B"), dir); err != nil {
		t.Skip(err)
	}
	writeFile(t, filepath.Join(root, "ok.txt"), "ok\n")
	if symlinkLoop(filepath.Join(root, "ok.txt")) {
		t.Fatal("regular file is not a loop")
	}
	p := testPipe(t, root, nil, nil)
	sum, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.SymlinkLoops) == 0 {
		t.Fatalf("expected loop walked=%d", sum.Walked)
	}
}

func makeLoopLink(link, target string) error {
	if err := os.Symlink(target, link); err == nil {
		return nil
	}
	cmd := exec.Command("cmd", "/C", "mklink", "/J", link, target)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errors.New(string(out) + err.Error())
	}
	return nil
}

func TestErrorAccumulationSingleErr(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "good.txt"), "good file\n")
	writeFile(t, filepath.Join(root, "a.doc"), "not ole")
	writeFile(t, filepath.Join(root, "b.doc"), "not ole")
	writeFile(t, filepath.Join(root, "c.doc"), "not ole")
	store := newFakeStore()
	p := testPipe(t, root, store, nil)
	sum, err := p.Run(context.Background(), nil)
	if err == nil {
		t.Fatal("want err")
	}
	if len(sum.Failed) != 3 {
		t.Fatalf("failed=%d", len(sum.Failed))
	}
	if len(store.chunkIDs()) == 0 {
		t.Fatal("good file missing")
	}
}

func TestDeterministicOrdering(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "c.txt"), "ccc\n")
	writeFile(t, filepath.Join(root, "a.txt"), "aaa\n")
	writeFile(t, filepath.Join(root, "b.txt"), "bbb\n")
	var prev []string
	for i := 0; i < 5; i++ {
		store := newFakeStore()
		p := testPipe(t, root, store, nil)
		sum, err := p.Run(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			prev = append([]string(nil), sum.ChunkIDs...)
			continue
		}
		if strings.Join(prev, ",") != strings.Join(sum.ChunkIDs, ",") {
			t.Fatalf("run %d diverged", i)
		}
	}
}

func TestMaxFileSizeAndSkipSlow(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "big.txt"), strings.Repeat("x", 64))
	writeFile(t, filepath.Join(root, "pic.png"), "img")
	p := testPipe(t, root, nil, nil)
	p.Opts.MaxFileSize = 8
	p.Opts.SkipSlowQueue = true
	sum, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Parsed != 0 {
		t.Fatalf("parsed=%d", sum.Parsed)
	}
	if len(sum.Deferred) != 1 {
		t.Fatalf("deferred=%v", sum.Deferred)
	}
}

func TestNilDepsAndDefaults(t *testing.T) {
	_, err := (&Pipeline{}).Run(context.Background(), nil)
	if !errors.Is(err, errNilStore) {
		t.Fatalf("store: %v", err)
	}
	_, err = (&Pipeline{Store: newFakeStore()}).Run(context.Background(), nil)
	if !errors.Is(err, errNilEmbedder) {
		t.Fatalf("emb: %v", err)
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "hello\n")
	p := &Pipeline{
		Store:    newFakeStore(),
		Embedder: modelclient.NewDeterministic(8),
		Opts:     Options{Roots: []string{root}, StatePath: filepath.Join(t.TempDir(), "st.json")},
	}
	if _, err := p.Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestParsersCoverage(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "n.md"), "# One\nhello\n# Two\nworld\n")
	writeFile(t, filepath.Join(root, "n.tsv"), "a\tb\n1\t2\n")
	writeFile(t, filepath.Join(root, "n.html"), "<html><h1>Hi</h1><p>there</p></html>")
	writeFile(t, filepath.Join(root, "n.json"), "{\"a\":1}\n")
	writeFile(t, filepath.Join(root, "n.mbox"), "From a@b Tue\nSubject: x\n\nbody\nFrom c@d\n\nsecond\n")
	writeZip(t, filepath.Join(root, "n.docx"), map[string]string{"word/document.xml": "<w:p>hello zip</w:p>"})
	writeZip(t, filepath.Join(root, "n.xlsx"), map[string]string{"xl/sharedStrings.xml": "<t>cell</t>"})
	writeZip(t, filepath.Join(root, "n.pptx"), map[string]string{"ppt/slides/slide1.xml": "<a:t>slide</a:t>"})
	writeFile(t, filepath.Join(root, "n.pdf"), "%PDF-1.4\n(HelloPDFText)\n")
	writeFile(t, filepath.Join(root, "bad.pdf"), "nope")
	writeFile(t, filepath.Join(root, "empty.mbox"), "")
	p := testPipe(t, root, nil, nil)
	sum, err := p.Run(context.Background(), nil)
	if err == nil {
		t.Fatal("want parse errs")
	}
	if sum.Chunks == 0 {
		t.Fatal("no chunks")
	}
}

func TestStateCorruptAndEmptyRoot(t *testing.T) {
	root := t.TempDir()
	st := filepath.Join(t.TempDir(), "state.json")
	writeFile(t, st, "{not json")
	p := testPipe(t, root, nil, nil)
	p.Opts.StatePath = st
	if _, err := p.Run(context.Background(), nil); err == nil {
		t.Fatal("corrupt state")
	}
	ciRoot := t.TempDir()
	writeFile(t, filepath.Join(ciRoot, "Case.txt"), "abc\n")
	p2 := testPipe(t, ciRoot, nil, nil)
	p2.Opts.CaseInsensitivePaths = true
	if _, err := p2.Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestFailReasonLocked(t *testing.T) {
	if failReason(nil) != "" {
		t.Fatal("nil")
	}
	if failReason(platform.ErrLocked) != "locked" {
		t.Fatal("locked")
	}
	if pathKey("A/B", true) != "A/B" {
		t.Fatal("sensitive")
	}
	if pathKey("A/B", false) != "a/b" {
		t.Fatal("fold")
	}
}

func TestZipNameMatchAndPrintable(t *testing.T) {
	if !zipNameMatch("ppt/slides/s.xml", []string{"ppt/slides/"}) {
		t.Fatal("prefix")
	}
	if zipNameMatch("nope", []string{"x"}) {
		t.Fatal("miss")
	}
	got := extractPrintable([]byte("ab\x00abcd\x01"))
	if !strings.Contains(got, "abcd") {
		t.Fatalf("%q", got)
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for k := range files {
		names = append(names, k)
	}
	for _, k := range names {
		fw, err := w.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(files[k])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, buf.String())
}

func idSet(ids []string) map[string]struct{} {
	m := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	return m
}

func sameSet(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return "1" + string(rune('0'+i-10))
}
