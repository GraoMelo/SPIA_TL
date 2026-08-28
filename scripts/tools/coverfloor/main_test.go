package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAggregateByPackage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "c.out")
	body := "mode: count\n" +
		"github.com/armorking/sepia/internal/a/a.go:1.1,2.2 2 1\n" +
		"github.com/armorking/sepia/internal/b/b.go:1.1,2.2 4 0\n" +
		"github.com/armorking/sepia/internal/c/c.go:1.1,2.2 5 5\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := aggregateByPackage(p)
	if err != nil {
		t.Fatal(err)
	}
	if got["github.com/armorking/sepia/internal/a"] != 1 {
		t.Fatalf("a=%v", got)
	}
	if got["github.com/armorking/sepia/internal/b"] != 0 {
		t.Fatalf("b=%v", got)
	}
	if got["github.com/armorking/sepia/internal/c"] != 1 {
		t.Fatalf("c=%v", got)
	}
}

func TestDedupCoverpkgBlocks(t *testing.T) {
	t.Parallel()
	blocks := []coverBlock{
		{key: "p/f.go:1.1,2.2", stmts: 2, count: 1},
		{key: "p/f.go:1.1,2.2", stmts: 2, count: 4},
		{key: "p/f.go:1.1,2.2", stmts: 2, count: 0},
	}
	got := dedupBlocks(blocks)
	if len(got) != 1 || got[0].count != 4 {
		t.Fatalf("%+v", got)
	}
}

func TestFloorViolationDetected(t *testing.T) {
	t.Parallel()
	measured := map[string]float64{"github.com/armorking/sepia/internal/x": 0.5}
	floor := map[string]float64{"github.com/armorking/sepia/internal/x": 0.7}
	v, r := compareWithFloor(measured, floor, 0.7, nil)
	if len(v) != 1 || len(r) != 0 {
		t.Fatalf("v=%v r=%v", v, r)
	}
}

func TestFloorRaisedOnImprovement(t *testing.T) {
	t.Parallel()
	measured := map[string]float64{"github.com/armorking/sepia/internal/x": 0.9}
	floor := map[string]float64{"github.com/armorking/sepia/internal/x": 0.7}
	v, r := compareWithFloor(measured, floor, 0.7, nil)
	if len(v) != 0 || len(r) != 1 || r[0].To != 0.9 {
		t.Fatalf("v=%v r=%v", v, r)
	}
}

func TestNewPackageUsesDefault(t *testing.T) {
	t.Parallel()
	measured := map[string]float64{"github.com/armorking/sepia/internal/newpkg": 0.8}
	v, r := compareWithFloor(measured, map[string]float64{}, 0.7, nil)
	if len(v) != 0 || len(r) != 1 {
		t.Fatalf("v=%v r=%v", v, r)
	}
}

func TestExcludedPackageIgnored(t *testing.T) {
	t.Parallel()
	measured := map[string]float64{"github.com/armorking/sepia/internal/ui": 0}
	v, r := compareWithFloor(measured, map[string]float64{}, 0.7, []string{"github.com/armorking/sepia/internal/ui"})
	if len(v) != 0 || len(r) != 0 {
		t.Fatalf("v=%v r=%v", v, r)
	}
}
