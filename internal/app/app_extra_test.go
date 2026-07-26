package app

import (
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestYaraCandidate(t *testing.T) {
	tests := []struct {
		name     string
		artifact domain.ArtifactRecord
		want     bool
	}{
		{name: "tmp slash prefix", artifact: domain.ArtifactRecord{OriginalPath: "/tmp/malware"}, want: true},
		{name: "tmp slash infix", artifact: domain.ArtifactRecord{OriginalPath: "/home/user/tmp/evil"}, want: true},
		{name: "var tmp slash", artifact: domain.ArtifactRecord{OriginalPath: "/var/tmp/attack"}, want: true},
		{name: "sh extension", artifact: domain.ArtifactRecord{OriginalPath: "/home/user/script.sh"}, want: true},
		{name: "py extension", artifact: domain.ArtifactRecord{OriginalPath: "exploit.py"}, want: true},
		{name: "pl extension", artifact: domain.ArtifactRecord{OriginalPath: "tool.pl"}, want: true},
		{name: "elf extension", artifact: domain.ArtifactRecord{OriginalPath: "binary.elf"}, want: true},
		{name: "exe extension", artifact: domain.ArtifactRecord{OriginalPath: "installer.exe"}, want: true},
		{name: "exe extension case insensitive", artifact: domain.ArtifactRecord{OriginalPath: "Setup.EXE"}, want: true},
		{name: "tmp case insensitive", artifact: domain.ArtifactRecord{OriginalPath: "/TMP/malware"}, want: true},
		{name: "sh extension mixed case", artifact: domain.ArtifactRecord{OriginalPath: "Script.SH"}, want: true},
		{name: "plain text no match", artifact: domain.ArtifactRecord{OriginalPath: "/home/user/document.txt"}, want: false},
		{name: "tmp without trailing slash", artifact: domain.ArtifactRecord{OriginalPath: "/tmpfoo/file.txt"}, want: false},
		{name: "var tmp without trailing slash", artifact: domain.ArtifactRecord{OriginalPath: "/var/tmpbar"}, want: false},
		{name: "dot in filename not extension", artifact: domain.ArtifactRecord{OriginalPath: "sh.file"}, want: false},
		{name: "double extension not matching", artifact: domain.ArtifactRecord{OriginalPath: "script.sh.bak"}, want: false},
		{name: "empty path", artifact: domain.ArtifactRecord{OriginalPath: ""}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := yaraCandidate(tt.artifact)
			if got != tt.want {
				t.Errorf("yaraCandidate(%+v) = %v, want %v", tt.artifact.OriginalPath, got, tt.want)
			}
		})
	}
}

func TestParserByID(t *testing.T) {
	knownIDs := []string{
		"linux-syslog",
		"linux-auth-text",
		"linux-shell-history",
		"linux-passwd",
		"linux-group",
		"linux-pacman",
		"linux-systemd-unit",
		"linux-wtmp",
		"linux-btmp",
		"linux-journald",
		"windows-evtx",
		"windows-prefetch",
		"windows-registry-reg",
		"windows-powershell-log",
		"windows-powershell-history",
		"windows-browser-history",
		"windows-mft-csv",
		"windows-amcache-text",
		"windows-shimcache-text",
	}
	for _, id := range knownIDs {
		t.Run(id, func(t *testing.T) {
			p := parserByID(id)
			if p == nil {
				t.Fatalf("parserByID(%q) returned nil", id)
			}
			if got := p.ID(); got != id {
				t.Errorf("parserByID(%q).ID() = %q, want %q", id, got, id)
			}
		})
	}
	t.Run("unknown id", func(t *testing.T) {
		if p := parserByID("nonexistent-parser"); p != nil {
			t.Errorf("parserByID(\"nonexistent-parser\") = %v, want nil", p)
		}
	})
}
