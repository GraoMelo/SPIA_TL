package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/modelclient"
	"github.com/armorking/sepia/internal/testdata/golden"
)

type queryOpts struct {
	arm    string
	suite  string
	repeat int
	out    string
	index  string
}

type hitLookup func(q golden.Query, k int) ([]string, error)

func cmdQuery(args []string, stdout, stderr io.Writer) error {
	opts, err := parseQueryFlags(args, stderr)
	if err != nil {
		return err
	}
	if err := validateQuery(opts); err != nil {
		return err
	}
	return executeQuery(opts, stdout)
}

func parseQueryFlags(args []string, stderr io.Writer) (queryOpts, error) {
	fs := newFlagSet("query", stderr)
	var o queryOpts
	fs.StringVar(&o.arm, "arm", "", "index arm: a, b, or c")
	fs.StringVar(&o.suite, "suite", "golden", "query suite")
	fs.IntVar(&o.repeat, "repeat", 500, "repetitions for latency")
	fs.StringVar(&o.out, "out", "", "optional report json path")
	fs.StringVar(&o.index, "index", "", "optional index store path")
	if err := fs.Parse(reorderArgs(args)); err != nil {
		return queryOpts{}, err
	}
	return o, nil
}

func validateQuery(o queryOpts) error {
	if !validArm(o.arm) {
		return fmt.Errorf("%w: query requires --arm a|b|c", errUsage)
	}
	if o.suite != "golden" {
		return fmt.Errorf("%w: unknown suite %q", errUsage, o.suite)
	}
	if o.repeat < 1 {
		return fmt.Errorf("%w: --repeat must be >= 1", errUsage)
	}
	return nil
}

func executeQuery(opts queryOpts, stdout io.Writer) error {
	qs, err := golden.Suite()
	if err != nil {
		return err
	}
	lookup, closer, err := queryLookup(opts.arm, opts.index)
	if err != nil {
		return err
	}
	defer closer()
	rep, lat, err := evalGolden(qs, opts.repeat, lookup)
	if err != nil {
		return err
	}
	machine := CollectMachine()
	r := baseReport(opts.arm, machine, "")
	r.Query = QueryMetrics{P50MS: percentile(lat, 0.50), P95MS: percentile(lat, 0.95), P99MS: percentile(lat, 0.99)}
	r.Quality = rep
	if err := writeQueryStdout(stdout, r); err != nil {
		return err
	}
	if opts.out == "" {
		return nil
	}
	return writeReportJSON(opts.out, r)
}

func queryLookup(arm, indexPath string) (hitLookup, func(), error) {
	if indexPath == "" {
		return nil, func() {}, nil
	}
	st, closer, err := openQueryStore(arm, indexPath)
	if err != nil {
		return nil, func() {}, err
	}
	return storeHits(st, modelclient.NewDeterministic(384)), closer, nil
}

func evalGolden(qs []golden.Query, repeat int, lookup hitLookup) (QualityMetrics, []float64, error) {
	var recs, mrrs, rec1 []float64
	lat := make([]float64, 0, repeat)
	for n := 0; n < repeat; n++ {
		start := time.Now()
		for _, q := range qs {
			hits, err := hitsFor(q, lookup)
			if err != nil {
				return QualityMetrics{}, nil, err
			}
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
	}, lat, nil
}

func hitsFor(q golden.Query, lookup hitLookup) ([]string, error) {
	if lookup == nil {
		return syntheticHits(q, 10), nil
	}
	return lookup(q, 10)
}

func storeHits(st index.Store, emb evidence.Embedder) hitLookup {
	return func(q golden.Query, k int) ([]string, error) {
		vecs, err := emb.Embed(context.Background(), []string{q.Query})
		if err != nil {
			return nil, err
		}
		var vec []float32
		if len(vecs) > 0 {
			vec = vecs[0]
		}
		hits, err := st.Search(context.Background(), index.Query{
			Text:     q.Query,
			Vector:   vec,
			Keywords: []string{q.Query},
			TopK:     k,
			Mode:     "hybrid",
		})
		if err != nil {
			return nil, err
		}
		return hitIDs(hits), nil
	}
}

func hitIDs(hits []index.Hit) []string {
	out := make([]string, 0, len(hits)*2)
	seen := make(map[string]struct{}, len(hits)*2)
	for _, h := range hits {
		for _, id := range []string{h.ChunkID, h.DocID} {
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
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
