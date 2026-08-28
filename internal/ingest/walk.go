package ingest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/armorking/sepia/internal/platform"
)

func normPath(p string) string {
	return platform.NormPath(p)
}

func collectFiles(ctx context.Context, opts Options) ([]fileEntry, []string, error) {
	var files []fileEntry
	var loops []string
	var acc error
	for _, root := range opts.Roots {
		got, gotLoops, err := walkRoot(ctx, root, opts)
		acc = errors.Join(acc, err)
		files = append(files, got...)
		loops = append(loops, gotLoops...)
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Root != files[j].Root {
			return files[i].Root < files[j].Root
		}
		return files[i].RelPath < files[j].RelPath
	})
	sort.Strings(loops)
	return files, loops, acc
}

type walker struct {
	root     string
	opts     Options
	files    []fileEntry
	loops    []string
	acc      error
	ctx      context.Context
	seenDirs map[string]struct{}
}

func walkRoot(ctx context.Context, root string, opts Options) ([]fileEntry, []string, error) {
	w := walker{root: normPath(root), opts: opts, ctx: ctx, seenDirs: map[string]struct{}{}}
	err := filepath.WalkDir(walkStart(w.root), w.visit)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		w.acc = errors.Join(w.acc, err)
	}
	return w.files, w.loops, w.acc
}

func (w *walker) visit(path string, d fs.DirEntry, err error) error {
	if w.ctx.Err() != nil {
		return w.ctx.Err()
	}
	if err != nil {
		w.acc = errors.Join(w.acc, err)
		if d != nil && d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}
	path = normPath(path)
	if d.IsDir() {
		return w.visitDir(path, d)
	}
	return w.visitFile(path, d)
}

func (w *walker) visitDir(path string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		w.acc = errors.Join(w.acc, err)
		return nil
	}
	if path == w.root {
		w.markDir(path)
		return nil
	}
	if !platform.IsReparse(info) {
		w.markDir(path)
		return nil
	}
	if symlinkLoop(path) || w.pointsAtSeen(path) {
		w.loops = append(w.loops, path)
	}
	return filepath.SkipDir
}

func (w *walker) markDir(path string) {
	w.seenDirs[normPath(path)] = struct{}{}
	resolved, err := filepath.EvalSymlinks(filepath.FromSlash(path))
	if err != nil {
		return
	}
	w.seenDirs[normPath(resolved)] = struct{}{}
}

func (w *walker) pointsAtSeen(path string) bool {
	resolved, err := filepath.EvalSymlinks(filepath.FromSlash(path))
	if err != nil {
		return false
	}
	_, ok := w.seenDirs[normPath(resolved)]
	return ok
}

func (w *walker) visitFile(path string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		w.acc = errors.Join(w.acc, err)
		return nil
	}
	if d.Type()&os.ModeSymlink != 0 || platform.IsReparse(info) {
		if symlinkLoop(path) || w.pointsAtSeen(path) {
			w.loops = append(w.loops, path)
		}
		return nil
	}
	if !d.Type().IsRegular() {
		return nil
	}
	rel, err := relToRoot(w.root, path, w.opts.CaseInsensitivePaths)
	if err != nil {
		w.acc = errors.Join(w.acc, err)
		return nil
	}
	w.files = append(w.files, fileEntry{
		AbsPath: path,
		RelPath: rel,
		Root:    w.root,
		Queue:   RouteQueue(path),
		Size:    info.Size(),
		ModTime: info.ModTime().UTC(),
	})
	return nil
}

func relToRoot(root, path string, caseInsensitive bool) (string, error) {
	nr, np := normPath(root), normPath(path)
	if caseInsensitive {
		nr, np = pathKey(nr, false), pathKey(np, false)
	}
	rel, err := filepath.Rel(filepath.FromSlash(nr), filepath.FromSlash(np))
	if err != nil {
		return "", err
	}
	return normPath(rel), nil
}

func pathKey(p string, caseSensitive bool) string {
	p = normPath(p)
	if caseSensitive {
		return p
	}
	return lowerASCII(p)
}

func lowerASCII(s string) string {
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

func isLink(fi os.FileInfo) bool {
	return fi.Mode()&os.ModeSymlink != 0 || platform.IsReparse(fi)
}

func symlinkLoop(path string) bool {
	start := filepath.FromSlash(path)
	seen := map[string]struct{}{}
	cur := start
	for i := 0; i < 64; i++ {
		n := normPath(filepath.Clean(cur))
		if _, ok := seen[n]; ok {
			return true
		}
		seen[n] = struct{}{}
		target, ok := readLinkTarget(cur)
		if !ok {
			return false
		}
		if isAncestor(target, start) || isAncestor(target, cur) {
			return true
		}
		cur = target
	}
	return true
}

func readLinkTarget(path string) (string, bool) {
	fi, err := os.Lstat(platform.LongPath(path))
	if err != nil || !isLink(fi) {
		return "", false
	}
	target, err := os.Readlink(platform.LongPath(path))
	if err != nil {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target), true
}

func isAncestor(anc, path string) bool {
	ancN := normPath(filepath.Clean(anc))
	cur := normPath(filepath.Clean(path))
	for i := 0; i < 64; i++ {
		parent := normPath(filepath.Dir(filepath.FromSlash(cur)))
		if parent == cur {
			return false
		}
		if platform.EqualPath(parent, ancN, true) {
			return true
		}
		cur = parent
	}
	return false
}
