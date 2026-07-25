package bundle

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/klauspost/compress/zstd"
)

func TestBundleBoundaryFailureSeams(t *testing.T) {
	originalOpen, originalStat, originalRead := bundleOpen, bundleStat, bundleReadFile
	originalMkdir, originalTemp, originalRename, originalZstd := bundleMkdirAll, bundleCreateTemp, bundleRename, bundleZstdReader
	t.Cleanup(func() {
		bundleOpen, bundleStat, bundleReadFile = originalOpen, originalStat, originalRead
		bundleMkdirAll, bundleCreateTemp, bundleRename, bundleZstdReader = originalMkdir, originalTemp, originalRename, originalZstd
	})
	fail := errors.New("injected failure")
	t.Run("stat", func(t *testing.T) {
		bundleStat = func(string) (os.FileInfo, error) { return nil, fail }
		if _, err := Validate(context.Background(), "bundle.tar.zst", testConfig(), Options{}); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleStat = originalStat
	})
	t.Run("archive open", func(t *testing.T) {
		bundleOpen = func(string) (*os.File, error) { return nil, fail }
		if _, err := scanArchive(context.Background(), "bundle.tar.zst", testConfig()); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleOpen = originalOpen
	})
	t.Run("zstd", func(t *testing.T) {
		archive := writeTarZstd(t, nil)
		bundleZstdReader = func(io.Reader, ...zstd.DOption) (*zstd.Decoder, error) { return nil, fail }
		if _, err := scanArchive(context.Background(), archive, testConfig()); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleZstdReader = originalZstd
	})
	t.Run("sidecar read", func(t *testing.T) {
		bundleReadFile = func(string) ([]byte, error) { return nil, fail }
		if _, err := externalExpectedHash("bundle.tar.zst", Options{SidecarPath: "sidecar"}); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleReadFile = originalRead
	})
	t.Run("object directory", func(t *testing.T) {
		bundleMkdirAll = func(string, os.FileMode) error { return fail }
		if _, err := Materialize(context.Background(), "archive", "", "objects", config.Default(), []domain.ArtifactRecord{{TargetPath: "a", SHA256: strings.Repeat("a", 64), Status: "collected"}}); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleMkdirAll = originalMkdir
	})
	t.Run("object temp", func(t *testing.T) {
		bundleCreateTemp = func(string, string) (*os.File, error) { return nil, fail }
		if err := materializeOne(strings.NewReader("x"), 1, filepath.Join(t.TempDir(), "object"), digest([]byte("x"))); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleCreateTemp = originalTemp
	})
	t.Run("object rename", func(t *testing.T) {
		bundleRename = func(string, string) error { return fail }
		if err := materializeOne(strings.NewReader("x"), 1, filepath.Join(t.TempDir(), "object"), digest([]byte("x"))); !errors.Is(err, fail) {
			t.Fatal(err)
		}
		bundleRename = originalRename
	})
}
