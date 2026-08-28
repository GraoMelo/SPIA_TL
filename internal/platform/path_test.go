package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNormPathTable(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{".", "."},
		{"..", ".."},
		{"/", "/"},
		{`\`, "/"},
		{"foo", "foo"},
		{"foo/", "foo"},
		{`foo\`, "foo"},
		{"foo/bar", "foo/bar"},
		{`foo\bar`, "foo/bar"},
		{"foo/bar/", "foo/bar"},
		{`foo\bar\`, "foo/bar"},
		{`foo/bar\baz`, "foo/bar/baz"},
		{"foo//bar", "foo/bar"},
		{`C:\`, "C:/"},
		{"C:/", "C:/"},
		{`C:\foo`, "C:/foo"},
		{`C:\foo\`, "C:/foo"},
		{"C:/foo/bar", "C:/foo/bar"},
		{`C:\foo\bar\`, "C:/foo/bar"},
		{"C:foo", "C:foo"},
		{`C:foo\bar`, "C:foo/bar"},
		{"C:foo/", "C:foo"},
		{`\\server\share`, "//server/share"},
		{`\\server\share\`, "//server/share"},
		{`\\server\share\dir\file.txt`, "//server/share/dir/file.txt"},
		{`\\?\C:\foo`, "C:/foo"},
		{`\\?\C:\foo\`, "C:/foo"},
		{`\\?\C:\`, "C:/"},
		{`\\?\UNC\server\share`, "//server/share"},
		{`\\?\UNC\server\share\path`, "//server/share/path"},
		{`\\?\UNC\server\share\`, "//server/share"},
		{"/foo/bar/", "/foo/bar"},
		{"//server/share/path/", "//server/share/path"},
		{`\\.\C:\foo`, "C:/foo"},
		{`\\.\UNC\server\share\dir`, "//server/share/dir"},
		{"D:bar/baz", "D:bar/baz"},
		{`C:/foo\bar/`, "C:/foo/bar"},
		{"foo/bar//baz/", "foo/bar/baz"},
		{`\\server\\share\\path`, "//server/share/path"},
		{`\\?\unc\server\share\x`, "//server/share/x"},
		{"c:/", "c:/"},
		{`//`, "//"},
		{"foo/./bar/", "foo/./bar"},
		{`foo\bar\..\`, "foo/bar/.."},
	}
	if len(cases) < 30 {
		t.Fatalf("need >=30 cases, got %d", len(cases))
	}
	for _, tc := range cases {
		got := NormPath(tc.in)
		if got != tc.want {
			t.Errorf("NormPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLongPathWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(`\\?\ long-path prefix is a Windows MAX_PATH contract`)
	}
	short := `C:\short`
	if got := LongPath(short); got != short {
		t.Fatalf("short: got %q", got)
	}
	if got := LongPath("foo/bar"); got != `foo\bar` {
		t.Fatalf("slash convert: got %q", got)
	}
	long := `C:\` + strings.Repeat("a", 260)
	got := LongPath(long)
	if !strings.HasPrefix(got, `\\?\`) {
		t.Fatalf("long drive path missing prefix: %q", got)
	}
	if !strings.HasPrefix(got, `\\?\C:\`) {
		t.Fatalf("long drive prefix: %q", got)
	}
	unc := `\\server\share\` + strings.Repeat("b", 250)
	got = LongPath(unc)
	if !strings.HasPrefix(got, `\\?\UNC\`) {
		t.Fatalf("long UNC missing prefix: %q", got)
	}
	already := `\\?\C:\` + strings.Repeat("c", 250)
	if got := LongPath(already); got != already {
		t.Fatalf("already prefixed: %q", got)
	}
	rel := strings.Repeat("r", 250)
	if got := LongPath(rel); got != rel {
		t.Fatalf("relative long path must not be prefixed: %q", got)
	}
	if got := LongPath(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
	dot := `\\.\C:\` + strings.Repeat("d", 250)
	if got := LongPath(dot); got != dot {
		t.Fatalf("device prefix preserved: %q", got)
	}
}

func TestSameFileHardlink(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Skipf("hardlink not supported on this filesystem: %v", err)
	}
	fa, err := os.Lstat(a)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := os.Lstat(b)
	if err != nil {
		t.Fatal(err)
	}
	if !SameFile(fa, fb) {
		t.Fatal("hardlink pair must be the same file")
	}
	c := filepath.Join(dir, "c")
	if err := os.WriteFile(c, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	fc, err := os.Lstat(c)
	if err != nil {
		t.Fatal(err)
	}
	if SameFile(fa, fc) {
		t.Fatal("distinct files must not match")
	}
	if SameFile(nil, fa) || SameFile(fa, nil) || SameFile(nil, nil) {
		t.Fatal("nil FileInfo must not match")
	}
}

func TestOpenSharedLockedFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("FILE_SHARE_* locked-file open is a Windows contract")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "held.txt")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	f, err := OpenShared(p)
	if err != nil {
		t.Fatalf("OpenShared while held: %v", err)
	}
	defer f.Close()
	buf := make([]byte, 5)
	n, err := f.Read(buf)
	if err != nil || string(buf[:n]) != "hello" {
		t.Fatalf("read %q n=%d err=%v", buf[:n], n, err)
	}
}

func TestReparseNotFollowed(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := makeReparse(link, target); err != nil {
		t.Skipf("cannot create junction/symlink: %v", err)
	}
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if !IsReparse(fi) {
		t.Fatal("expected reparse/symlink")
	}
	var seen []string
	err = WalkSorted(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			t.Fatal(relErr)
		}
		seen = append(seen, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range seen {
		if strings.Contains(s, "secret") && strings.Contains(s, "link") {
			t.Fatalf("followed reparse into %q: %v", s, seen)
		}
	}
}

func TestIngestParityHash(t *testing.T) {
	t.Skip("integration: run scripts/verify-portability.{sh,ps1} after dump-chunks on both OSes")
}

func TestMTimeTruncatedToSecond(t *testing.T) {
	in := time.Date(2024, 6, 15, 12, 30, 45, 123456789, time.FixedZone("x", 3600))
	got := TruncateMTime(in)
	if got.Nanosecond() != 0 {
		t.Fatalf("nanos remain: %v", got)
	}
	want := time.Date(2024, 6, 15, 11, 30, 45, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	tr := TruncateMTime(fi.ModTime())
	if tr.Nanosecond() != 0 {
		t.Fatalf("file mtime nanos: %v", tr)
	}
	if tr.Location() != time.UTC {
		t.Fatalf("mtime must be UTC, got %v", tr.Location())
	}
}

func TestWalkOrderStable(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"z.txt", "a.txt", "m.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b.txt", "a.txt"} {
		if err := os.WriteFile(filepath.Join(sub, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var rels []string
	err := WalkSorted(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".", "a.txt", "m.txt", "sub", "sub/a.txt", "sub/b.txt", "z.txt"}
	if len(rels) != len(want) {
		t.Fatalf("got %v want %v", rels, want)
	}
	for i := range want {
		if rels[i] != want[i] {
			t.Fatalf("index %d: got %v want %v", i, rels, want)
		}
	}
}

func TestEqualPathCaseFlag(t *testing.T) {
	if !EqualPath(`C:\Foo\Bar`, "c:/foo/bar", false) {
		t.Fatal("case-insensitive compare")
	}
	if EqualPath(`C:\Foo\Bar`, "c:/foo/bar", true) {
		t.Fatal("case-sensitive compare must not fold")
	}
	if !EqualPath("a/b", "a/b/", true) {
		t.Fatal("norm before compare")
	}
}

func TestLongPathShortBothOS(t *testing.T) {
	if runtime.GOOS == "windows" {
		if got := LongPath("foo/bar"); got != `foo\bar` {
			t.Fatalf("got %q", got)
		}
		return
	}
	if got := LongPath("foo/bar"); got != "foo/bar" {
		t.Fatalf("unix identity got %q", got)
	}
}

func TestLoopbackAndHealthURL(t *testing.T) {
	route := LoopbackRoute()
	if route == "" {
		t.Fatal("empty loopback route")
	}
	if !strings.Contains(route, "localhost") {
		t.Fatalf("route must report loopback: %q", route)
	}
	t.Setenv("SEPIA_ENCODERFILE_URL", "")
	os.Unsetenv("SEPIA_ENCODERFILE_URL")
	if got := EncoderfileHealthURL(); got != "http://127.0.0.1:8080/health" {
		t.Fatalf("default url %q", got)
	}
	t.Setenv("SEPIA_ENCODERFILE_URL", "http://127.0.0.1:9999/health")
	if got := EncoderfileHealthURL(); got != "http://127.0.0.1:9999/health" {
		t.Fatalf("configured url %q", got)
	}
}

func TestOpenSharedMissing(t *testing.T) {
	_, err := OpenShared(filepath.Join(t.TempDir(), "nope"))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestIsReparseNilAndRegular(t *testing.T) {
	if IsReparse(nil) {
		t.Fatal("nil")
	}
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if IsReparse(fi) {
		t.Fatal("regular file")
	}
}

func TestWalkSortedErrors(t *testing.T) {
	if err := WalkSorted(".", nil); err == nil {
		t.Fatal("nil func")
	}
	err := WalkSorted(filepath.Join(t.TempDir(), "missing"), func(path string, fi os.FileInfo, err error) error {
		return err
	})
	if err == nil {
		t.Fatal("missing root")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	err = WalkSorted(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi != nil && fi.IsDir() && path != root {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	err = WalkSorted(root, func(path string, fi os.FileInfo, err error) error {
		if path != root {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) {
		t.Fatalf("got %v", err)
	}
}

func TestWrapOpenErr(t *testing.T) {
	if wrapOpenErr("p", nil) != nil {
		t.Fatal("nil")
	}
	base := errors.New("boom")
	if !errors.Is(wrapOpenErr("p", base), base) {
		t.Fatal("passthrough")
	}
	if isSharingViolation(base) {
		t.Fatal("non-sharing")
	}
}

func TestSameAsAncestor(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a")
	if err := os.WriteFile(p, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	fa, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if sameAsAncestor(fa, nil) {
		t.Fatal("empty ancestors")
	}
	if !sameAsAncestor(fa, []os.FileInfo{fa}) {
		t.Fatal("self")
	}
	other := filepath.Join(dir, "b")
	if err := os.WriteFile(other, []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	fb, err := os.Lstat(other)
	if err != nil {
		t.Fatal(err)
	}
	if sameAsAncestor(fa, []os.FileInfo{fb}) {
		t.Fatal("other")
	}
}

func TestShouldDescend(t *testing.T) {
	if shouldDescend(nil, nil) {
		t.Fatal("nil")
	}
	dir := t.TempDir()
	fi, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !shouldDescend(fi, nil) {
		t.Fatal("dir")
	}
	p := filepath.Join(dir, "f")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ff, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if shouldDescend(ff, nil) {
		t.Fatal("file")
	}
}

type fakeInfo struct {
	mode os.FileMode
	sys  any
}

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() os.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return f.sys }

func TestIsReparseSymlinkMode(t *testing.T) {
	if !IsReparse(fakeInfo{mode: os.ModeSymlink}) {
		t.Fatal("symlink mode")
	}
}

func TestSameFileFakeSys(t *testing.T) {
	a := fakeInfo{mode: 0}
	b := fakeInfo{mode: 0}
	if SameFile(a, b) {
		t.Fatal("fake infos without identity")
	}
}
