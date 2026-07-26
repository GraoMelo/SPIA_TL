package parser

import (
	"context"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Syslog struct{}

func (Syslog) ID() string { return "linux-syslog" }

var (
	rfc3339Prefix = regexp.MustCompile(`^(\S+)\s+(\S+)\s+([^:\s]+)(?:\[\d+\])?:\s?(.*)$`)
	legacyPrefix  = regexp.MustCompile(`^([A-Z][a-z]{2}\s+\d{1,2}\s+\d\d:\d\d:\d\d)\s+(\S+)\s+([^:\s]+)(?:\[\d+\])?:\s?(.*)$`)
	remoteIP      = regexp.MustCompile(`(?:from|rhost=)\s*([0-9a-fA-F:.]+)`)
)

func (Syslog) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		if strings.TrimSpace(line) == "" {
			return nil
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: "syslog", EventType: "log", Description: line, Line: number, Offset: offset, ParserID: "linux-syslog", ParserVersion: "1"}
		if m := legacyPrefix.FindStringSubmatch(line); m != nil {
			// A traditional syslog timestamp has no year or timezone, so UTC is unknown.
			e.TimestampOriginal, e.TimestampType, e.TimestampPrecision = m[1], "local_partial", "second"
			e.Process, e.Description = m[3], m[4]
		} else if m := rfc3339Prefix.FindStringSubmatch(line); m != nil {
			if t, err := time.Parse(time.RFC3339Nano, m[1]); err == nil {
				e.Timestamp, e.TimestampOriginal, e.TimezoneOriginal = utc(t), m[1], zoneIn(m[1])
				e.TimestampPrecision = "second"
				if strings.Contains(m[1], ".") {
					e.TimestampPrecision = "subsecond"
				}
			}
			e.Process, e.Description = m[3], m[4]
		}
		classifyAuth(&e)
		return emit(e)
	})
}

// AuthText parses auth.log/secure syntax while retaining the shared syslog
// timestamp handling and authentication classification.
type AuthText struct{}

func (AuthText) ID() string { return "linux-auth-text" }

func (AuthText) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	return Syslog{}.Parse(ctx, r, artifactID, func(e RawEvent) error {
		e.ArtifactType = "auth_log"
		e.ParserID = "linux-auth-text"
		return emit(e)
	})
}

func classifyAuth(e *RawEvent) {
	lower := strings.ToLower(e.Description)
	if strings.Contains(lower, "accepted password") || strings.Contains(lower, "accepted publickey") {
		e.EventType, e.Action, e.Outcome = "authentication", "login", "success"
	} else if strings.Contains(lower, "failed password") || strings.Contains(lower, "authentication failure") {
		e.EventType, e.Action, e.Outcome = "authentication", "login", "failure"
	}
	if i := strings.Index(lower, " for "); i >= 0 {
		fields := strings.Fields(e.Description[i+5:])
		if len(fields) > 0 && fields[0] != "invalid" {
			e.User = fields[0]
		} else if len(fields) > 2 && fields[1] == "user" {
			e.User = fields[2]
		}
	}
	if m := remoteIP.FindStringSubmatch(e.Description); m != nil && net.ParseIP(m[1]) != nil {
		e.SourceIP = m[1]
	}
}

func zoneIn(s string) string {
	if len(s) >= 6 && (s[len(s)-6] == '+' || s[len(s)-6] == '-') {
		return s[len(s)-6:]
	}
	if strings.HasSuffix(s, "Z") {
		return "Z"
	}
	return ""
}

type ShellHistory struct{}

func (ShellHistory) ID() string { return "linux-shell-history" }

func (ShellHistory) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	var pending *time.Time
	var original string
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		if strings.HasPrefix(line, "#") {
			if sec, err := strconv.ParseInt(strings.TrimPrefix(line, "#"), 10, 64); err == nil {
				t := time.Unix(sec, 0).UTC()
				pending, original = &t, line
				return nil
			}
		}
		if strings.TrimSpace(line) == "" {
			return nil
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: "shell_history", EventType: "process", Action: "execute", CommandLine: line, Description: "shell command: " + line, Timestamp: pending, TimestampOriginal: original, TimestampType: "recorded", TimestampPrecision: "second", Line: number, Offset: offset, ParserID: "linux-shell-history", ParserVersion: "1"}
		pending, original = nil, ""
		return emit(e)
	})
}

type AccountFile struct{ Group bool }

func (p AccountFile) ID() string {
	if p.Group {
		return "linux-group"
	}
	return "linux-passwd"
}

func (p AccountFile) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		if line == "" || strings.HasPrefix(line, "#") {
			return nil
		}
		f := strings.Split(line, ":")
		minimum := 7
		kind := "account"
		if p.Group {
			minimum, kind = 4, "group"
		}
		if len(f) < minimum {
			return fmt.Errorf("%s line %d: expected at least %d fields", p.ID(), number, minimum)
		}
		ext := map[string]string{"name": f[0]}
		if p.Group {
			ext["gid"], ext["members"] = f[2], f[3]
		} else {
			ext["uid"], ext["gid"], ext["home"], ext["shell"] = f[2], f[3], f[5], f[6]
		}
		return emit(RawEvent{ArtifactID: artifactID, ArtifactType: p.ID(), EventType: kind, Action: "definition", User: f[0], Description: kind + " definition: " + f[0], Line: number, Offset: offset, ParserID: p.ID(), ParserVersion: "1", Extensions: ext})
	})
}

type Pacman struct{}

func (Pacman) ID() string { return "linux-pacman" }

var pacmanLine = regexp.MustCompile(`^\[([^]]+)\]\s+\[([^]]+)\]\s+(.*)$`)

func (Pacman) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		m := pacmanLine.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: "package_log", EventType: "package", Description: m[3], Process: m[2], TimestampOriginal: m[1], Line: number, Offset: offset, ParserID: "linux-pacman", ParserVersion: "1"}
		if t, err := time.Parse("2006-01-02T15:04:05-0700", m[1]); err == nil {
			e.Timestamp, e.TimezoneOriginal, e.TimestampPrecision = utc(t), zoneCompact(m[1]), "second"
			e.TimestampType = "recorded"
		}
		lower := strings.ToLower(m[3])
		for _, action := range []string{"installed", "upgraded", "removed", "downgraded"} {
			if strings.HasPrefix(lower, action+" ") {
				e.Action = action
				break
			}
		}
		return emit(e)
	})
}

func zoneCompact(s string) string {
	if len(s) >= 5 {
		return s[len(s)-5:]
	}
	return ""
}
