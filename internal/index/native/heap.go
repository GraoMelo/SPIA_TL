package native

import "sort"

type topK struct {
	k    int
	data []scored
}

func newTopK(k int) *topK {
	if k < 0 {
		k = 0
	}
	return &topK{k: k, data: make([]scored, 0, k)}
}

func (t *topK) push(s scored) {
	if t.k == 0 {
		return
	}
	if len(t.data) < t.k {
		t.data = append(t.data, s)
		if len(t.data) == t.k {
			t.heapify()
		}
		return
	}
	if !better(s, t.data[0]) {
		return
	}
	t.data[0] = s
	t.siftDown(0)
}

func (t *topK) heapify() {
	for i := len(t.data)/2 - 1; i >= 0; i-- {
		t.siftDown(i)
	}
}

func (t *topK) siftDown(i int) {
	n := len(t.data)
	for {
		l := 2*i + 1
		if l >= n {
			return
		}
		small := l
		r := l + 1
		if r < n && lessScore(t.data[r], t.data[small]) {
			small = r
		}
		if !lessScore(t.data[small], t.data[i]) {
			return
		}
		t.data[i], t.data[small] = t.data[small], t.data[i]
		i = small
	}
}

func (t *topK) sorted() []scored {
	out := append([]scored(nil), t.data...)
	sortScored(out)
	return out
}

func takeTop(in []scored, k int) []scored {
	h := newTopK(k)
	for _, s := range in {
		h.push(s)
	}
	return h.sorted()
}

func sortScored(s []scored) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].score != s[j].score {
			return s[i].score > s[j].score
		}
		return s[i].row < s[j].row
	})
}

func lessScore(a, b scored) bool {
	if a.score != b.score {
		return a.score < b.score
	}
	return a.row > b.row
}

func better(a, b scored) bool {
	return lessScore(b, a)
}
