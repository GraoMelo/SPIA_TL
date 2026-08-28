package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path/filepath"

	"github.com/armorking/sepia/internal/platform"
)

const hashBufSize = 1 << 20

func ioPath(p string) string {
	return platform.LongPath(filepath.FromSlash(p))
}

func hashFile(path string) (string, int64, error) {
	f, err := platform.OpenShared(ioPath(path))
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.CopyBuffer(h, f, make([]byte, hashBufSize))
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
