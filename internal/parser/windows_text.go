package parser

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type RegistryExport struct{}

var registryExportMaxSize int64 = 64 << 20

func (RegistryExport) ID() string { return "windows-registry-reg" }

func (RegistryExport) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	data, err := io.ReadAll(io.LimitReader(r, registryExportMaxSize+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > registryExportMaxSize {
		return &CoverageError{Format: "registry-reg", Coverage: "size_limit", Err: errors.New("export exceeds 64 MiB")}
	}
	text, err := decodeRegistryText(data)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "Windows Registry Editor") && !strings.HasPrefix(trimmed, "REGEDIT4") {
		return fmt.Errorf("registry-reg: invalid header")
	}
	current := ""
	return scanLines(ctx, strings.NewReader(text), func(line string, number, offset int64) error {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "Windows Registry Editor") || strings.HasPrefix(line, "REGEDIT4") {
			return nil
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			action := "define_key"
			if strings.HasPrefix(current, "-") {
				action, current = "delete_key", strings.TrimPrefix(current, "-")
			}
			return emit(RawEvent{ArtifactID: artifactID, ArtifactType: "registry_export", EventType: "registry", Action: action, FilePath: current, Description: action + ": " + current, Line: number, Offset: offset, ParserID: "windows-registry-reg", ParserVersion: "1"})
		}
		if current == "" {
			return nil
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil
		}
		name = strings.Trim(strings.TrimSpace(name), "\"")
		if name == "@" {
			name = "(Default)"
		}
		action := "set_value"
		if strings.TrimSpace(value) == "-" {
			action = "delete_value"
		}
		ext := map[string]string{"key": current, "value_name": name, "raw_value": value}
		return emit(RawEvent{ArtifactID: artifactID, ArtifactType: "registry_export", EventType: "registry", Action: action, FilePath: current, Description: fmt.Sprintf("%s: %s\\%s", action, current, name), Line: number, Offset: offset, ParserID: "windows-registry-reg", ParserVersion: "1", Extensions: ext})
	})
}

func decodeRegistryText(data []byte) (string, error) {
	if len(data) >= 2 && ((data[0] == 0xff && data[1] == 0xfe) || (data[0] == 0xfe && data[1] == 0xff)) {
		little := data[0] == 0xff
		data = data[2:]
		if len(data)%2 != 0 {
			return "", fmt.Errorf("registry-reg: truncated UTF-16 code unit")
		}
		words := make([]uint16, len(data)/2)
		for i := range words {
			if little {
				words[i] = uint16(data[i*2]) | uint16(data[i*2+1])<<8
			} else {
				words[i] = uint16(data[i*2])<<8 | uint16(data[i*2+1])
			}
		}
		return string(utf16.Decode(words)), nil
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

type PowerShellLog struct{}

func (PowerShellLog) ID() string { return "windows-powershell-log" }

func (PowerShellLog) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		line = strings.TrimSpace(line)
		if line == "" {
			return nil
		}
		fields := map[string]any{}
		message := line
		if strings.HasPrefix(line, "{") {
			if err := json.Unmarshal([]byte(line), &fields); err != nil {
				return fmt.Errorf("powershell JSONL line %d: %w", number, err)
			}
			message = firstAny(fields, "Message", "message", "Payload", "ScriptBlockText", "CommandLine")
			if message == "" {
				message = line
			}
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: "powershell_log", EventType: "process", Action: "execute", Description: message, CommandLine: firstAny(fields, "CommandLine", "ScriptBlockText", "Payload"), User: firstAny(fields, "UserId", "User", "user"), Process: "powershell", Line: number, Offset: offset, ParserID: "windows-powershell-log", ParserVersion: "1"}
		stamp := firstAny(fields, "TimeCreated", "Timestamp", "timestamp", "@timestamp")
		if stamp == "" {
			if candidate, _, ok := strings.Cut(line, " "); ok {
				stamp = candidate
			}
		}
		setParsedTimestamp(&e, stamp)
		return emit(e)
	})
}

type PowerShellHistory struct{}

func (PowerShellHistory) ID() string { return "windows-powershell-history" }

