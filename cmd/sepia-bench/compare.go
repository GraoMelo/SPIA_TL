package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func cmdCompare(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("compare", stderr)
	out := fs.String("out", "", "summary markdown path")
	force := fs.Bool("force", false, "allow mixed hardware fingerprints")
	if err := fs.Parse(reorderArgs(args)); err != nil {
		return err
	}
	dirs := fs.Args()
	if len(dirs) < 2 {
		return fmt.Errorf("%w: compare requires at least two report directories", errUsage)
	}
	if *out == "" {
		return fmt.Errorf("%w: compare requires --out", errUsage)
	}
	groups, err := loadReportDirs(dirs)
	if err != nil {
		return err
	}
	body, err := compareGroups(groups, *force)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil && filepath.Dir(*out) != "." {
		return err
	}
	if err := os.WriteFile(*out, []byte(body), 0o644); err != nil {
		return err
	}
	fmt.Fprint(stdout, body)
	return nil
}

func loadReportDirs(dirs []string) ([][]Report, error) {
	out := make([][]Report, 0, len(dirs))
	for _, dir := range dirs {
		reps, err := loadDirReports(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, reps)
	}
	return out, nil
}

func loadDirReports(dir string) ([]Report, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if isRunJSON(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") && e.Name() != "aggregate.json" {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no reports in %s", dir)
	}
	reps := make([]Report, 0, len(names))
	for _, name := range names {
		r, err := loadReport(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		reps = append(reps, r)
	}
	return reps, nil
}

func compareGroups(groups [][]Report, force bool) (string, error) {
	fps := uniqueFingerprints(groups)
	if len(fps) > 1 && !force {
		return "", fmt.Errorf("mixed hardware fingerprints: %s (pass --force to override)", strings.Join(fps, ", "))
	}
	var b strings.Builder
	b.WriteString("# Benchmark summary\n\n")
	if len(fps) > 1 && force {
		b.WriteString("> **WARNING: mixed hardware fingerprints; comparison forced with --force.**\n")
		b.WriteString(">\n")
		b.WriteString("> fingerprints: `")
		b.WriteString(strings.Join(fps, "`, `"))
		b.WriteString("`\n\n")
	}
	writeSummaryTables(&b, groups)
	return b.String(), nil
}

func uniqueFingerprints(groups [][]Report) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, g := range groups {
		for _, r := range g {
			fp := r.HardwareFingerprint
			if fp == "" {
				continue
			}
			if _, ok := seen[fp]; ok {
				continue
			}
			seen[fp] = struct{}{}
			out = append(out, fp)
		}
	}
	sort.Strings(out)
	return out
}

func writeSummaryTables(b *strings.Builder, groups [][]Report) {
	b.WriteString("## Ingestão\n\n")
	b.WriteString("| arm | files/s median | files/s IQR | MB/s median | files | corpus_location |\n")
	b.WriteString("|---|---:|---:|---:|---:|---|\n")
	for _, g := range groups {
		arm, loc, files := armMeta(g)
		fps := ingestRates(g)
		mbs := ingestMB(g)
		fmt.Fprintf(b, "| %s | %.3f | %.3f | %.3f | %d | %s |\n", arm, Median(fps), IQR(fps), Median(mbs), files, loc)
	}
	b.WriteString("\n## Consulta\n\n")
	b.WriteString("| arm | p50 ms | p95 ms | p99 ms |\n")
	b.WriteString("|---|---:|---:|---:|\n")
	for _, g := range groups {
		arm, _, _ := armMeta(g)
		r := measuredQuery(g)
		fmt.Fprintf(b, "| %s | %.3f | %.3f | %.3f |\n", arm, r.P50MS, r.P95MS, r.P99MS)
	}
	b.WriteString("\n## Qualidade\n\n")
	b.WriteString("| arm | recall@10 | MRR@10 | recall@1 exact | gap precision | gap recall | gap F1 |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|\n")
	for _, g := range groups {
		arm, _, _ := armMeta(g)
		q := measuredQuality(g)
		fmt.Fprintf(b, "| %s | %.3f | %.3f | %.3f | %.3f | %.3f | %.3f |\n", arm, q.RecallAt10, q.MRRAt10, q.RecallAt1Exact, q.GapPrecision, q.GapRecall, q.GapF1)
	}
	b.WriteString("\n## Operação\n\n")
	b.WriteString("| arm | go | commit | gomaxprocs | gomemlimit | gogc | page cache |\n")
	b.WriteString("|---|---|---|---:|---|---|---|\n")
	for _, g := range groups {
		r := lastNonWarmup(g)
		fmt.Fprintf(b, "| %s | %s | %s | %d | %s | %s | %s |\n", r.Arm, r.Go, r.Commit, r.GOMAXPROCS, r.GOMEMLIMIT, r.GOGC, r.PageCacheDrop)
	}
	b.WriteString("\nWindows cannot drop the page cache; WSL may use `sync; echo 3 > /proc/sys/vm/drop_caches` when running as root.\n")
}

func armMeta(g []Report) (arm, loc string, files int) {
	r := lastNonWarmup(g)
	return r.Arm, r.CorpusLocation, r.Ingest.Files
}

func lastNonWarmup(g []Report) Report {
	for i := len(g) - 1; i >= 0; i-- {
		if !g[i].Warmup {
			return g[i]
		}
	}
	if len(g) == 0 {
		return Report{}
	}
	return g[len(g)-1]
}

func ingestRates(g []Report) []float64 {
	var out []float64
	for _, r := range g {
		if r.Warmup {
			continue
		}
		out = append(out, r.Ingest.FilesPerSec)
	}
	return out
}

func ingestMB(g []Report) []float64 {
	var out []float64
	for _, r := range g {
		if r.Warmup {
			continue
		}
		out = append(out, r.Ingest.MBPerSec)
	}
	return out
}

func measuredQuery(g []Report) QueryMetrics {
	return lastNonWarmup(g).Query
}

func measuredQuality(g []Report) QualityMetrics {
	return lastNonWarmup(g).Quality
}
