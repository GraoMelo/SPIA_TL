//go:build windows

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenSharedExclusiveLocked(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "excl.txt")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	native := LongPath(p)
	ptr, err := syscall.UTF16PtrFromString(native)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	_, err = OpenShared(p)
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}
}

func TestIsSharingViolationErrno(t *testing.T) {
	if !isSharingViolation(errorSharingViolation) {
		t.Fatal("errno 32")
	}
	if wrapOpenErr("z", errorSharingViolation) == nil {
		t.Fatal("wrap")
	}
	if !errors.Is(wrapOpenErr("z", errorSharingViolation), ErrLocked) {
		t.Fatal("is locked")
	}
}

func TestOpenSharedNULPath(t *testing.T) {
	_, err := OpenShared("bad\x00name")
	if err == nil {
		t.Fatal("NUL in path")
	}
}

func TestIsReparseWin32Attrs(t *testing.T) {
	data := &syscall.Win32FileAttributeData{FileAttributes: syscall.FILE_ATTRIBUTE_REPARSE_POINT}
	if !IsReparse(fakeInfo{sys: data}) {
		t.Fatal("reparse attribute")
	}
	plain := &syscall.Win32FileAttributeData{FileAttributes: syscall.FILE_ATTRIBUTE_NORMAL}
	if IsReparse(fakeInfo{sys: plain}) {
		t.Fatal("normal attribute")
	}
}
