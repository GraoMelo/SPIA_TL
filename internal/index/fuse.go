package index

import "sort"

const DefaultRRFK = 60

func FuseRRF(vec, fts []Hit, k int) []Hit {
	if k <= 0 {
		k = DefaultRRFK
	}
	scores := make(map[string]float64, len(vec)+len(fts))
	meta := make(map[string]Hit, len(vec)+len(fts))
	addRanks(scores, meta, vec, k)
	addRanks(scores, meta, fts, k)
	return sortFused(scores, meta)
}

func addRanks(scores map[string]float64, meta map[string]Hit, list []Hit, k int) {
	seen := make(map[string]struct{}, len(list))
	for rank, h := range list {
		if h.ChunkID == "" {
			continue
		}
		if _, ok := seen[h.ChunkID]; ok {
			continue
		}
		seen[h.ChunkID] = struct{}{}
		scores[h.ChunkID] += 1.0 / (float64(k) + float64(rank+1))
		prev, ok := meta[h.ChunkID]
		if !ok {
			meta[h.ChunkID] = h
			continue
		}
		if prev.DocID == "" && h.DocID != "" {
			prev.DocID = h.DocID
			meta[h.ChunkID] = prev
		}
	}
}

func sortFused(scores map[string]float64, meta map[string]Hit) []Hit {
	ids := make([]string, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Hit, 0, len(ids))
	for _, id := range ids {
		h := meta[id]
		h.ChunkID = id
		h.Score = scores[id]
		h.Source = "rrf"
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ChunkID < out[j].ChunkID
	})
	return out
}
