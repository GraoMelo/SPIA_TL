package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
)

type FloorFile struct {
	Schema             int                `json:"schema"`
	DefaultNewPackage  float64            `json:"default_new_package"`
	Packages           map[string]float64 `json:"packages"`
	Excluded           []string           `json:"excluded"`
}

type Violation struct {
	Package  string
	Measured float64
	Floor    float64
}

type Raise struct {
	Package string
	From    float64
	To      float64
}

type coverBlock struct {
	key   string
	stmts int
	count int
}

func main() {
	profile := flag.String("profile", "", "go cover profile")
	floorPath := flag.String("floor", "reports/coverage-floor.json", "floor file")
	update := flag.Bool("update", false, "raise floors when measured is higher")
	flag.Parse()
	if *profile == "" {
		fmt.Fprintln(os.Stderr, "coverfloor: -profile is required")
		os.Exit(2)
	}
	measured, err := aggregateByPackage(*profile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "coverfloor: %v\n", err)
		os.Exit(1)
	}
	floor, err := loadFloor(*floorPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "coverfloor: %v\n", err)
		os.Exit(1)
	}
	violations, raises := compareWithFloor(measured, floor.Packages, floor.DefaultNewPackage, floor.Excluded)
	for _, r := range raises {
		fmt.Printf("RAISE %s %.4f -> %.4f\n", r.Package, r.From, r.To)
		floor.Packages[r.Package] = r.To
	}
	for _, v := range violations {
		fmt.Printf("FAIL %s measured=%.4f floor=%.4f\n", v.Package, v.Measured, v.Floor)
	}
	if *update {
		if err := writeFloor(*floorPath, floor); err != nil {
			fmt.Fprintf(os.Stderr, "coverfloor: write: %v\n", err)
			os.Exit(1)
		}
	}
	if len(violations) > 0 {
		os.Exit(1)
	}
}

func loadFloor(path string) (FloorFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return FloorFile{}, err
	}
	var f FloorFile
	if err := json.Unmarshal(data, &f); err != nil {
		return FloorFile{}, err
	}
	if f.Packages == nil {
		f.Packages = map[string]float64{}
	}
	return f, nil
}

func writeFloor(path string, f FloorFile) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func aggregateByPackage(profile string) (map[string]float64, error) {
	f, err := os.Open(profile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	blocks, err := parseProfile(f)
	if err != nil {
		return nil, err
	}
	blocks = dedupBlocks(blocks)
	totals := map[string]int{}
	covered := map[string]int{}
	for _, b := range blocks {
		pkg := packageOf(b.key)
		totals[pkg] += b.stmts
		if b.count > 0 {
			covered[pkg] += b.stmts
		}
	}
	out := map[string]float64{}
	for pkg, total := range totals {
		if total == 0 {
			out[pkg] = 1
			continue
		}
		out[pkg] = float64(covered[pkg]) / float64(total)
	}
	return out, nil
}

func parseProfile(f *os.File) ([]coverBlock, error) {
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return nil, fmt.Errorf("empty profile")
	}
	var blocks []coverBlock
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		b, ok := parseBlockLine(line)
		if !ok {
			return nil, fmt.Errorf("bad profile line: %s", line)
		}
		blocks = append(blocks, b)
	}
	return blocks, sc.Err()
}

func parseBlockLine(line string) (coverBlock, bool) {
	file, rest, ok := strings.Cut(line, ":")
	if !ok {
		return coverBlock{}, false
	}
	span, nums, ok := strings.Cut(rest, " ")
	if !ok {
		return coverBlock{}, false
	}
	stmtStr, countStr, ok := strings.Cut(nums, " ")
	if !ok {
		return coverBlock{}, false
	}
	stmts, err1 := strconv.Atoi(stmtStr)
	count, err2 := strconv.Atoi(countStr)
	if err1 != nil || err2 != nil {
		return coverBlock{}, false
	}
	return coverBlock{key: file + ":" + span, stmts: stmts, count: count}, true
}

func dedupBlocks(blocks []coverBlock) []coverBlock {
	best := map[string]coverBlock{}
	for _, b := range blocks {
		prev, ok := best[b.key]
		if !ok || b.count > prev.count {
			best[b.key] = b
		}
	}
	keys := make([]string, 0, len(best))
	for k := range best {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]coverBlock, 0, len(keys))
	for _, k := range keys {
		out = append(out, best[k])
	}
	return out
}

func packageOf(blockKey string) string {
	file, _, _ := strings.Cut(blockKey, ":")
	i := strings.LastIndex(file, "/")
	if i < 0 {
		return file
	}
	return file[:i]
}

func compareWithFloor(measured, floor map[string]float64, def float64, excluded []string) ([]Violation, []Raise) {
	skip := map[string]bool{}
	for _, e := range excluded {
		skip[e] = true
	}
	var violations []Violation
	var raises []Raise
	names := make([]string, 0, len(measured))
	for pkg := range measured {
		names = append(names, pkg)
	}
	sort.Strings(names)
	for _, pkg := range names {
		if skip[pkg] {
			continue
		}
		got := round4(measured[pkg])
		want, ok := floor[pkg]
		if !ok {
			want = def
		}
		want = round4(want)
		if got < want {
			violations = append(violations, Violation{Package: pkg, Measured: got, Floor: want})
			continue
		}
		if got > want {
			raises = append(raises, Raise{Package: pkg, From: want, To: got})
		}
	}
	return violations, raises
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
