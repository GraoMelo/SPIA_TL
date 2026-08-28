//go:build unix

package ingest

import "path/filepath"

func walkStart(root string) string {
	return filepath.FromSlash(normPath(root))
}
