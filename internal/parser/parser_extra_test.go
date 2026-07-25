package parser

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParserIDs(t *testing.T) {
	tests := []struct {
		id string
		p  Parser
	}{
		{"linux-syslog", &Syslog{}},
		{"linux-auth-text", &AuthText{}},
		{"linux-shell-history", &ShellHistory{}},
		{"linux-passwd", &AccountFile{}},
		{"linux-pacman", &Pacman{}},
		{"linux-systemd-unit", &SystemdUnit{}},
		{"linux-wtmp", &UTMP{}},
		{"linux-journald", &Journald{}},
		{"windows-evtx", &EVTX{}},
		{"windows-prefetch", &Prefetch{}},
		{"windows-registry-reg", &RegistryExport{}},
		{"windows-powershell-log", &PowerShellLog{}},
		{"windows-powershell-history", &PowerShellHistory{}},
		{"windows-browser-history", &BrowserHistory{}},
		{"windows-mft-csv", &MFTCSV{}},
		{"windows-amcache-text", &AmcacheExport{}},
		{"windows-shimcache-text", &ShimcacheExport{}},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			if got := tt.p.ID(); got != tt.id {
				t.Fatalf("ID() = %q, want %q", got, tt.id)
			}
		})
	}
}

func TestCoverageError(t *testing.T) {
	inner := errors.New("inner err")
	ce := &CoverageError{Format: "evtx", Coverage: "75%", Err: inner}
	msg := ce.Error()
	if !strings.Contains(msg, "evtx") || !strings.Contains(msg, "75%") || !strings.Contains(msg, "inner err") {
		t.Fatalf("Error() = %q, missing fields", msg)
	}
	if !errors.Is(ce, inner) {
		t.Fatal("Unwrap should return inner error")
	}
}

func TestScanLines(t *testing.T) {
	var lines []string
	var lastLine int64
	var lastOff int64
	err := scanLines(context.Background(), strings.NewReader("a\nb\nc\n"), func(line string, number, offset int64) error {
		lines = append(lines, line)
		lastLine = number
		lastOff = offset
		return nil
	})
	if err != nil || len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d, err=%v", len(lines), err)
	}
	if lastLine != 3 {
		t.Fatalf("expected last line number 3, got %d", lastLine)
	}
	if lastOff <= 0 {
		t.Fatal("expected non-zero offset")
	}
}

