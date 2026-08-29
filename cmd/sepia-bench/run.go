package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sort"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/ingest"
	"github.com/armorking/sepia/internal/modelclient"
)

type runOpts struct {
	arm     string
	corpus  string
	out     string
	runs    int
	profile bool
}

func cmdRun(args []string, stdout, stderr io.Writer) error {
	opts, err := parseRunFlags(args, stderr)
	if err != nil {
		return err
	}
	if err := validateRun(opts); err != nil {
		return err
	}
	return executeRun(opts, stdout)
}

func parseRunFlags(args []string, stderr io.Writer) (runOpts, error) {
	fs := newFlagSet("run", stderr)
	var o runOpts
	fs.StringVar(&o.arm, "arm", "", "index arm: a, b, or c")
	fs.StringVar(&o.corpus, "corpus", "", "corpus path")
	fs.StringVar(&o.out, "out", "", "output directory")
	fs.IntVar(&o.runs, "runs", 3, "executions (first discarded as warmup)")
	fs.BoolVar(&o.profile, "profile", false, "write cpu and mem profiles under out/pprof")
	if err := fs.Parse(reorderArgs(args)); err != nil {
		return runOpts{}, err
	}
	return o, nil
}

func validateRun(o runOpts) error {
	if !validArm(o.arm) {
		return fmt.Errorf("%w: run requires --arm a|b|c", errUsage)
	}
	if o.corpus == "" || o.out == "" {
		return fmt.Errorf("%w: run requires --corpus and --out", errUsage)
	}
	if o.runs < 1 {
		return fmt.Errorf("%w: --runs must be >= 1", errUsage)
	}
	st, err := os.Stat(o.corpus)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("corpus is not a directory: %s", o.corpus)
	}
	return nil
}

func validArm(arm string) bool {
	switch arm {
	case "a", "b", "c":
		return true
	default:
		return false
	}
}

func executeRun(opts runOpts, stdout io.Writer) error {
	stop, err := maybeStartProfile(opts)
	if err != nil {
		return err
	}
	if stop != nil {
		defer stop()
	}
	machine := CollectMachine()
	if err := os.MkdirAll(opts.out, 0o755); err != nil {
		return err
	}
	var kept []float64
	var last Report
	for i := 1; i <= opts.runs; i++ {
		drop := ""
		if i > 1 {
			drop = dropPageCache()
		}
		r, err := measureIngest(opts, machine, i, drop)
		if err != nil {
			return err
		}
		path := filepath.Join(opts.out, fmt.Sprintf("run-%d.json", i))
		if err := writeReportJSON(path, r); err != nil {
			return err
		}
		last = r
		if !r.Warmup {
			kept = append(kept, r.Ingest.FilesPerSec)
		}
		fmt.Fprintf(stdout, "run %d warmup=%t files_per_sec=%.3f\n", i, r.Warmup, r.Ingest.FilesPerSec)
	}
	agg := last
	agg.RunIndex = 0
	agg.Warmup = false
	agg.Ingest.FilesPerSec = Median(kept)
	if err := writeReportJSON(filepath.Join(opts.out, "aggregate.json"), agg); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "median files_per_sec=%.3f iqr=%.3f\n", Median(kept), IQR(kept))
	return nil
}

func measureIngest(opts runOpts, machine MachineInfo, n int, drop string) (Report, error) {
	r := baseReport(opts.arm, machine, opts.corpus)
	r.RunIndex = n
	r.Warmup = n == 1 && opts.runs > 1
	r.PageCacheDrop = drop
	runDir := filepath.Join(opts.out, fmt.Sprintf("index-run-%d", n))
	store, closer, err := setupRunStore(opts.arm, runDir)
	if err != nil {
		return Report{}, err
	}
	defer closer()
	sum, elapsed, err := runPipeline(store, opts.corpus, filepath.Join(runDir, "ingest-state.json"))
	if err != nil {
		return Report{}, err
	}
	cbytes, err := dirBytes(opts.corpus)
	if err != nil {
		return Report{}, err
	}
	st := statsOrDir(store, runDir)
	fillIngestMetrics(&r, sum, elapsed, cbytes, st)
	return r, nil
}

func setupRunStore(arm, runDir string) (index.Store, func(), error) {
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return nil, func() {}, err
	}
	return openDumpStore(arm, runDir)
}

func runPipeline(store index.Store, corpus, statePath string) (ingest.Summary, time.Duration, error) {
	abs, err := filepath.Abs(corpus)
	if err != nil {
		return ingest.Summary{}, 0, err
	}
	p := &ingest.Pipeline{
		Store:    store,
		Embedder: modelclient.NewDeterministic(384),
		Clock:    evidence.FixedClock{T: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		Opts: ingest.Options{
			Roots:         []string{abs},
			SkipSlowQueue: true,
			StatePath:     statePath,
		},
	}
	start := time.Now()
	sum, err := p.Run(context.Background(), nil)
	return sum, time.Since(start), err
}

func fillIngestMetrics(r *Report, sum ingest.Summary, elapsed time.Duration, corpusBytes int64, st index.Stats) {
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	sec := elapsed.Seconds()
	r.Ingest.Files = sum.Documents
	r.Ingest.Chunks = sum.Chunks
	r.Ingest.CorpusBytes = corpusBytes
	r.Ingest.IndexBytes = st.IndexBytes
	r.Ingest.FilesPerSec = float64(sum.Documents) / sec
	r.Ingest.MBPerSec = (float64(corpusBytes) / (1024 * 1024)) / sec
	r.Ingest.ChunksPerSec = float64(sum.Chunks) / sec
	r.Ingest.EmbedPerSec = r.Ingest.ChunksPerSec
	r.Ingest.ParseMS = float64(elapsed.Milliseconds())
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	r.Ingest.PeakRSSBytes = ms.Alloc
}

func dirBytes(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		total += info.Size()
		return nil
	})
	return total, err
}

func statsOrDir(store index.Store, dir string) index.Stats {
	st, err := store.Stats(context.Background())
	if err != nil || st.IndexBytes == 0 {
		n, _ := dirBytes(dir)
		st.IndexBytes = n
	}
	return st
}

func hashWalk(root string) (int, int64, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	sort.Strings(paths)
	var total int64
	h := sha256.New()
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return 0, 0, err
		}
		total += int64(len(b))
		h.Write(b)
	}
	_ = h.Sum(nil)
	return len(paths), total, nil
}

func dropPageCache() string {
	if runtime.GOOS == "windows" {
		return "unsupported: Windows cannot drop page cache; reported as limitation"
	}
	return "skipped: drop_caches requires root; not attempted in this runner"
}

func maybeStartProfile(opts runOpts) (func(), error) {
	if !opts.profile {
		return nil, nil
	}
	dir := filepath.Join(opts.out, "pprof")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	cpuPath := filepath.Join(dir, "cpu.pprof")
	f, err := os.Create(cpuPath)
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		pprof.StopCPUProfile()
		f.Close()
		mem, err := os.Create(filepath.Join(dir, "mem.pprof"))
		if err != nil {
			return
		}
		_ = pprof.WriteHeapProfile(mem)
		mem.Close()
		_ = os.WriteFile(filepath.Join(dir, "top.txt"), []byte("see cpu.pprof / mem.pprof; go tool pprof for top functions\n"), 0o644)
	}, nil
}
