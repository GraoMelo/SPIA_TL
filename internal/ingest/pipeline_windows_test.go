//go:build windows

package ingest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/modelclient"
	"github.com/armorking/sepia/internal/platform"
)

func TestWindowsLongPath(t *testing.T) {
	_ = modelclient.NewDeterministic(8)
	root := t.TempDir()
	long := root
	for len(long) < 270 {
		long = filepath.Join(long, "dirsegmentxx")
		if err := os.MkdirAll(platform.LongPath(long), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := filepath.Join(long, "note.txt")
	writeFile(t, f, "hello long path\n")
	store := newFakeStore()
	p := testPipe(t, root, store, nil)
	sum, err := p.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Chunks == 0 || len(store.chunkIDs()) == 0 {
		t.Fatalf("chunks=%d store=%d", sum.Chunks, len(store.chunkIDs()))
	}
}
