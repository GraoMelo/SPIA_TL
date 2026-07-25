package parser

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func collect(t *testing.T, p Parser, input []byte) []RawEvent {
	t.Helper()
	var out []RawEvent
	if err := p.Parse(context.Background(), bytes.NewReader(input), "artifact", func(e RawEvent) error { out = append(out, e); return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTextParsers(t *testing.T) {
	sys := collect(t, Syslog{}, []byte("Jul 24 10:11:12 host sshd[1]: Accepted password for root from 192.0.2.1 port 22\n"))
	if len(sys) != 1 || sys[0].Timestamp != nil || sys[0].User != "root" || sys[0].SourceIP != "192.0.2.1" {
		t.Fatalf("syslog: %#v", sys)
	}
	auth := collect(t, AuthText{}, []byte("Jul 24 10:11:12 host sshd[1]: Failed password for invalid user bob from 192.0.2.3 port 22\n"))
	if auth[0].User != "bob" || auth[0].Outcome != "failure" || auth[0].ParserID != "linux-auth-text" {
		t.Fatalf("auth: %#v", auth)
	}
	hist := collect(t, ShellHistory{}, []byte("#1700000000\ncurl x -o /tmp/x\n"))
	if len(hist) != 1 || hist[0].Timestamp == nil || hist[0].Action != "execute" {
		t.Fatalf("history: %#v", hist)
	}
	passwd := collect(t, AccountFile{}, []byte("alice:x:1000:1000:Alice:/home/alice:/bin/bash\n"))
	if passwd[0].Extensions["uid"] != "1000" {
		t.Fatalf("passwd: %#v", passwd)
	}
	group := collect(t, AccountFile{Group: true}, []byte("wheel:x:10:alice\n"))
	if group[0].Extensions["members"] != "alice" {
		t.Fatalf("group: %#v", group)
	}
	pac := collect(t, Pacman{}, []byte("[2026-07-24T10:11:12+0000] [ALPM] installed demo (1.0-1)\n"))
	if pac[0].Timestamp == nil || pac[0].Action != "installed" {
		t.Fatalf("pacman: %#v", pac)
	}
	unit := collect(t, SystemdUnit{}, []byte("[Service]\nExecStart=/tmp/demo\n"))
	if unit[0].CommandLine != "/tmp/demo" {
		t.Fatalf("unit: %#v", unit)
	}
}

func TestUTMPAndJournaldCoverage(t *testing.T) {
	record := make([]byte, 384)
	binary.LittleEndian.PutUint16(record[0:2], 7)
	copy(record[8:40], "pts/1")
	copy(record[44:76], "root")
	copy(record[76:332], "192.0.2.2")
	binary.LittleEndian.PutUint32(record[340:344], 1700000000)
	events := collect(t, UTMP{}, record)
	if len(events) != 1 || events[0].User != "root" || events[0].Outcome != "success" {
		t.Fatalf("wtmp: %#v", events)
	}
	err := Journald{}.Parse(context.Background(), strings.NewReader("LPKSHHRHrest"), "a", func(RawEvent) error { return nil })
	var coverage *CoverageError
	if !errors.As(err, &coverage) || coverage.Coverage != "detector_only" {
		t.Fatalf("journald error: %v", err)
	}
}
