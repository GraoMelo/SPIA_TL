package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var modulePrefix string

type ccEntry struct {
	Package  string `json:"package"`
	Function string `json:"function"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	CC       int    `json:"complexity"`
}

type coverageBlock struct {
	StartLine     int
	StartCol      int
	EndLine       int
	EndCol        int
	NumStatements int
	Count         int
}

type coverageEntry struct {
	File   string
	Blocks []coverageBlock
}

type result struct {
	Package  string
	Function string
	File     string
	Line     int
	CC       int
	Coverage float64
	CRAP     float64
	Severity string
}

func main() {
	var (
		coveragePath   = flag.String("coverage", "", "coverage profile file")
		ccPath         = flag.String("cc", "", "gocyclo JSON file")
		csvOut         = flag.String("csv", "", "output CSV path")
		mdOut          = flag.String("md", "", "output markdown path")
		maxCRAP        = flag.Float64("max", 60.0, "CRAP threshold")
		skipTestFiles  = flag.Bool("skip-test-files", false, "skip functions in _test.go files")
		failOnCritical = flag.Bool("fail-on-critical", false, "exit 1 if any function exceeds threshold")
	)
	flag.Parse()

	if *coveragePath == "" || *ccPath == "" {
		fmt.Fprintln(os.Stderr, "usage: crap -coverage <file> -cc <file> -csv <out> -md <out> [-max N] [-skip-test-files] [-fail-on-critical]")
		os.Exit(2)
	}

	// Read module prefix from go.mod for path normalization
	modData, err := os.ReadFile("go.mod")
	if err == nil {
		for _, line := range strings.Split(string(modData), "\n") {
			if strings.HasPrefix(line, "module ") {
				modulePrefix = strings.TrimSpace(strings.TrimPrefix(line, "module "))
				break
			}
		}
	}

	ccEntries, err := parseCC(*ccPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse cc: %v\n", err)
		os.Exit(1)
	}

	// Filter out test file entries if requested
	if *skipTestFiles {
		var filtered []ccEntry
		for _, e := range ccEntries {
			if strings.Contains(e.File, "_test.go") {
				continue
			}
			filtered = append(filtered, e)
		}
		ccEntries = filtered
	}

	cov, err := parseCoverage(*coveragePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse coverage: %v\n", err)
		os.Exit(1)
	}

	results := computeCRAP(ccEntries, cov)

	sort.Slice(results, func(i, j int) bool {
		return results[i].CRAP > results[j].CRAP
	})

	if *csvOut != "" {
		if err := writeCSV(results, *csvOut); err != nil {
			fmt.Fprintf(os.Stderr, "write csv: %v\n", err)
			os.Exit(1)
		}
	}
	if *mdOut != "" {
		if err := writeMD(results, *mdOut, *maxCRAP); err != nil {
			fmt.Fprintf(os.Stderr, "write md: %v\n", err)
			os.Exit(1)
		}
	}

	printSummary(results, *maxCRAP)

	if *failOnCritical {
		for _, r := range results {
			if r.CRAP > *maxCRAP {
				os.Exit(1)
			}
		}
	}
}

func parseCC(path string) ([]ccEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Try JSON first
	var entries []ccEntry
	if err := json.Unmarshal(data, &entries); err == nil {
		return entries, nil
	}
	// Fall back to text format: CC <package> <function> <file:line:col>
	var textEntries []ccEntry
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "Average:") || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		cc, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		pkg := fields[1]
		fn := fields[2]
		loc := fields[3]
		// The format is <file>:<line>:<col>. On Windows, <file> contains
		// a drive letter colon (e.g. C:\...), so split at the last two colons.
		lastColon := strings.LastIndex(loc, ":")
		secondLastColon := -1
		if lastColon > 0 {
			secondLastColon = strings.LastIndex(loc[:lastColon], ":")
		}
		if secondLastColon < 0 {
			continue
		}
		file := loc[:secondLastColon]
		// Normalize to relative path with forward slashes
		cwd, _ := os.Getwd()
		cwdSlash := filepath.ToSlash(cwd) + "/"
		fileSlash := filepath.ToSlash(file)
		if strings.HasPrefix(fileSlash, cwdSlash) {
			file = fileSlash[len(cwdSlash):]
		} else {
			file = fileSlash
		}
		lineNum, _ := strconv.Atoi(loc[secondLastColon+1 : lastColon])
		textEntries = append(textEntries, ccEntry{
			Package:  pkg,
			Function: fn,
			File:     file,
			Line:     lineNum,
			CC:       cc,
		})
	}
	return textEntries, scanner.Err()
}

func parseCoverage(path string) (map[string][]coverageBlock, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4*1024*1024), 64*1024*1024)
	result := make(map[string][]coverageBlock)

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "mode:") {
			continue
		}
		// Format: package/file.go:startLine.startCol,endLine.endCol numStmt count
		colonIdx := strings.LastIndex(line, ":")
		if colonIdx < 0 {
			continue
		}
		file := filepath.ToSlash(line[:colonIdx])
		if modulePrefix != "" && strings.HasPrefix(file, modulePrefix+"/") {
			file = strings.TrimPrefix(file, modulePrefix+"/")
		}
		rest := line[colonIdx+1:]
		parts := strings.Fields(rest)
		if len(parts) < 3 {
			continue
		}
		loc := parts[0]
		numStmt, _ := strconv.Atoi(parts[1])
		count, _ := strconv.Atoi(parts[2])

		locParts := strings.Split(loc, ",")
		if len(locParts) != 2 {
			continue
		}
		startParts := strings.Split(locParts[0], ".")
		endParts := strings.Split(locParts[1], ".")
		if len(startParts) != 2 || len(endParts) != 2 {
			continue
		}
		startLine, _ := strconv.Atoi(startParts[0])
		startCol, _ := strconv.Atoi(startParts[1])
		endLine, _ := strconv.Atoi(endParts[0])
		endCol, _ := strconv.Atoi(endParts[1])

		block := coverageBlock{
			StartLine:     startLine,
			StartCol:      startCol,
			EndLine:       endLine,
			EndCol:        endCol,
			NumStatements: numStmt,
			Count:         count,
		}
		result[file] = append(result[file], block)
	}

	return result, nil
}

func computeCRAP(ccEntries []ccEntry, cov map[string][]coverageBlock) []result {
	// Group CC entries by file for block attribution
	byFile := make(map[string][]ccEntry)
	for _, entry := range ccEntries {
		file := filepath.ToSlash(entry.File)
		byFile[file] = append(byFile[file], entry)
	}
	// Sort each group by line so we can find the function owning each block
	for file := range byFile {
		entries := byFile[file]
		sort.Slice(entries, func(i, j int) bool { return entries[i].Line < entries[j].Line })
		byFile[file] = entries
	}

	// For each file, attribute every coverage block to the function whose
	// StartLine is the largest value <= block.StartLine
	coverageByFunc := make(map[string]float64)
	for file, blocks := range cov {
		entries := byFile[file]
		if len(entries) == 0 {
			continue
		}
		covered := make([]int, len(entries))
		total := make([]int, len(entries))
		for _, b := range blocks {
			idx := findFuncIndex(entries, b.StartLine)
			if idx < 0 {
				continue
			}
			total[idx] += b.NumStatements
			if b.Count > 0 {
				covered[idx] += b.NumStatements
			}
		}
		for idx, entry := range entries {
			key := fmt.Sprintf("%s:%s:%d", file, entry.Function, entry.Line)
			if total[idx] == 0 {
				coverageByFunc[key] = 100.0
			} else {
				coverageByFunc[key] = float64(covered[idx]) / float64(total[idx]) * 100.0
			}
		}
	}

	var results []result
	for _, entry := range ccEntries {
		file := filepath.ToSlash(entry.File)
		key := fmt.Sprintf("%s:%s:%d", file, entry.Function, entry.Line)
		coverage, ok := coverageByFunc[key]
		if !ok {
			coverage = 0.0
		}
		crap := crapScore(entry.CC, coverage)
		results = append(results, result{
			Package:  entry.Package,
			Function: entry.FunctionName(),
			File:     file,
			Line:     entry.Line,
			CC:       entry.CC,
			Coverage: coverage,
			CRAP:     crap,
			Severity: severity(crap),
		})
	}

	return results
}

func findFuncIndex(entries []ccEntry, line int) int {
	idx := sort.Search(len(entries), func(i int) bool { return entries[i].Line > line })
	if idx == 0 {
		return -1
	}
	return idx - 1
}

func (e ccEntry) FunctionName() string {
	idx := strings.LastIndex(e.Function, ".")
	if idx >= 0 {
		return e.Function[idx+1:]
	}
	return e.Function
}

func crapScore(cc int, coverage float64) float64 {
	ccF := float64(cc)
	risk := math.Pow(ccF, 2) * math.Pow(1-coverage/100, 3)
	return risk + ccF
}

func severity(crap float64) string {
	if crap < 30 {
		return "acceptable"
	}
	if crap <= 60 {
		return "attention"
	}
	return "critical"
}

func writeCSV(results []result, path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()

	if err := w.Write([]string{"Package", "Function", "File", "Line", "CC", "Coverage", "CRAP", "Severity"}); err != nil {
		return err
	}
	for _, r := range results {
		if err := w.Write([]string{
			r.Package,
			r.Function,
			r.File,
			strconv.Itoa(r.Line),
			strconv.Itoa(r.CC),
			fmt.Sprintf("%.1f", r.Coverage),
			fmt.Sprintf("%.1f", r.CRAP),
			r.Severity,
		}); err != nil {
			return err
		}
	}
	return nil
}

func writeMD(results []result, path string, maxCRAP float64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	acceptable, attention, critical := 0, 0, 0
	for _, r := range results {
		switch r.Severity {
		case "acceptable":
			acceptable++
		case "attention":
			attention++
		case "critical":
			critical++
		}
	}

	fmt.Fprintf(f, "# CRAP Audit Report\n\n")
	fmt.Fprintf(f, "**Threshold:** %.1f\n\n", maxCRAP)
	fmt.Fprintf(f, "| Severity | Count |\n")
	fmt.Fprintf(f, "|----------|-------|\n")
	fmt.Fprintf(f, "| Acceptable (<30) | %d |\n", acceptable)
	fmt.Fprintf(f, "| Attention (30-60) | %d |\n", attention)
	fmt.Fprintf(f, "| Critical (>60) | %d |\n\n", critical)

	fmt.Fprintf(f, "## Top 30 functions by CRAP score\n\n")
	fmt.Fprintf(f, "| Package | Function | File:Line | CC | Coverage | CRAP | Severity |\n")
	fmt.Fprintf(f, "|---------|----------|-----------|----|----------|------|----------|\n")
	limit := 30
	if len(results) < limit {
		limit = len(results)
	}
	for _, r := range results[:limit] {
		fmt.Fprintf(f, "| %s | %s | %s:%d | %d | %.1f%% | %.1f | %s |\n",
			r.Package, r.Function, r.File, r.Line, r.CC, r.Coverage, r.CRAP, r.Severity)
	}

	if critical > 0 {
		fmt.Fprintf(f, "\n## Critical functions (CRAP > %.0f)\n\n", maxCRAP)
		fmt.Fprintf(f, "| Package | Function | File:Line | CC | Coverage | CRAP |\n")
		fmt.Fprintf(f, "|---------|----------|-----------|----|----------|------|\n")
		for _, r := range results {
			if r.Severity == "critical" {
				fmt.Fprintf(f, "| %s | %s | %s:%d | %d | %.1f%% | %.1f |\n",
					r.Package, r.Function, r.File, r.Line, r.CC, r.Coverage, r.CRAP)
			}
		}
	}

	return nil
}

func printSummary(results []result, maxCRAP float64) {
	acceptable, attention, critical := 0, 0, 0
	for _, r := range results {
		switch r.Severity {
		case "acceptable":
			acceptable++
		case "attention":
			attention++
		case "critical":
			critical++
		}
	}
	fmt.Printf("Total functions: %d\n", len(results))
	fmt.Printf("  Acceptable (<30): %d\n", acceptable)
	fmt.Printf("  Attention (30-60): %d\n", attention)
	fmt.Printf("  Critical (>60): %d\n", critical)
	fmt.Printf("Threshold: %.1f\n", maxCRAP)
	fmt.Printf("Gate: %s\n", map[bool]string{true: "FAIL", false: "PASS"}[critical > 0])
	if critical > 0 {
		fmt.Println("\nCritical functions:")
		for _, r := range results {
			if r.Severity == "critical" {
				fmt.Printf("  %s %s %s:%d CC=%d CRAP=%.1f\n", r.Package, r.Function, r.File, r.Line, r.CC, r.CRAP)
			}
		}
	}
}
