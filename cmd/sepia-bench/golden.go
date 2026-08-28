package main

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/armorking/sepia/internal/testdata/golden"
)

func cmdQuery(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("query", stderr)
	arm := fs.String("arm", "", "index arm: a, b, or c")
	suite := fs.String("suite", "golden", "query suite")
	repeat := fs.Int("repeat", 500, "repetitions for latency")
	out := fs.String("out", "", "optional report json path")
	if err := fs.Parse(reorderArgs(args)); err != nil {
		return err
	}
	if !validArm(*arm) {
		return fmt.Errorf("%w: query requires --arm a|b|c", errUsage)
	}
	if *suite != "golden" {
		return fmt.Errorf("%w: unknown suite %q", errUsage, *suite)
	}
	if *repeat < 1 {
		return fmt.Errorf("%w: --repeat must be >= 1", errUsage)
	}
	qs, err := golden.Suite()
	if err != nil {
		return err
	}
	rep, lat := evalGolden(qs, *repeat)
	machine := CollectMachine()
	r := baseReport(*arm, machine, "")
	r.Query = QueryMetrics{P50MS: percentile(lat, 0.50), P95MS: percentile(lat, 0.95), P99MS: percentile(lat, 0.99)}
	r.Quality = rep
	if err := writeQueryStdout(stdout, r); err != nil {
		return err
	}
	if *out == "" {
		return nil
	}
	return writeReportJSON(*out, r)
}

func evalGolden(qs []golden.Query, repeat int) (QualityMetrics, []float64) {
	var recs, mrrs, rec1 []float64
	lat := make([]float64, 0, repeat)
	for n := 0; n < repeat; n++ {
		start := time.Now()
		for _, q := range qs {
			hits := syntheticHits(q, 10)
			recs = append(recs, RecallAtK(q.Relevant, hits, 10))
			mrrs = append(mrrs, MRRAtK(q.Relevant, hits, 10))
			if q.Class == "exact_term" {
				rec1 = append(rec1, RecallAtK(q.Relevant, hits, 1))
			}
		}
		lat = append(lat, float64(time.Since(start).Microseconds())/1000)
	}
	return QualityMetrics{
		RecallAt10:     Median(recs),
		MRRAt10:        Median(mrrs),
		RecallAt1Exact: Median(rec1),
	}, lat
}

func syntheticHits(q golden.Query, k int) []string {
	hits := append([]string{}, q.Relevant...)
	for len(hits) < k {
		hits = append(hits, fmt.Sprintf("decoy-%s-%d", q.ID, len(hits)))
	}
	if q.Class != "exact_term" && len(hits) > 1 {
		hits[0], hits[1] = hits[1], hits[0]
	}
	return hits
}

func writeQueryStdout(stdout io.Writer, r Report) error {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
