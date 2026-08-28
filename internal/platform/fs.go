package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

var ErrLocked = errors.New("platform: file locked")

type WalkFunc func(path string, fi os.FileInfo, err error) error

func TruncateMTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Second)
}

func EncoderfileHealthURL() string {
	if u := os.Getenv("SEPIA_ENCODERFILE_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8080/health"
}

func WalkSorted(root string, fn WalkFunc) error {
	if fn == nil {
		return errors.New("platform: nil walk func")
	}
	fi, err := os.Lstat(LongPath(root))
	if err != nil {
		return fn(root, nil, err)
	}
	return walkSorted(root, fi, nil, fn)
}

func walkSorted(path string, fi os.FileInfo, ancestors []os.FileInfo, fn WalkFunc) error {
	if err := fn(path, fi, nil); err != nil {
		if errors.Is(err, filepath.SkipDir) {
			return nil
		}
		return err
	}
	if !shouldDescend(fi, ancestors) {
		return nil
	}
	entries, err := readSorted(path)
	if err != nil {
		err = fn(path, fi, err)
		if errors.Is(err, filepath.SkipDir) {
			return nil
		}
		return err
	}
	next := appendAncestor(ancestors, fi)
	for _, e := range entries {
		if err := walkChild(path, e, next, fn); err != nil {
			return err
		}
	}
	return nil
}

func shouldDescend(fi os.FileInfo, ancestors []os.FileInfo) bool {
	if fi == nil || !fi.IsDir() || IsReparse(fi) {
		return false
	}
	return !sameAsAncestor(fi, ancestors)
}

func sameAsAncestor(fi os.FileInfo, ancestors []os.FileInfo) bool {
	for _, a := range ancestors {
		if SameFile(fi, a) {
			return true
		}
	}
	return false
}

func readSorted(path string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(LongPath(path))
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	return entries, nil
}

func appendAncestor(ancestors []os.FileInfo, fi os.FileInfo) []os.FileInfo {
	next := make([]os.FileInfo, len(ancestors)+1)
	copy(next, ancestors)
	next[len(ancestors)] = fi
	return next
}

func walkChild(parent string, e os.DirEntry, ancestors []os.FileInfo, fn WalkFunc) error {
	child := filepath.Join(parent, e.Name())
	fi, err := os.Lstat(LongPath(child))
	if err != nil {
		err = fn(child, nil, err)
		if errors.Is(err, filepath.SkipDir) {
			return nil
		}
		return err
	}
	return walkSorted(child, fi, ancestors, fn)
}

func wrapOpenErr(path string, err error) error {
	if err == nil {
		return nil
	}
	if isSharingViolation(err) {
		return fmtLocked(path)
	}
	return err
}

func fmtLocked(path string) error {
	return fmt.Errorf("%w: %s", ErrLocked, path)
}
