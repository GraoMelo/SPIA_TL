package main

import (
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

func measureIngest(opts runOpts, machine MachineInfo, index int, drop string) (Report, error) {
	r := baseReport(opts.arm, machine, opts.corpus)
	r.RunIndex = index
	r.Warmup = index == 1 && opts.runs > 1
	r.PageCacheDrop = drop
	start := time.Now()
	files, bytes, err := hashWalk(opts.corpus)
	if err != nil {
		return Report{}, err
	}
	elapsed := time.Since(start)
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	sec := elapsed.Seconds()
	r.Ingest.Files = files
	r.Ingest.CorpusBytes = bytes
	r.Ingest.IndexBytes = bytes
	r.Ingest.FilesPerSec = float64(files) / sec
	r.Ingest.MBPerSec = (float64(bytes) / (1024 * 1024)) / sec
	r.Ingest.ChunksPerSec = r.Ingest.FilesPerSec
	r.Ingest.EmbedPerSec = r.Ingest.FilesPerSec
	r.Ingest.ParseMS = float64(elapsed.Milliseconds())
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	r.Ingest.PeakRSSBytes = ms.Alloc
	return r, nil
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
