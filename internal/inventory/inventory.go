package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/armorking/sepia/internal/domain"
)

type EmitFunc func(domain.ArtifactRecord) error

type Options struct{ BundleID, HostID string }

var (
	lstatFile  = os.Lstat
	relPath    = filepath.Rel
	openFile   = os.Open
	readPrefix = io.ReadFull
	copyFile   = io.Copy
	closeFile  = func(file *os.File) error { return file.Close() }
	newHash    = func() hash.Hash { return sha256.New() }
)

// Walk emits regular files in lexical path order. Symlinks are inventoried but
// never followed, avoiding traversal outside the evidence root.
func Walk(ctx context.Context, root string, options Options, emit EmitFunc) error {
	var paths []string
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type().IsRegular() || entry.Type()&os.ModeSymlink != 0 {
			paths = append(paths, path)
		}
		return nil
	}); err != nil {
		return err
	}
	sort.Strings(paths)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := lstatFile(path)
		if err != nil {
			return err
		}
		rel, err := relPath(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		record := domain.ArtifactRecord{BundleID: options.BundleID, HostID: options.HostID, Family: "filesystem", OriginalPath: rel, TargetPath: path, Size: info.Size(), Status: "inventoried", VerificationState: "unverified", Metadata: map[string]any{"mode": info.Mode().String(), "modified": info.ModTime().UTC().Format("2006-01-02T15:04:05.999999999Z")}}
		var prefix []byte
		if info.Mode().IsRegular() {
			h := newHash()
			f, err := openFile(path)
			if err != nil {
				return err
			}
			prefix = make([]byte, 4096)
			n, readErr := readPrefix(f, prefix)
			prefix = prefix[:n]
			if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
				closeFile(f)
				return readErr
			}
			if _, err := h.Write(prefix); err != nil {
				closeFile(f)
				return err
			}
			_, copyErr := copyFile(h, f)
			closeErr := closeFile(f)
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			record.SHA256 = hex.EncodeToString(h.Sum(nil))
			record.VerificationState = "hashed"
		}
		record.ArtifactID = stableArtifactID(options.HostID, rel, record.SHA256)
		record.ParserCandidates = Route(rel, prefix)
		if err := emit(record); err != nil {
			return err
		}
	}
	return nil
}

func stableArtifactID(host, path, digest string) string {
	s := sha256.Sum256([]byte(host + "\x00" + path + "\x00" + digest))
	return hex.EncodeToString(s[:])
}

// routeContext bundles the normalized inputs used by every route rule.
type routeContext struct {
	path    string
	base    string
	prefix  []byte
	prefix8 string
}

// routeRule is a single declarative entry in the parser-routing table. The
// first rule whose match returns true wins, mirroring the previous switch.
type routeRule struct {
	parser string
	match  func(routeContext) bool
}