func (PowerShellHistory) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		if strings.TrimSpace(line) == "" {
			return nil
		}
		return emit(RawEvent{ArtifactID: artifactID, ArtifactType: "powershell_history", EventType: "process", Action: "execute", Process: "powershell", CommandLine: line, Description: "PowerShell history command: " + line, Line: number, Offset: offset, ParserID: "windows-powershell-history", ParserVersion: "1"})
	})
}

type BrowserHistory struct{}

func (BrowserHistory) ID() string { return "windows-browser-history" }

func (BrowserHistory) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	br := bufio.NewReader(r)
	first, err := firstNonSpace(br)
	if err != nil && err != io.EOF {
		return err
	}
	if err == io.EOF {
		return nil
	}
	if first == '[' || first == '{' {
		return parseBrowserJSON(ctx, br, artifactID, emit)
	}
	return parseBrowserCSV(ctx, br, artifactID, emit)
}

func parseBrowserCSV(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	cr := delimitedReader(r)
	header, err := cr.Read()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return fmt.Errorf("browser CSV header: %w", err)
	}
	for row := int64(2); ; row++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("browser CSV row %d: %w", row, err)
		}
		if err := emitBrowser(mapRecord(header, record), artifactID, row, emit); err != nil {
			return err
		}
	}
}

func parseBrowserJSON(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	br := bufio.NewReader(r)
	first, err := firstNonSpace(br)
	if err != nil {
		return fmt.Errorf("browser JSON: %w", err)
	}
	dec := json.NewDecoder(br)
	if first == '[' {
		// firstNonSpace already verified and unread the opening array delimiter.
		_, _ = dec.Token()
		var row int64
		for dec.More() {
			if err := ctx.Err(); err != nil {
				return err
			}
			var value map[string]any
			if err := dec.Decode(&value); err != nil {
				return fmt.Errorf("browser JSON item %d: %w", row+1, err)
			}
			row++
			if err := emitBrowser(value, artifactID, row, emit); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	var row int64
	for {
		var value map[string]any
		if err := dec.Decode(&value); err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("browser JSON item %d: %w", row+1, err)
		}
		row++
		if err := emitBrowser(value, artifactID, row, emit); err != nil {
			return err
		}
	}
}

func emitBrowser(fields map[string]any, artifactID string, row int64, emit EmitFunc) error {
	url := firstAny(fields, "url", "URL", "Url", "uri")
	if url == "" {
		return nil
	}
	title := firstAny(fields, "title", "Title")
	e := RawEvent{ArtifactID: artifactID, ArtifactType: "browser_history", EventType: "web", Action: "visit", FilePath: url, Description: "browser visit: " + url, Line: row, ParserID: "windows-browser-history", ParserVersion: "1", Extensions: map[string]string{}}
	if title != "" {
		e.Extensions["title"] = title
	}
	setParsedTimestamp(&e, firstAny(fields, "timestamp", "Timestamp", "visit_time", "visitTime", "last_visit_time", "datetime"))
	return emit(e)
}

type MFTCSV struct{}

func (MFTCSV) ID() string { return "windows-mft-csv" }

func (MFTCSV) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	cr := delimitedReader(r)
	header, err := cr.Read()
	if err != nil {
		if err == io.EOF {
			return nil
		}
		return fmt.Errorf("MFT CSV header: %w", err)
	}
	for row := int64(2); ; row++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("MFT CSV row %d: %w", row, err)
		}
		fields := mapRecord(header, record)
		path := firstAny(fields, "FullPath", "Full Path", "Path", "FileName", "Filename", "Name")
		if path == "" {
			continue
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: "mft_export", EventType: "file", Action: "metadata", FilePath: path, Description: "MFT record: " + path, Line: row, ParserID: "windows-mft-csv", ParserVersion: "1", Extensions: map[string]string{}}
		for _, key := range []string{"EntryNumber", "Record Number", "SequenceNumber", "InUse", "FileSize", "Size"} {
			if value := firstAny(fields, key); value != "" {
				e.Extensions[strings.ToLower(strings.ReplaceAll(key, " ", "_"))] = value
			}
		}
		setParsedTimestamp(&e, firstAny(fields, "LastModified0x10", "Modified0x10", "Modification Time", "Modified", "SI_MTime"))
		if e.Timestamp != nil {
			e.TimestampType = "mtime"
		}
		if err := emit(e); err != nil {
			return err
		}
	}
}

