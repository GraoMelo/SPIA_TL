//go:build windows

package platform

import (
	"errors"
	"os"
	"strings"
	"syscall"
)

const (
	longPathLimit         = 240
	errorSharingViolation = syscall.Errno(32)
)

func LongPath(p string) string {
	if p == "" {
		return ""
	}
	native := strings.ReplaceAll(p, "/", `\`)
	if hasWinLongPrefix(native) {
		return native
	}
	if len(native) <= longPathLimit {
		return native
	}
	if strings.HasPrefix(native, `\\`) {
		return `\\?\UNC\` + native[2:]
	}
	if isDriveAbsWin(native) {
		return `\\?\` + native
	}
	return native
}

func SameFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return false
	}
	return os.SameFile(a, b)
}

func OpenShared(path string) (*os.File, error) {
	native := LongPath(path)
	ptr, err := syscall.UTF16PtrFromString(native)
	if err != nil {
		return nil, err
	}
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	h, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ,
		share,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return nil, wrapOpenErr(path, err)
	}
	return os.NewFile(uintptr(h), path), nil
}

func IsReparse(fi os.FileInfo) bool {
	if fi == nil {
		return false
	}
	if data, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return fi.Mode()&os.ModeSymlink != 0
}

func LoopbackRoute() string {
	return "localhost (windows→wsl2)"
}

func isSharingViolation(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == errorSharingViolation
}

func hasWinLongPrefix(p string) bool {
	return strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`)
}
