package inventory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestRouteAllCases(t *testing.T) {
	tests := []struct {
		path   string
		prefix []byte
		want   []string
	}{
		{"/var/log/pacman.log", nil, []string{"linux-pacman"}},
		{"pacman.log", nil, []string{"linux-pacman"}},
		{"/var/log/wtmp", nil, []string{"linux-wtmp"}},
		{"wtmp", nil, []string{"linux-wtmp"}},
		{"/var/log/btmp", nil, []string{"linux-btmp"}},
		{"btmp", nil, []string{"linux-btmp"}},
		{"/var/log/syslog", nil, []string{"linux-syslog"}},
		{"system.log", nil, []string{"linux-syslog"}},
		{"/var/log/auth.log", nil, []string{"linux-auth-text"}},
		{"/etc/passwd", nil, []string{"linux-passwd"}},
		{"etc/passwd", nil, []string{"linux-passwd"}},
		{"/etc/group", nil, []string{"linux-group"}},
		{"etc/group", nil, []string{"linux-group"}},
		{".bash_history", nil, []string{"linux-shell-history"}},
		{"/run/systemd/journal/some.journal", nil, []string{"linux-journald"}},
		{"some.journal~", nil, []string{"linux-journald"}},
		{"", []byte("LPKSHHRH"), []string{"linux-journald"}},
		{"/etc/systemd/sshd.service", nil, []string{"linux-systemd-unit"}},
		{"/etc/systemd/sshd.timer", nil, []string{"linux-systemd-unit"}},
		{"/etc/systemd/sshd.socket", nil, []string{"linux-systemd-unit"}},
		{"reg.bin", nil, nil},
		{"/users/alice/NTUSER.DAT", nil, nil},
	}
	for _, test := range tests {
		got := Route(test.path, test.prefix)
		if len(got) != len(test.want) {
			t.Errorf("Route(%q) = %v, want %v", test.path, got, test.want)
			continue
		}
		for i := range got {
			if got[i] != test.want[i] {
				t.Errorf("Route(%q)[%d] = %q, want %q", test.path, i, got[i], test.want[i])
			}
		}
	}
}

func TestRouteWithUTF16LERegistryPrefix(t *testing.T) {
	const registryText = "Windows Registry Editor"
	prefix := make([]byte, 2+len(registryText)*2)
	prefix[0], prefix[1] = 0xff, 0xfe
	for i, ch := range registryText {
		prefix[2+i*2] = byte(ch)
		prefix[3+i*2] = 0
	}
	got := Route("test.bin", prefix)
	if len(got) != 1 || got[0] != "windows-registry-reg" {
		t.Fatalf("Route with UTF-16LE Registry prefix: got %v, want [windows-registry-reg]", got)
	}
}

func TestHasUTF16LEPrefixMatch(t *testing.T) {
	data := []byte{0xff, 0xfe, 'H', 0, 'e', 0, 'l', 0, 'l', 0, 'o', 0}
	if !hasUTF16LEPrefix(data, "Hello") {
		t.Fatal("should match UTF-16LE prefix")
	}
	if hasUTF16LEPrefix(data, "World") {
		t.Fatal("should not match different prefix")
	}
	if hasUTF16LEPrefix(nil, "Hello") {
		t.Fatal("nil should not match")
	}
	if hasUTF16LEPrefix([]byte{0, 0}, "A") {
		t.Fatal("wrong BOM should not match")
	}
}

func TestWalkContextCancel(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "test.txt"), []byte("data"), 0600)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var count int
	err := Walk(ctx, dir, Options{}, func(a domain.ArtifactRecord) error {
		count++
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 artifacts, got %d", count)
	}
}

func TestWalkArtifactDeterminism(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "z.txt"), []byte("data"), 0600)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("data2"), 0600)
	var ids []string
	err := Walk(context.Background(), dir, Options{HostID: "h"}, func(a domain.ArtifactRecord) error {
		ids = append(ids, a.ArtifactID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 {
		t.Fatalf("expected 2 artifacts, got %d", len(ids))
	}
	if ids[0] >= ids[1] || ids[0] == "" || ids[1] == "" {
		t.Fatalf("ids not in order or empty: %v", ids)
	}
}
