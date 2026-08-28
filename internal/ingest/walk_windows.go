//go:build windows

package ingest

import (
	"path/filepath"
	"strings"
)

func walkStart(root string) string {
	native := filepath.FromSlash(normPath(root))
	abs, err := filepath.Abs(native)
	if err != nil {
		abs = native
	}
	abs = strings.ReplaceAll(abs, "/", `\`)
	if strings.HasPrefix(abs, `\\?\`) || strings.HasPrefix(abs, `\\.\`) {
		return abs
	}
	if strings.HasPrefix(abs, `\\`) {
		return `\\?\UNC\` + abs[2:]
	}
	return `\\?\` + abs
}
