package inventory

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestWalkAndRoute(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pacman.log")
	if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	var first []domain.ArtifactRecord
	run := func(out *[]domain.ArtifactRecord) {
		if err := Walk(context.Background(), dir, Options{HostID: "h"}, func(a domain.ArtifactRecord) error { *out = append(*out, a); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	run(&first)
	var second []domain.ArtifactRecord
	run(&second)
	if len(first) != 1 || first[0].ArtifactID != second[0].ArtifactID || first[0].ParserCandidates[0] != "linux-pacman" {
		t.Fatalf("records: %#v", first)
	}
}

func TestWindowsRouteByPathAndMagic(t *testing.T) {
	prefetch := make([]byte, 8)
	binary.LittleEndian.PutUint32(prefetch[:4], 30)
	copy(prefetch[4:], "SCCA")
	tests := []struct {
		path   string
		prefix []byte
		want   string
	}{
		{"Security.evtx", nil, "windows-evtx"},
		{"unknown.bin", []byte{'E', 'l', 'f', 'F', 'i', 'l', 'e', 0}, "windows-evtx"},
		{"unknown.bin", prefetch, "windows-prefetch"},
		{"NTUSER.reg", nil, "windows-registry-reg"},
		{"ConsoleHost_history.txt", nil, "windows-powershell-history"},
		{"PowerShell.jsonl", nil, "windows-powershell-log"},
		{"Amcache.csv", nil, "windows-amcache-text"},
		{"AppCompatCache.csv", nil, "windows-shimcache-text"},
		{"MFT.csv", nil, "windows-mft-csv"},
		{"Chrome_History.json", nil, "windows-browser-history"},
	}
	for _, test := range tests {
		got := Route(test.path, test.prefix)
		if len(got) != 1 || got[0] != test.want {
			t.Errorf("Route(%q) = %v, want %q", test.path, got, test.want)
		}
	}
	if got := Route("unicode.txt", []byte{0xff, 0xfe, 'x', 0}); len(got) != 0 {
		t.Fatalf("generic UTF-16 false positive: %v", got)
	}
}
