package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/armorking/sepia/internal/version"
)

type Report struct {
	HardwareFingerprint string         `json:"hardware_fingerprint"`
	CPUModel            string         `json:"cpu_model"`
	Cores               int            `json:"cores"`
	RAMGB               int            `json:"ram_gb"`
	Disk                string         `json:"disk"`
	OS                  string         `json:"os"`
	Go                  string         `json:"go"`
	Commit              string         `json:"commit"`
	Arm                 string         `json:"arm"`
	ModelID             string         `json:"model_id"`
	ModelSHA256         string         `json:"model_sha256"`
	CorpusLocation      string         `json:"corpus_location"`
	GOMAXPROCS          int            `json:"gomaxprocs"`
	GOMEMLIMIT          string         `json:"gomemlimit"`
	GOGC                string         `json:"gogc"`
	RunIndex            int            `json:"run_index"`
	Warmup              bool           `json:"warmup"`
	PageCacheDrop       string         `json:"page_cache_drop"`
	Ingest              IngestMetrics  `json:"ingest"`
	Query               QueryMetrics   `json:"query"`
	Quality             QualityMetrics `json:"quality"`
}

type IngestMetrics struct {
	FilesPerSec  float64 `json:"files_per_sec"`
	MBPerSec     float64 `json:"mb_per_sec"`
	ChunksPerSec float64 `json:"chunks_per_sec"`
	EmbedPerSec  float64 `json:"embed_per_sec"`
	ParseMS      float64 `json:"parse_ms"`
	ChunkMS      float64 `json:"chunk_ms"`
	EmbedMS      float64 `json:"embed_ms"`
	UpsertMS     float64 `json:"upsert_ms"`
	IndexBuildMS float64 `json:"index_build_ms"`
	PeakRSSBytes uint64  `json:"peak_rss_bytes"`
	IndexBytes   int64   `json:"index_bytes"`
	CorpusBytes  int64   `json:"corpus_bytes"`
	Files        int     `json:"files"`
	Chunks       int     `json:"chunks"`
}

type QueryMetrics struct {
	P50MS   float64                      `json:"p50_ms"`
	P95MS   float64                      `json:"p95_ms"`
	P99MS   float64                      `json:"p99_ms"`
	ByClass map[string]QueryClassMetrics `json:"by_class"`
}

type QueryClassMetrics struct {
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
	P99MS float64 `json:"p99_ms"`
}

type QualityMetrics struct {
	RecallAt10     float64 `json:"recall_at_10"`
	MRRAt10        float64 `json:"mrr_at_10"`
	RecallAt1Exact float64 `json:"recall_at_1_exact_term"`
	GapPrecision   float64 `json:"gap_precision"`
	GapRecall      float64 `json:"gap_recall"`
	GapF1          float64 `json:"gap_f1"`
}

func baseReport(arm string, machine MachineInfo, corpus string) Report {
	return Report{
		HardwareFingerprint: Fingerprint(machine),
		CPUModel:            machine.CPUModel,
		Cores:               machine.Cores,
		RAMGB:               machine.RAMGB,
		Disk:                machine.Disk,
		OS:                  machine.OS,
		Go:                  runtime.Version(),
		Commit:              version.Commit,
		Arm:                 arm,
		ModelID:             "deterministic",
		ModelSHA256:         hex.EncodeToString(sha256sum("deterministic:384")),
		CorpusLocation:      corpusLocation(corpus),
		GOMAXPROCS:          runtime.GOMAXPROCS(0),
		GOMEMLIMIT:          os.Getenv("GOMEMLIMIT"),
		GOGC:                os.Getenv("GOGC"),
	}
}

func sha256sum(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

func writeReportJSON(path string, r Report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func loadReport(path string) (Report, error) {
	var r Report
	b, err := os.ReadFile(path)
	if err != nil {
		return Report{}, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Report{}, err
	}
	return r, nil
}

func isRunJSON(name string) bool {
	return strings.HasPrefix(name, "run-") && strings.HasSuffix(name, ".json")
}