var routeRules = []routeRule{
	{parser: "windows-evtx", match: func(c routeContext) bool { return len(c.prefix) >= 8 && c.prefix8 == "ElfFile\x00" }},
	{parser: "windows-prefetch", match: func(c routeContext) bool { return len(c.prefix) >= 8 && string(c.prefix[4:8]) == "SCCA" }},
	{parser: "windows-evtx", match: func(c routeContext) bool { return strings.HasSuffix(c.path, ".evtx") }},
	{parser: "windows-prefetch", match: func(c routeContext) bool { return strings.HasSuffix(c.path, ".pf") }},
	{parser: "windows-registry-reg", match: matchesRegistry},
	{parser: "windows-powershell-history", match: func(c routeContext) bool {
		return strings.Contains(c.path, "consolehost_history") || (strings.Contains(c.path, "powershell") && strings.Contains(c.path, "history"))
	}},
	{parser: "windows-powershell-log", match: func(c routeContext) bool {
		return strings.Contains(c.path, "powershell") && (strings.HasSuffix(c.path, ".log") || strings.HasSuffix(c.path, ".txt") || strings.HasSuffix(c.path, ".jsonl"))
	}},
	{parser: "windows-amcache-text", match: func(c routeContext) bool {
		return strings.Contains(c.base, "amcache") && (strings.HasSuffix(c.path, ".csv") || strings.HasSuffix(c.path, ".txt"))
	}},
	{parser: "windows-shimcache-text", match: func(c routeContext) bool {
		return (strings.Contains(c.base, "shimcache") || strings.Contains(c.base, "appcompatcache")) && (strings.HasSuffix(c.path, ".csv") || strings.HasSuffix(c.path, ".txt"))
	}},
	{parser: "windows-mft-csv", match: func(c routeContext) bool {
		return (strings.Contains(c.base, "mft") || strings.Contains(c.base, "bodyfile")) && strings.HasSuffix(c.path, ".csv")
	}},
	{parser: "windows-browser-history", match: func(c routeContext) bool {
		return (strings.Contains(c.path, "browser") || strings.Contains(c.path, "history") || strings.Contains(c.path, "chrome") || strings.Contains(c.path, "edge") || strings.Contains(c.path, "firefox")) && (strings.HasSuffix(c.path, ".csv") || strings.HasSuffix(c.path, ".json") || strings.HasSuffix(c.path, ".jsonl"))
	}},
	{parser: "linux-pacman", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, "/var/log/pacman.log") || strings.HasSuffix(c.path, "pacman.log")
	}},
	{parser: "linux-wtmp", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, "/wtmp") || strings.HasSuffix(c.path, "wtmp")
	}},
	{parser: "linux-btmp", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, "/btmp") || strings.HasSuffix(c.path, "btmp")
	}},
	{parser: "linux-journald", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, ".journal") || strings.HasSuffix(c.path, ".journal~") || string(c.prefix) == "LPKSHHRH"
	}},
	{parser: "linux-systemd-unit", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, ".service") || strings.HasSuffix(c.path, ".timer") || strings.HasSuffix(c.path, ".socket")
	}},
	{parser: "linux-passwd", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, "/etc/passwd") || strings.HasSuffix(c.path, "etc/passwd")
	}},
	{parser: "linux-group", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, "/etc/group") || strings.HasSuffix(c.path, "etc/group")
	}},
	{parser: "linux-shell-history", match: func(c routeContext) bool { return strings.Contains(c.path, "history") }},
	{parser: "linux-auth-text", match: func(c routeContext) bool {
		return strings.HasSuffix(c.path, "/auth.log") || strings.HasSuffix(c.path, "/secure") || c.path == "auth.log" || c.path == "secure"
	}},
	{parser: "linux-syslog", match: func(c routeContext) bool {
		return strings.Contains(c.path, "/var/log/") || strings.HasSuffix(c.path, ".log")
	}},
}

func matchesRegistry(c routeContext) bool {
	return strings.HasSuffix(c.path, ".reg") ||
		strings.HasPrefix(string(c.prefix), "Windows Registry Editor") ||
		strings.HasPrefix(string(c.prefix), "REGEDIT4") ||
		hasUTF16LEPrefix(c.prefix, "Windows Registry Editor")
}

// Route returns candidates only; parsers still validate their input.
func Route(path string, prefix []byte) []string {
	p := strings.ToLower(filepath.ToSlash(path))
	ctx := routeContext{
		path:   p,
		base:   strings.ToLower(filepath.Base(p)),
		prefix: prefix,
	}
	if len(prefix) >= 8 {
		ctx.prefix8 = string(prefix[:8])
	}
	for _, rule := range routeRules {
		if rule.match(ctx) {
			return []string{rule.parser}
		}
	}
	return nil
}

func hasUTF16LEPrefix(data []byte, text string) bool {
	if len(data) < 2+len(text)*2 || data[0] != 0xff || data[1] != 0xfe {
		return false
	}
	for i := range len(text) {
		if data[2+i*2] != text[i] || data[3+i*2] != 0 {
			return false
		}
	}
	return true
}
