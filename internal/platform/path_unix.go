//go:build unix

package platform

import (
	"os"
	"syscall"
)

func LongPath(p string) string {
	return p
}

func SameFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return false
	}
	sa, okA := a.Sys().(*syscall.Stat_t)
	sb, okB := b.Sys().(*syscall.Stat_t)
	if !okA || !okB {
		return os.SameFile(a, b)
	}
	return sa.Dev == sb.Dev && sa.Ino == sb.Ino
}

func OpenShared(path string) (*os.File, error) {
	return os.Open(path)
}

func IsReparse(fi os.FileInfo) bool {
	if fi == nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}

func LoopbackRoute() string {
	return "localhost"
}

func isSharingViolation(error) bool {
	return false
}