func TestScanLinesEmptyInput(t *testing.T) {
	err := scanLines(context.Background(), strings.NewReader(""), func(line string, number, offset int64) error {
		t.Fatal("should not be called")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestScanLinesCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := scanLines(ctx, strings.NewReader("data\n"), func(line string, number, offset int64) error {
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestParseSyslog(t *testing.T) {
	p := &Syslog{}
	ctx := context.Background()
	tests := []struct {
		name    string
		input   string
		path    string
		wantErr bool
	}{
		{"valid", "Jul 24 12:00:00 host sshd[123]: Accepted publickey for root from 10.0.0.1\n", "auth.log", false},
		{"empty", "", "syslog", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var count int
			err := p.Parse(ctx, strings.NewReader(tt.input), tt.path, func(e RawEvent) error {
				count++
				return nil
			})
			if tt.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestParseAuthText(t *testing.T) {
	p := &AuthText{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("Jul 24 12:00:00 host sshd[123]: Failed password for root from 10.0.0.1 port 22 ssh2\n"), "auth.log", func(e RawEvent) error {
		count++
		if e.Action != "login" || e.Outcome != "failure" {
			t.Fatalf("unexpected event: %#v", e)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParseShellHistory(t *testing.T) {
	p := &ShellHistory{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("   10  Jul 24 12:00:00  ls -la\n   20  Jul 24 12:01:00  rm -rf /\n"), "bash_history", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParseAccountFilePasswd(t *testing.T) {
	p := &AccountFile{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("root:x:0:0:root:/root:/bin/bash\nnobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin\n"), "/etc/passwd", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 events, got %d", count)
	}
}

func TestParsePacman(t *testing.T) {
	p := &Pacman{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("[2026-07-24T12:00:00+0000] [PACMAN] Running 'pacman -Syu'\n[2026-07-24T12:05:00+0000] [PACMAN] upgraded openssl (3.0.0 -> 3.0.1)\n"), "pacman.log", func(e RawEvent) error {
		count++
		if count == 2 && e.Action != "upgraded" {
			t.Fatalf("expected upgraded action, got %s", e.Action)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 events, got %d", count)
	}
}

func TestParseEVTX(t *testing.T) {
	p := &EVTX{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("garbage non-evtx data"), "test.evtx", func(e RawEvent) error {
		count++
		return nil
	})
	if err == nil {
		t.Fatal("expected error for garbage EVTX data")
	}
	if count != 0 {
		t.Fatalf("expected 0 events, got %d", count)
	}
}

func TestParseEVTXCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := &EVTX{}
	var count int
	err := p.Parse(ctx, strings.NewReader("test"), "test.evtx", func(e RawEvent) error {
		count++
		return nil
	})
	if count != 0 {
		t.Fatalf("expected 0 events with cancelled context, got %d", count)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestParsePrefetch(t *testing.T) {
	p := &Prefetch{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("garbage non-prefetch data"), "test.pf", func(e RawEvent) error {
		count++
		return nil
	})
	if err == nil {
		t.Fatal("expected error for garbage Prefetch data")
	}
	if count != 0 {
		t.Fatalf("expected 0 events, got %d", count)
	}
}

func TestParseRegistryExport(t *testing.T) {
	p := &RegistryExport{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("Windows Registry Editor Version 5.00\n[HKEY_LOCAL_MACHINE\\SOFTWARE\\Test]\n\"Value\"=\"data\"\n"), "test.reg", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParsePowerShellLog(t *testing.T) {
	p := &PowerShellLog{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("{\"TimeCreated\":\"2026-07-24T12:00:00\",\"Message\":\"test\"}\n"), "powershell.log", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParseBrowserHistoryCSV(t *testing.T) {
	p := &BrowserHistory{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("url,title,visits,typed,last_visit_time\nhttps://example.com,Example,5,0,2026-07-24 12:00:00\n"), "chrome_history.csv", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParseBrowserJSON(t *testing.T) {
	p := &BrowserHistory{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("[\n{\"url\":\"https://x.com\",\"title\":\"X\",\"last_visit_time\":\"2026-07-24T12:00:00Z\"}\n]\n"), "firefox_history.json", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event for JSON browser history")
	}
}

func TestParseBrowserJSONLines(t *testing.T) {
	p := &BrowserHistory{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("{\"url\":\"https://y.com\",\"title\":\"Y\",\"last_visit_time\":\"2026-07-24T12:00:00Z\"}\n"), "edge_history.jsonl", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event for NDJSON browser history")
	}
}

func TestParseMFTCSV(t *testing.T) {
	p := &MFTCSV{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("FullPath,Size,Modified,Accessed,Changed,Born\nC:\\Users\\test\\file.txt,100,2026-07-24 12:00:00,2026-07-24 12:00:00,2026-07-24 12:00:00,2026-07-24 12:00:00\n"), "mft.csv", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParseAmcacheExport(t *testing.T) {
	p := &AmcacheExport{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("Name,Architecture,Version,Timestamp,ProgramId\nSomeName,amd64,10.0.0.1,2026-07-24 12:00:00,Programs\n"), "amcache.csv", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParseShimcacheExport(t *testing.T) {
	p := &ShimcacheExport{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("Path,LastModifiedDate,CreatedDate,Description\nSomePath,2026-07-24 12:00:00,2026-07-24 12:00:00,Some Description\n"), "shimcache.csv", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}

func TestParsePowerShellHistory(t *testing.T) {
	p := &PowerShellHistory{}
	ctx := context.Background()
	var count int
	err := p.Parse(ctx, strings.NewReader("2026-07-24T12:00:00: PS C:\\Users> Get-Process\n"), "consolehost_history.txt", func(e RawEvent) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count == 0 {
		t.Fatal("expected at least one event")
	}
}