type WindowsCacheExport struct{ Kind string }
type AmcacheExport struct{}
type ShimcacheExport struct{}

func (AmcacheExport) ID() string        { return "windows-amcache-text" }
func (ShimcacheExport) ID() string      { return "windows-shimcache-text" }
func (p WindowsCacheExport) ID() string { return "windows-" + strings.ToLower(p.Kind) + "-text" }
func (AmcacheExport) Parse(ctx context.Context, r io.Reader, id string, emit EmitFunc) error {
	return WindowsCacheExport{Kind: "amcache"}.Parse(ctx, r, id, emit)
}
func (ShimcacheExport) Parse(ctx context.Context, r io.Reader, id string, emit EmitFunc) error {
	return WindowsCacheExport{Kind: "shimcache"}.Parse(ctx, r, id, emit)
}

func (p WindowsCacheExport) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	kind := strings.ToLower(p.Kind)
	if kind != "amcache" && kind != "shimcache" {
		return fmt.Errorf("unsupported cache export kind %q", p.Kind)
	}
	cr := delimitedReader(r)
	header, err := cr.Read()
	if err != nil {
		if err == io.EOF {
			return nil
		}
		return fmt.Errorf("%s header: %w", kind, err)
	}
	for row := int64(2); ; row++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s row %d: %w", kind, row, err)
		}
		fields := mapRecord(header, record)
		path := firstAny(fields, "Path", "FullPath", "FilePath", "File Name", "Name")
		if path == "" {
			continue
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: kind + "_export", EventType: "file", Action: "execution_evidence", FilePath: path, Description: kind + " entry: " + path, Line: row, ParserID: p.ID(), ParserVersion: "1", Extensions: map[string]string{}}
		if sha := firstAny(fields, "SHA1", "Sha1", "Hash"); sha != "" {
			e.Extensions["hash"] = sha
		}
		setParsedTimestamp(&e, firstAny(fields, "LastModified", "Last Modified", "Timestamp", "DateTime", "LastWriteTime"))
		if err := emit(e); err != nil {
			return err
		}
	}
}

func mapRecord(header, record []string) map[string]any {
	out := make(map[string]any, len(header))
	for i, key := range header {
		if i < len(record) {
			out[strings.TrimSpace(strings.TrimPrefix(key, "\ufeff"))] = strings.TrimSpace(record[i])
		}
	}
	return out
}

type byteReader interface {
	ReadByte() (byte, error)
	UnreadByte() error
}

func firstNonSpace(r byteReader) (byte, error) {
	for {
		value, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		if value != ' ' && value != '\t' && value != '\r' && value != '\n' {
			if err := r.UnreadByte(); err != nil {
				return 0, err
			}
			return value, nil
		}
	}
}

func delimitedReader(r io.Reader) *csv.Reader {
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	line, _ := br.Peek(4096)
	if newline := bytesIndexByte(line, '\n'); newline >= 0 {
		line = line[:newline]
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	if strings.Count(string(line), "\t") > strings.Count(string(line), ",") {
		cr.Comma = '\t'
	}
	return cr
}

func bytesIndexByte(data []byte, value byte) int {
	for i, current := range data {
		if current == value {
			return i
		}
	}
	return -1
}

func firstAny(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := fields[key]; ok && value != nil {
			switch value := value.(type) {
			case string:
				if value != "" {
					return value
				}
			case json.Number:
				return value.String()
			case float64:
				return strconv.FormatFloat(value, 'f', -1, 64)
			default:
				return fmt.Sprint(value)
			}
		}
	}
	return ""
}

func setParsedTimestamp(e *RawEvent, raw string) {
	if raw == "" {
		return
	}
	e.TimestampOriginal = raw
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05Z07:00"} {
		if stamp, err := time.Parse(layout, raw); err == nil {
			e.Timestamp, e.TimestampType, e.TimestampPrecision = utc(stamp), "recorded", "second"
			if strings.Contains(raw, ".") {
				e.TimestampPrecision = "subsecond"
			}
			e.TimezoneOriginal = zoneIn(raw)
			return
		}
	}
}
