package parser

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

var errFixture = errors.New("fixture error")

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

type failingByteReader struct{ err error }

func (r failingByteReader) ReadByte() (byte, error) { return 'x', nil }
func (r failingByteReader) UnreadByte() error       { return r.err }

func TestParserHelperErrorsAndTextEdges(t *testing.T) {
	if err := scanLines(context.Background(), failingReader{errFixture}, func(string, int64, int64) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatalf("scan error = %v", err)
	}
	if err := scanLines(context.Background(), strings.NewReader("line\n"), func(string, int64, int64) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatalf("emit error = %v", err)
	}
	for _, test := range []struct{ input, want string }{{"x", ""}, {"2026-01-01T00:00:00Z", "Z"}, {"2026-01-01T00:00:00+01:30", "+01:30"}} {
		if got := zoneIn(test.input); got != test.want {
			t.Errorf("zoneIn(%q) = %q", test.input, got)
		}
	}
	if zoneCompact("bad") != "" || zoneCompact("2026-01-01T00:00:00+0130") != "+0130" {
		t.Fatal("zoneCompact")
	}

	var events []RawEvent
	err := (Syslog{}).Parse(context.Background(), strings.NewReader("2026-01-02T03:04:05.123+02:00 host app: Accepted publickey for me rhost=2001:db8::1\nnot syslog\n"), "a", func(e RawEvent) error { events = append(events, e); return nil })
	if err != nil || len(events) != 2 || events[0].TimestampPrecision != "subsecond" || events[0].SourceIP == "" || events[1].Process != "" {
		t.Fatalf("syslog = %#v, %v", events, err)
	}
	if err := (AccountFile{}).Parse(context.Background(), strings.NewReader("bad:x\n"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("short passwd accepted")
	}
	if err := (AccountFile{Group: true}).Parse(context.Background(), strings.NewReader("bad:x\n"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("short group accepted")
	}
	if got := collect(t, ShellHistory{}, []byte("#not-time\n\ncommand\n")); len(got) != 2 || got[0].Timestamp != nil || got[1].Timestamp != nil {
		t.Fatalf("history = %#v", got)
	}
	if got := collect(t, Pacman{}, []byte("junk\n[bad] [ALPM] removed pkg\n")); len(got) != 1 || got[0].Timestamp != nil || got[0].Action != "removed" {
		t.Fatalf("pacman = %#v", got)
	}
	if got := collect(t, Syslog{}, []byte(" \nJul  2 03:04:05 host app: text\n2026-not-a-time host app: text\n")); len(got) != 2 || got[0].TimestampType != "local_partial" || got[0].Process != "app" || got[1].Timestamp != nil {
		t.Fatalf("syslog edge = %#v", got)
	}
	if err := (Syslog{}).Parse(context.Background(), strings.NewReader("x\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if got := collect(t, AccountFile{}, []byte("# comment\n\nroot:x:0:0:x:/root:/bin/sh\n")); len(got) != 1 {
		t.Fatalf("accounts = %#v", got)
	}
}

func TestUTMPAllOutcomesAndErrors(t *testing.T) {
	record := make([]byte, 384)
	binary.LittleEndian.PutUint16(record, 6)
	if got := collect(t, UTMP{}, record); len(got) != 0 {
		t.Fatal("non-login emitted")
	}
	copy(record[44:76], "alice")
	copy(record[76:332], "example.test")
	got := collect(t, UTMP{Failed: true}, record)
	if len(got) != 1 || got[0].Extensions["remote_host"] != "example.test" {
		t.Fatalf("failed = %#v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (UTMP{}).Parse(ctx, bytes.NewReader(record), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := (UTMP{}).Parse(context.Background(), failingReader{errFixture}, "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	record[0] = 7
	if err := (UTMP{}).Parse(context.Background(), bytes.NewReader(record), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
}

func TestJournaldObjectFixturesAndErrors(t *testing.T) {
	oldDecoder := newZstdDecoder
	newZstdDecoder = func(io.Reader, ...zstd.DOption) (*zstd.Decoder, error) { return nil, errFixture }
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(journalFixture(false, false, []string{"MESSAGE=x"})), "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	newZstdDecoder = oldDecoder
	defer func() { newZstdDecoder = oldDecoder }()
	oldLimit := journaldMaxSize
	journaldMaxSize = 1
	if err := (Journald{}).Parse(context.Background(), strings.NewReader("LPKSHHRH"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("journal size limit accepted")
	}
	journaldMaxSize = oldLimit
	defer func() { journaldMaxSize = oldLimit }()
	if err := (Journald{}).Parse(context.Background(), failingReader{errFixture}, "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	plain := journalFixture(false, false, []string{"MESSAGE=Accepted password for root from 192.0.2.9", "_COMM=sshd", "PRIORITY=3", "_HOSTNAME=host"})
	var events []RawEvent
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(plain), "a", func(e RawEvent) error { events = append(events, e); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Severity != "high" || events[0].User != "root" || events[0].SourceIP != "192.0.2.9" {
		t.Fatalf("journal = %#v", events)
	}
	if events := collect(t, Journald{}, journalFixture(false, false, []string{"MESSAGE=x", "PRIORITY=6"})); events[0].Severity != "low" {
		t.Fatalf("low severity = %#v", events)
	}
	compressed := journalFixture(true, true, []string{"MESSAGE=hello", "SYSLOG_IDENTIFIER=demo", "PRIORITY=4", "_CMDLINE=demo --x", "_UID=42", "_SYSTEMD_UNIT=x.service", "_BOOT_ID=boot"})
	events = nil
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(compressed), "a", func(e RawEvent) error { events = append(events, e); return nil }); err != nil || len(events) != 1 || events[0].Severity != "medium" || events[0].Process != "demo" || events[0].Extensions["_BOOT_ID"] != "boot" {
		t.Fatalf("compressed = %#v, %v", events, err)
	}

	decoder, _ := zstd.NewReader(nil)
	defer decoder.Close()
	for _, test := range []struct {
		file    []byte
		off     uint64
		wantErr bool
	}{
		{make([]byte, 1), 0, false},
		{dataObject(0, []byte("noequals")), 0, false},
		{dataObject(4, []byte{1, 2}), 0, true},
		{dataObject(4, append(make([]byte, 8), []byte("bad")...)), 0, true},
		{dataObject(1, []byte("MESSAGE=x")), 0, false},
	} {
		_, _, _, err := journalData(test.file, test.off, decoder)
		if (err != nil) != test.wantErr {
			t.Fatalf("journalData err = %v", err)
		}
	}
	if journalFieldStart([]byte("bad-field=1")) != -1 || journalFieldStart([]byte("xMESSAGE=v")) != 1 || align8(9) != 16 {
		t.Fatal("journal helpers")
	}
	if _, _, err := journalEntry(make([]byte, 64), 0, 63, false, decoder, "a"); err == nil {
		t.Fatal("short entry accepted")
	}
	badData := dataObject(0, []byte("MESSAGE=x"))
	binary.LittleEndian.PutUint64(badData[8:16], uint64(len(badData)+1))
	if _, _, _, err := journalData(badData, 0, decoder); err == nil {
		t.Fatal("bad data accepted")
	}
	mismatch := journalFixture(false, true, []string{"MESSAGE=x"})
	entrySize := int(binary.LittleEndian.Uint64(mismatch[216:224]))
	binary.LittleEndian.PutUint64(mismatch[208+entrySize+64:208+entrySize+72], 2)
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(mismatch), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("mismatched compressed journal accepted")
	}
	noMessage := journalFixture(false, false, []string{"_COMM=demo"})
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(noMessage), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("journal without message accepted")
	}
	partial := append(journalFixture(false, false, []string{"MESSAGE=x"}), make([]byte, 64)...)
	offset := len(partial) - 64
	partial[offset] = 3
	binary.LittleEndian.PutUint64(partial[offset+8:offset+16], 64)
	binary.LittleEndian.PutUint64(partial[96:104], uint64(len(partial)-208))
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(partial), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("partial journal accepted")
	}
	emptyJournal := make([]byte, 208)
	copy(emptyJournal, "LPKSHHRH")
	binary.LittleEndian.PutUint64(emptyJournal[88:96], 208)
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(emptyJournal), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("empty journal accepted")
	}
	zeroObject := make([]byte, 224)
	copy(zeroObject, "LPKSHHRH")
	binary.LittleEndian.PutUint64(zeroObject[88:96], 208)
	binary.LittleEndian.PutUint64(zeroObject[96:104], 16)
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(zeroObject), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("zero object accepted")
	}
	for _, input := range [][]byte{append([]byte("LPKSHHRH"), make([]byte, 200)...), journalBrokenHeader(), journalBrokenObject()} {
		if err := (Journald{}).Parse(context.Background(), bytes.NewReader(input), "a", func(RawEvent) error { return nil }); err == nil {
			t.Fatal("invalid journal accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (Journald{}).Parse(ctx, bytes.NewReader(plain), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := (Journald{}).Parse(context.Background(), bytes.NewReader(plain), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	if err := (Journald{}).Parse(ctx, bytes.NewReader(plain), "a", func(RawEvent) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func dataObject(flags byte, payload []byte) []byte {
	b := make([]byte, 64+len(payload))
	b[0], b[1] = 1, flags
	binary.LittleEndian.PutUint64(b[8:16], uint64(len(b)))
	copy(b[64:], payload)
	return b
}

func journalFixture(compact, compressed bool, values []string) []byte {
	entrySize, itemSize := 64+len(values)*16, 16
	if compact {
		entrySize, itemSize = 64+len(values)*8, 8
	}
	entrySize = int(align8(uint64(entrySize)))
	objects := make([][]byte, len(values))
	for i, value := range values {
		payload := []byte(value)
		flags := byte(0)
		if compressed && i == 0 {
			encoder, _ := zstd.NewWriter(nil)
			packed := encoder.EncodeAll(payload, nil)
			encoder.Close()
			payload = append(binary.LittleEndian.AppendUint64(nil, uint64(len(value))), packed...)
			flags = 4
		}
		objects[i] = dataObject(flags, payload)
	}
	total := 208 + entrySize
	for _, object := range objects {
		total += int(align8(uint64(len(object))))
	}
	file := make([]byte, total)
	copy(file, "LPKSHHRH")
	if compact {
		binary.LittleEndian.PutUint32(file[12:16], 0x10)
	}
	binary.LittleEndian.PutUint64(file[88:96], 208)
	binary.LittleEndian.PutUint64(file[96:104], uint64(total-208))
	off := 208
	file[off] = 3
	binary.LittleEndian.PutUint64(file[off+8:off+16], uint64(entrySize))
	binary.LittleEndian.PutUint64(file[off+24:off+32], 1_700_000_000_123_456)
	dataOff := off + entrySize
	for i, object := range objects {
		if compact {
			binary.LittleEndian.PutUint32(file[off+64+i*itemSize:], uint32(dataOff))
		} else {
			binary.LittleEndian.PutUint64(file[off+64+i*itemSize:], uint64(dataOff))
		}
		copy(file[dataOff:], object)
		dataOff += int(align8(uint64(len(object))))
	}
	return file
}

func journalBrokenHeader() []byte {
	b := make([]byte, 208)
	copy(b, "LPKSHHRH")
	binary.LittleEndian.PutUint64(b[88:96], 207)
	return b
}
func journalBrokenObject() []byte {
	b := make([]byte, 224)
	copy(b, "LPKSHHRH")
	binary.LittleEndian.PutUint64(b[88:96], 208)
	binary.LittleEndian.PutUint64(b[96:104], 16)
	b[208] = 2
	binary.LittleEndian.PutUint64(b[216:224], 15)
	return b
}

func TestWindowsHelperAndErrorPaths(t *testing.T) {
	oldRegistryLimit := registryExportMaxSize
	registryExportMaxSize = 1
	if err := (RegistryExport{}).Parse(context.Background(), strings.NewReader("REGEDIT4"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("registry size limit accepted")
	}
	registryExportMaxSize = oldRegistryLimit
	defer func() { registryExportMaxSize = oldRegistryLimit }()
	if _, err := firstNonSpace(failingByteReader{errFixture}); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if decodeUTF16LE([]byte{'A', 0, ' ', 0, 0}) != "A" {
		t.Fatal("utf16")
	}
	if text, err := decodeRegistryText(append([]byte{0xfe, 0xff}, 0, 'A')); err != nil || text != "A" {
		t.Fatalf("utf16be = %q, %v", text, err)
	}
	if text, err := decodeRegistryText([]byte("\xef\xbb\xbfREGEDIT4")); err != nil || text != "REGEDIT4" {
		t.Fatal("bom")
	}
	if err := (PowerShellLog{}).Parse(context.Background(), strings.NewReader("{bad}\n"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad JSON accepted")
	}
	if err := (PowerShellLog{}).Parse(context.Background(), strings.NewReader("not-a-time command\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := (WindowsCacheExport{Kind: "other"}).Parse(context.Background(), strings.NewReader(""), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("kind accepted")
	}
	if err := (RegistryExport{}).Parse(context.Background(), strings.NewReader("REGEDIT4\n[HKEY\\X]\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	registry := "REGEDIT4\n[-HKEY\\Gone]\noutside\n[HKEY\\X]\n@=-\n"
	if got, err := parseResult(RegistryExport{}, []byte(registry)); err != nil || len(got) != 3 || got[0].Action != "delete_key" || got[2].Action != "delete_value" || got[2].Extensions["value_name"] != "(Default)" {
		t.Fatalf("registry edges = %#v, %v", got, err)
	}
	if err := (RegistryExport{}).Parse(context.Background(), failingReader{errFixture}, "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := (RegistryExport{}).Parse(context.Background(), strings.NewReader("REGEDIT4\noutside\n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := collect(t, PowerShellLog{}, []byte("\n2026-01-01T00:00:00Z command\n{\"Payload\":\"x\"}\n")); len(got) != 2 || got[0].Timestamp == nil || got[1].Description != "x" {
		t.Fatalf("powershell edges = %#v", got)
	}
	if got := collect(t, PowerShellLog{}, []byte("{}\n")); len(got) != 1 || got[0].Description != "{}" {
		t.Fatalf("empty powershell message = %#v", got)
	}
	for _, p := range []Parser{BrowserHistory{}, MFTCSV{}, WindowsCacheExport{Kind: "amcache"}} {
		if err := p.Parse(context.Background(), strings.NewReader("a\n\"bad"), "a", func(RawEvent) error { return nil }); err == nil {
			t.Fatalf("%s bad csv accepted", p.ID())
		}
	}
	if err := (BrowserHistory{}).Parse(context.Background(), strings.NewReader("[{"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad JSON accepted")
	}
	if err := (BrowserHistory{}).Parse(context.Background(), strings.NewReader("{\"url\":\"x\"}\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := (BrowserHistory{}).Parse(context.Background(), strings.NewReader("\n\t"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := (BrowserHistory{}).Parse(context.Background(), failingReader{errFixture}, "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := parseBrowserCSV(context.Background(), strings.NewReader(""), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := parseBrowserCSV(context.Background(), strings.NewReader("url\n\n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := parseBrowserCSV(context.Background(), strings.NewReader("\"bad"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad CSV header accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := parseBrowserCSV(ctx, strings.NewReader("url\nx\n"), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := parseBrowserCSV(context.Background(), strings.NewReader("url\nx\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := parseBrowserJSON(context.Background(), strings.NewReader(""), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("empty JSON accepted")
	}
	if err := parseBrowserJSON(context.Background(), strings.NewReader("[x"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad JSON opening token accepted")
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if err := parseBrowserJSON(ctx, strings.NewReader("[{\"url\":\"x\"}]"), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := parseBrowserJSON(context.Background(), strings.NewReader("[{\"url\":\"x\"}]"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := parseBrowserJSON(context.Background(), strings.NewReader("{bad"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad JSONL accepted")
	}
	if err := emitBrowser(map[string]any{}, "a", 1, func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := emitBrowser(map[string]any{"url": "x"}, "a", 1, func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	for _, p := range []Parser{PowerShellHistory{}, MFTCSV{}, WindowsCacheExport{Kind: "shimcache"}} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := p.Parse(ctx, strings.NewReader("Path\nx\n"), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s cancellation: %v", p.ID(), err)
		}
	}
	if err := (MFTCSV{}).Parse(context.Background(), strings.NewReader("FullPath\n\n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := (MFTCSV{}).Parse(context.Background(), strings.NewReader(""), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := (MFTCSV{}).Parse(context.Background(), strings.NewReader("\"bad"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad MFT header accepted")
	}
	if err := (MFTCSV{}).Parse(context.Background(), strings.NewReader("Other\nx\n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := (WindowsCacheExport{Kind: "amcache"}).Parse(context.Background(), strings.NewReader("Path\n\n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := (WindowsCacheExport{Kind: "amcache"}).Parse(context.Background(), strings.NewReader(""), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := (WindowsCacheExport{Kind: "amcache"}).Parse(context.Background(), strings.NewReader("\"bad"), "a", func(RawEvent) error { return nil }); err == nil {
		t.Fatal("bad cache header accepted")
	}
	if err := (WindowsCacheExport{Kind: "amcache"}).Parse(context.Background(), strings.NewReader("Other\nx\n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if delimitedReader(strings.NewReader("a\tb\nx\ty\n")).Comma != '\t' {
		t.Fatal("tab delimiter not selected")
	}
	e := RawEvent{}
	setParsedTimestamp(&e, "2026-01-01T00:00:00.123Z")
	if e.TimestampPrecision != "subsecond" {
		t.Fatal("timestamp precision")
	}
	if err := (PowerShellHistory{}).Parse(context.Background(), strings.NewReader("x\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if err := (PowerShellHistory{}).Parse(context.Background(), strings.NewReader(" \n"), "a", func(RawEvent) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Parser{MFTCSV{}, WindowsCacheExport{Kind: "amcache"}} {
		if err := p.Parse(context.Background(), strings.NewReader("Path\nx\n"), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
			t.Fatalf("%s emit: %v", p.ID(), err)
		}
	}
	if bytesIndexByte([]byte("abc"), 'z') != -1 || bytesIndexByte([]byte("abc"), 'b') != 1 {
		t.Fatal("index")
	}
	if firstAny(map[string]any{"a": "", "b": json.Number("2"), "c": float64(3), "d": true}, "a", "b") != "2" || firstAny(map[string]any{"c": float64(3)}, "c") != "3" || firstAny(map[string]any{"d": true}, "d") != "true" {
		t.Fatal("firstAny")
	}
}

func TestBinaryHeaderErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (EVTX{}).Parse(ctx, bytes.NewReader(nil), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := (EVTX{}).Parse(context.Background(), failingReader{errFixture}, "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	if _, err := parseResult(EVTX{}, make([]byte, 4096)); err == nil {
		t.Fatal("EVTX signature")
	}
	evtx := make([]byte, 4096)
	copy(evtx, "ElfFile\x00")
	binary.LittleEndian.PutUint32(evtx[32:36], 1)
	if _, err := parseResult(EVTX{}, evtx); err == nil {
		t.Fatal("EVTX header")
	}
	binary.LittleEndian.PutUint32(evtx[32:36], 128)
	binary.LittleEndian.PutUint16(evtx[38:40], 3)
	binary.LittleEndian.PutUint16(evtx[40:42], 4096)
	binary.LittleEndian.PutUint64(evtx[8:16], 2)
	binary.LittleEndian.PutUint64(evtx[16:24], 1)
	if _, err := parseResult(EVTX{}, evtx); err == nil {
		t.Fatal("EVTX range")
	}
	binary.LittleEndian.PutUint64(evtx[16:24], 2)
	if err := (EVTX{}).Parse(context.Background(), bytes.NewReader(evtx), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	prefetch := make([]byte, 84)
	copy(prefetch[4:8], "SCCA")
	if _, err := parseResult(Prefetch{}, prefetch); err == nil {
		t.Fatal("version")
	}
	binary.LittleEndian.PutUint32(prefetch, 30)
	binary.LittleEndian.PutUint32(prefetch[12:16], 83)
	if _, err := parseResult(Prefetch{}, prefetch); err == nil {
		t.Fatal("size")
	}
	binary.LittleEndian.PutUint32(prefetch[12:16], 84)
	if _, err := parseResult(Prefetch{}, prefetch); err == nil {
		t.Fatal("name")
	}
	if err := (Prefetch{}).Parse(context.Background(), failingReader{errFixture}, "a", func(RawEvent) error { return nil }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if err := (Prefetch{}).Parse(ctx, bytes.NewReader(nil), "a", func(RawEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	valid := make([]byte, 84)
	binary.LittleEndian.PutUint32(valid, 30)
	copy(valid[4:8], "SCCA")
	binary.LittleEndian.PutUint32(valid[12:16], 84)
	putUTF16LE(valid[16:76], "A")
	if err := (Prefetch{}).Parse(context.Background(), bytes.NewReader(valid), "a", func(RawEvent) error { return errFixture }); !errors.Is(err, errFixture) {
		t.Fatal(err)
	}
}

var _ io.Reader = failingReader{}
