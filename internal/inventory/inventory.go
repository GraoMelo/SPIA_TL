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

// Route returns candidates only; parsers still validate their input.
func Route(path string, prefix []byte) []string {
	p := strings.ToLower(filepath.ToSlash(path))
	base := strings.ToLower(filepath.Base(p))
	var out []string
	switch {
	case len(prefix) >= 8 && string(prefix[:8]) == "ElfFile\x00":
		out = append(out, "windows-evtx")
	case len(prefix) >= 8 && string(prefix[4:8]) == "SCCA":
		out = append(out, "windows-prefetch")
	case strings.HasSuffix(p, ".evtx"):
		out = append(out, "windows-evtx")
	case strings.HasSuffix(p, ".pf"):
		out = append(out, "windows-prefetch")
	case strings.HasSuffix(p, ".reg") || strings.HasPrefix(string(prefix), "Windows Registry Editor") || strings.HasPrefix(string(prefix), "REGEDIT4") || hasUTF16LEPrefix(prefix, "Windows Registry Editor"):
		out = append(out, "windows-registry-reg")
	case strings.Contains(p, "consolehost_history") || (strings.Contains(p, "powershell") && strings.Contains(p, "history")):
		out = append(out, "windows-powershell-history")
	case strings.Contains(p, "powershell") && (strings.HasSuffix(p, ".log") || strings.HasSuffix(p, ".txt") || strings.HasSuffix(p, ".jsonl")):
		out = append(out, "windows-powershell-log")
	case strings.Contains(base, "amcache") && (strings.HasSuffix(p, ".csv") || strings.HasSuffix(p, ".txt")):
		out = append(out, "windows-amcache-text")
	case (strings.Contains(base, "shimcache") || strings.Contains(base, "appcompatcache")) && (strings.HasSuffix(p, ".csv") || strings.HasSuffix(p, ".txt")):
		out = append(out, "windows-shimcache-text")
	case (strings.Contains(base, "mft") || strings.Contains(base, "bodyfile")) && strings.HasSuffix(p, ".csv"):
		out = append(out, "windows-mft-csv")
	case (strings.Contains(p, "browser") || strings.Contains(p, "history") || strings.Contains(p, "chrome") || strings.Contains(p, "edge") || strings.Contains(p, "firefox")) && (strings.HasSuffix(p, ".csv") || strings.HasSuffix(p, ".json") || strings.HasSuffix(p, ".jsonl")):
		out = append(out, "windows-browser-history")
	case strings.HasSuffix(p, "/var/log/pacman.log") || strings.HasSuffix(p, "pacman.log"):
		out = append(out, "linux-pacman")
	case strings.HasSuffix(p, "/wtmp") || strings.HasSuffix(p, "wtmp"):
		out = append(out, "linux-wtmp")
	case strings.HasSuffix(p, "/btmp") || strings.HasSuffix(p, "btmp"):
		out = append(out, "linux-btmp")
	case strings.HasSuffix(p, ".journal") || strings.HasSuffix(p, ".journal~") || string(prefix) == "LPKSHHRH":
		out = append(out, "linux-journald")
	case strings.HasSuffix(p, ".service") || strings.HasSuffix(p, ".timer") || strings.HasSuffix(p, ".socket"):
		out = append(out, "linux-systemd-unit")
	case strings.HasSuffix(p, "/etc/passwd") || strings.HasSuffix(p, "etc/passwd"):
		out = append(out, "linux-passwd")
	case strings.HasSuffix(p, "/etc/group") || strings.HasSuffix(p, "etc/group"):
		out = append(out, "linux-group")
	case strings.Contains(p, "history"):
		out = append(out, "linux-shell-history")
	case strings.HasSuffix(p, "/auth.log") || strings.HasSuffix(p, "/secure") || p == "auth.log" || p == "secure":
		out = append(out, "linux-auth-text")
	case strings.Contains(p, "/var/log/") || strings.HasSuffix(p, ".log"):
		out = append(out, "linux-syslog")
	}
	return out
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
