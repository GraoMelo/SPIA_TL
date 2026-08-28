package main

import (
	"math"
	"sort"
)

func Median(values []float64) float64 {
	return percentile(values, 0.5)
}

func IQR(values []float64) float64 {
	return percentile(values, 0.75) - percentile(values, 0.25)
}

func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	if len(cp) == 1 {
		return cp[0]
	}
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	pos := p * float64(len(cp)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return cp[lo]
	}
	w := pos - float64(lo)
	return cp[lo]*(1-w) + cp[hi]*w
}

func RecallAtK(relevant, results []string, k int) float64 {
	if len(relevant) == 0 {
		return 1
	}
	if k < 0 {
		k = 0
	}
	if k > len(results) {
		k = len(results)
	}
	want := make(map[string]struct{}, len(relevant))
	for _, id := range relevant {
		want[id] = struct{}{}
	}
	hit := 0
	seen := make(map[string]struct{})
	for _, id := range results[:k] {
		if _, ok := want[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		hit++
	}
	return float64(hit) / float64(len(want))
}

func MRRAtK(relevant, results []string, k int) float64 {
	if len(relevant) == 0 {
		return 1
	}
	if k < 0 {
		k = 0
	}
	if k > len(results) {
		k = len(results)
	}
	want := make(map[string]struct{}, len(relevant))
	for _, id := range relevant {
		want[id] = struct{}{}
	}
	for i, id := range results[:k] {
		if _, ok := want[id]; ok {
			return 1 / float64(i+1)
		}
	}
	return 0
}
