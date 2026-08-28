package main

import (
	"runtime"
	"testing"
)

func TestRamGBEnvAndFallback(t *testing.T) {
	t.Setenv("SEPIA_BENCH_RAM_GB", "32")
	if got := ramGB(); got != 32 {
		t.Fatalf("ramGB() with env 32 = %d", got)
	}
	t.Setenv("SEPIA_BENCH_RAM_GB", "nope")
	if runtime.GOOS != "linux" {
		if got := ramGB(); got != 0 {
			t.Fatalf("ramGB() with invalid env on %s = %d, want 0", runtime.GOOS, got)
		}
	}
	t.Setenv("SEPIA_BENCH_RAM_GB", "")
	if runtime.GOOS != "linux" {
		if got := ramGB(); got != 0 {
			t.Fatalf("ramGB() without env on %s = %d, want 0", runtime.GOOS, got)
		}
	}
}

func TestParseMeminfoRAMGB(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    int
	}{
		{"16 GiB", "MemTotal:       16777216 kB\nMemFree:        1000000 kB\n", 16},
		{"rounded down", "MemTotal:       16778240 kB\n", 16},
		{"missing fields", "MemTotal:\n", 0},
		{"non numeric", "MemTotal: abc kB\n", 0},
		{"no MemTotal line", "MemFree:        1000000 kB\n", 0},
		{"empty", "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseMeminfoRAMGB(tc.content); got != tc.want {
				t.Fatalf("parseMeminfoRAMGB(%q) = %d, want %d", tc.content, got, tc.want)
			}
		})
	}
}
