package modelclient

import (
	"context"
	"math"
	"testing"
)

func TestDeterministicEmbedderStable(t *testing.T) {
	t.Parallel()
	d := NewDeterministic(384)
	if d.Dim() != 384 || d.ModelID() != "deterministic" || d.Name() != ProviderDeterministic {
		t.Fatalf("meta %+v", d)
	}
	if len(d.ModelSHA256()) != 64 {
		t.Fatalf("sha %s", d.ModelSHA256())
	}
	a, err := d.Embed(context.Background(), []string{"alpha", "beta"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.Embed(context.Background(), []string{"alpha", "beta"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 2 || len(a[0]) != 384 {
		t.Fatalf("shape %d %d", len(a), len(a[0]))
	}
	for i := range a {
		if !vecEqual(a[i], b[i]) {
			t.Fatalf("unstable at %d", i)
		}
		if math.Abs(l2(a[i])-1) > 1e-5 {
			t.Fatalf("norm=%f", l2(a[i]))
		}
	}
	c, err := d.Embed(context.Background(), []string{"alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if !vecEqual(a[0], c[0]) {
		t.Fatal("same text diverged")
	}
	if vecEqual(a[0], a[1]) {
		t.Fatal("different texts collided")
	}
}

func TestDeterministicDefaultDim(t *testing.T) {
	t.Parallel()
	d := NewDeterministic(0)
	if d.Dim() != 384 {
		t.Fatalf("dim=%d", d.Dim())
	}
	if d.MaxBatch() != 64 {
		t.Fatalf("batch=%d", d.MaxBatch())
	}
}

func vecEqual(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func l2(v []float32) float64 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	return math.Sqrt(s)
}
