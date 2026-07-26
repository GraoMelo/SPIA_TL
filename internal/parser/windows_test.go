package parser

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func parseResult(p Parser, input []byte) ([]RawEvent, error) {
	var events []RawEvent
	err := p.Parse(context.Background(), bytes.NewReader(input), "windows-artifact", func(event RawEvent) error {
		events = append(events, event)
		return nil
	})
	return events, err
}

func TestEVTXHeaderCoverageAndValidation(t *testing.T) {
	header := make([]byte, 4096)
	copy(header, []byte{'E', 'l', 'f', 'F', 'i', 'l', 'e', 0})
	binary.LittleEndian.PutUint32(header[32:36], 128)
	binary.LittleEndian.PutUint16(header[38:40], 3)
	binary.LittleEndian.PutUint16(header[40:42], 4096)
	binary.LittleEndian.PutUint16(header[42:44], 1)
	events, err := parseResult(EVTX{}, header)
	var coverage *CoverageError
	if len(events) != 1 || !errors.As(err, &coverage) || coverage.Coverage != "header_only" {
		t.Fatalf("EVTX result: events=%#v err=%v", events, err)
	}
	if _, err := parseResult(EVTX{}, header[:127]); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("expected truncation error, got %v", err)
	}
	header[0] = 'X'
	if _, err := parseResult(EVTX{}, header); err == nil || !strings.Contains(err.Error(), "invalid signature") {
		t.Fatalf("expected magic error, got %v", err)
	}
}

func TestPrefetchHeaderCoverageAndDeterminism(t *testing.T) {
	header := make([]byte, 84)
	binary.LittleEndian.PutUint32(header[:4], 30)
	copy(header[4:8], "SCCA")
	binary.LittleEndian.PutUint32(header[12:16], 84)
	putUTF16LE(header[16:76], "POWERSHELL.EXE")
	binary.LittleEndian.PutUint32(header[76:80], 0x1234abcd)
	first, err1 := parseResult(Prefetch{}, header)
	second, err2 := parseResult(Prefetch{}, header)
	var coverage *CoverageError
	if !errors.As(err1, &coverage) || !errors.As(err2, &coverage) || !reflect.DeepEqual(first, second) {
		t.Fatalf("non-deterministic Prefetch result: %#v %#v, %v %v", first, second, err1, err2)
	}
	if len(first) != 1 || first[0].Process != "POWERSHELL.EXE" || first[0].Extensions["prefetch_hash"] != "1234ABCD" {
		t.Fatalf("Prefetch metadata: %#v", first)
	}
	header[4] = 'X'
	if _, err := parseResult(Prefetch{}, header); err == nil || !strings.Contains(err.Error(), "invalid signature") {
		t.Fatalf("expected magic error, got %v", err)
	}
}

func TestRegistryUTF16AndTruncation(t *testing.T) {
	input := encodeUTF16LE("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_LOCAL_MACHINE\\Software\\Sepia]\r\n\"Enabled\"=dword:00000001\r\n")
	events, err := parseResult(RegistryExport{}, input)
	if err != nil || len(events) != 2 || events[1].Extensions["value_name"] != "Enabled" {
		t.Fatalf("registry result: %#v, %v", events, err)
	}
	if _, err := parseResult(RegistryExport{}, append(input, 0)); err == nil || !strings.Contains(err.Error(), "truncated UTF-16") {
		t.Fatalf("expected UTF-16 truncation, got %v", err)
	}
	if _, err := parseResult(RegistryExport{}, []byte("not a registry export")); err == nil || !strings.Contains(err.Error(), "invalid header") {
		t.Fatalf("expected registry header error, got %v", err)
	}
}

func TestWindowsTextTimestampsAndCSV(t *testing.T) {
	powerShell := []byte(`{"TimeCreated":"2026-07-24T10:11:12-03:00","ScriptBlockText":"Get-Process","UserId":"alice"}` + "\n")
	events, err := parseResult(PowerShellLog{}, powerShell)
	if err != nil || len(events) != 1 || events[0].Timestamp == nil || events[0].Timestamp.String() != "2026-07-24 13:11:12 +0000 UTC" {
		t.Fatalf("PowerShell timestamp: %#v, %v", events, err)
	}
	browser := []byte("url,title,timestamp\nhttps://example.test,Example,2026-07-24T10:11:12Z\n")
	events, err = parseResult(BrowserHistory{}, browser)
	if err != nil || len(events) != 1 || events[0].Timestamp == nil || events[0].FilePath != "https://example.test" {
		t.Fatalf("browser CSV: %#v, %v", events, err)
	}
	mft := []byte("FullPath,Modified,FileSize\nC:\\\\Windows\\\\a.exe,2026-07-24T10:11:12Z,42\n")
	events, err = parseResult(MFTCSV{}, mft)
	if err != nil || len(events) != 1 || events[0].Timestamp == nil || events[0].Extensions["filesize"] != "42" {
		t.Fatalf("MFT CSV: %#v, %v", events, err)
	}
	if _, err := parseResult(BrowserHistory{}, []byte("url,title\n\"unterminated")); err == nil {
		t.Fatal("expected truncated CSV error")
	}
}

func TestCacheExportsAndPowerShellHistory(t *testing.T) {
	cache := []byte("Path,LastModified,SHA1\nC:\\\\bad.exe,2026-07-24T10:11:12Z,abc\n")
	for _, parser := range []Parser{AmcacheExport{}, ShimcacheExport{}} {
		events, err := parseResult(parser, cache)
		if err != nil || len(events) != 1 || events[0].Timestamp == nil || events[0].Extensions["hash"] != "abc" {
			t.Fatalf("%s: %#v, %v", parser.ID(), events, err)
		}
	}
	events, err := parseResult(PowerShellHistory{}, []byte("Get-ChildItem\n"))
	if err != nil || len(events) != 1 || events[0].CommandLine != "Get-ChildItem" {
		t.Fatalf("PowerShell history: %#v, %v", events, err)
	}
}

func putUTF16LE(dst []byte, value string) {
	words := utf16.Encode([]rune(value))
	for i, word := range words {
		binary.LittleEndian.PutUint16(dst[i*2:i*2+2], word)
	}
}

func encodeUTF16LE(value string) []byte {
	out := []byte{0xff, 0xfe}
	for _, word := range utf16.Encode([]rune(value)) {
		out = binary.LittleEndian.AppendUint16(out, word)
	}
	return out
}
