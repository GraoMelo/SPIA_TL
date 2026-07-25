package parser

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
	"unicode"

	"github.com/klauspost/compress/zstd"
)

type SystemdUnit struct{}

func (SystemdUnit) ID() string { return "linux-systemd-unit" }

func (SystemdUnit) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	section := ""
	return scanLines(ctx, r, func(line string, number, offset int64) error {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section = strings.Trim(trimmed, "[]")
			return nil
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			return nil
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			return nil
		}
		e := RawEvent{ArtifactID: artifactID, ArtifactType: "systemd_unit", EventType: "configuration", Action: "define", Description: section + "." + key + "=" + value, Line: number, Offset: offset, ParserID: "linux-systemd-unit", ParserVersion: "1", Extensions: map[string]string{"section": section, "key": key, "value": value}}
		if strings.HasPrefix(key, "Exec") {
			e.EventType, e.CommandLine = "process", value
		}
		return emit(e)
	})
}

type UTMP struct{ Failed bool }

func (p UTMP) ID() string {
	if p.Failed {
		return "linux-btmp"
	}
	return "linux-wtmp"
}

func (p UTMP) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	const recordSize = 384
	buf := make([]byte, recordSize)
	var offset int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(r, buf)
		if err == io.EOF {
			return nil
		}
		if err == io.ErrUnexpectedEOF {
			return fmt.Errorf("%s truncated record at offset %d (%d bytes)", p.ID(), offset, n)
		}
		if err != nil {
			return err
		}
		typ := int16(binary.LittleEndian.Uint16(buf[0:2]))
		if typ < 0 || typ > 9 {
			return fmt.Errorf("%s invalid record type %d at offset %d", p.ID(), typ, offset)
		}
		user, host, line := cstring(buf[44:76]), cstring(buf[76:332]), cstring(buf[8:40])
		sec := int64(int32(binary.LittleEndian.Uint32(buf[340:344])))
		usec := int64(int32(binary.LittleEndian.Uint32(buf[344:348])))
		if typ == 7 || (p.Failed && user != "") {
			t := time.Unix(sec, usec*1000).UTC()
			outcome := "success"
			if p.Failed {
				outcome = "failure"
			}
			ext := map[string]string{}
			sourceIP := ""
			if net.ParseIP(host) != nil {
				sourceIP = host
			} else if host != "" {
				ext["remote_host"] = host
			}
			e := RawEvent{ArtifactID: artifactID, ArtifactType: p.ID(), EventType: "authentication", Action: "login", Outcome: outcome, User: user, SourceIP: sourceIP, Description: fmt.Sprintf("%s login %s on %s", outcome, user, line), Timestamp: &t, TimestampOriginal: fmt.Sprintf("%d.%06d", sec, usec), TimestampType: "recorded", TimestampPrecision: "microsecond", Offset: offset, ParserID: p.ID(), ParserVersion: "1", Extensions: ext}
			if err := emit(e); err != nil {
				return err
			}
		}
		offset += recordSize
	}
}

func cstring(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

type Journald struct{}

var journaldMaxSize int64 = 256 << 20
var newZstdDecoder = zstd.NewReader

func (Journald) ID() string { return "linux-journald" }

func (Journald) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(r, journaldMaxSize+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > journaldMaxSize {
		return &CoverageError{Format: "journald", Coverage: "size_limit", Err: errors.New("journal exceeds 256 MiB parser limit")}
	}
	if len(data) < 8 || string(data[:8]) != "LPKSHHRH" {
		return fmt.Errorf("journald: invalid signature")
	}
	if len(data) < 208 {
		return &CoverageError{Format: "journald", Coverage: "detector_only", Err: ErrBinaryJournaldUnsupported}
	}
	incompatible := binary.LittleEndian.Uint32(data[12:16])
	compact := incompatible&0x10 != 0
	headerSize := binary.LittleEndian.Uint64(data[88:96])
	arenaSize := binary.LittleEndian.Uint64(data[96:104])
	if headerSize < 208 || headerSize > uint64(len(data)) || arenaSize > uint64(len(data))-headerSize {
		return fmt.Errorf("journald: invalid header or arena size")
	}
	decoder, err := newZstdDecoder(nil)
	if err != nil {
		return err
	}
	defer decoder.Close()
	end := headerSize + arenaSize
	var emitted, entries int
	for offset := align8(headerSize); offset+16 <= end; {
		if err := ctx.Err(); err != nil {
			return err
		}
		objectType := data[offset]
		objectSize := binary.LittleEndian.Uint64(data[offset+8 : offset+16])
		if objectType == 0 && objectSize == 0 {
			break
		}
		if objectSize < 16 || objectSize > end-offset {
			return fmt.Errorf("journald: invalid object size %d at offset %d", objectSize, offset)
		}
		if objectType == 3 {
			entries++
			event, ok, err := journalEntry(data, offset, objectSize, compact, decoder, artifactID)
			if err != nil {
				return err
			}
			if ok {
				if err := emit(event); err != nil {
					return err
				}
				emitted++
			}
		}
		offset = align8(offset + objectSize)
	}
	if emitted == 0 {
		return &CoverageError{Format: "journald", Coverage: "no_decodable_entries", Err: ErrBinaryJournaldUnsupported}
	}
	if emitted < entries {
		return &CoverageError{Format: "journald", Coverage: "partial_entries", Err: fmt.Errorf("decoded %d of %d entries", emitted, entries)}
	}
	return nil
}

func journalEntry(file []byte, offset, size uint64, compact bool, decoder *zstd.Decoder, artifactID string) (RawEvent, bool, error) {
	const entryHeader = uint64(64)
	if size < entryHeader {
		return RawEvent{}, false, fmt.Errorf("journald: short entry object at offset %d", offset)
	}
	realtime := binary.LittleEndian.Uint64(file[offset+24 : offset+32])
	itemSize := uint64(16)
	if compact {
		itemSize = 8
	}
	fields := make(map[string]string)
	for item := offset + entryHeader; item+itemSize <= offset+size; item += itemSize {
		var dataOffset uint64
		if compact {
			dataOffset = uint64(binary.LittleEndian.Uint32(file[item : item+4]))
		} else {
			dataOffset = binary.LittleEndian.Uint64(file[item : item+8])
		}
		key, value, ok, err := journalData(file, dataOffset, decoder)
		if err != nil {
			return RawEvent{}, false, err
		}
		if ok {
			fields[key] = value
		}
	}
	message := fields["MESSAGE"]
	if message == "" {
		return RawEvent{}, false, nil
	}
	stamp := time.Unix(int64(realtime/1_000_000), int64(realtime%1_000_000)*1000).UTC()
	process := fields["SYSLOG_IDENTIFIER"]
	if process == "" {
		process = fields["_COMM"]
	}
	event := RawEvent{
		ArtifactID: artifactID, ArtifactType: "journald", EventType: "log", Description: message,
		Timestamp: &stamp, TimestampOriginal: fmt.Sprintf("%d", realtime), TimestampType: "realtime", TimestampPrecision: "microsecond",
		Process: process, CommandLine: fields["_CMDLINE"], User: fields["_UID"], Offset: int64(offset),
		ParserID: "linux-journald", ParserVersion: "1", Extensions: map[string]string{},
	}
	for _, key := range []string{"_HOSTNAME", "_SYSTEMD_UNIT", "_BOOT_ID", "SYSLOG_FACILITY", "PRIORITY"} {
		if value := fields[key]; value != "" {
			event.Extensions[key] = value
		}
	}
	switch fields["PRIORITY"] {
	case "0", "1", "2", "3":
		event.Severity = "high"
	case "4":
		event.Severity = "medium"
	case "5", "6", "7":
		event.Severity = "low"
	}
	classifyAuth(&event)
	return event, true, nil
}

func journalData(file []byte, offset uint64, decoder *zstd.Decoder) (string, string, bool, error) {
	if offset+64 > uint64(len(file)) || file[offset] != 1 {
		return "", "", false, nil
	}
	flags := file[offset+1]
	size := binary.LittleEndian.Uint64(file[offset+8 : offset+16])
	if size < 64 || offset+size > uint64(len(file)) {
		return "", "", false, fmt.Errorf("journald: invalid data object at offset %d", offset)
	}
	payload := file[offset+64 : offset+size]
	if flags&0x04 != 0 {
		if len(payload) < 8 {
			return "", "", false, fmt.Errorf("journald: short Zstandard data object")
		}
		expected := binary.LittleEndian.Uint64(payload[:8])
		decoded, err := decoder.DecodeAll(payload[8:], nil)
		if err != nil {
			return "", "", false, fmt.Errorf("journald: decompress data object: %w", err)
		}
		if expected != 0 && uint64(len(decoded)) != expected {
			return "", "", false, fmt.Errorf("journald: decompressed data length mismatch")
		}
		payload = decoded
	} else if flags&0x03 != 0 {
		return "", "", false, nil
	}
	start := journalFieldStart(payload)
	if start < 0 {
		return "", "", false, nil
	}
	payload = payload[start:]
	equals := bytes.IndexByte(payload, '=')
	key := string(payload[:equals])
	value := strings.ToValidUTF8(string(payload[equals+1:]), "\uFFFD")
	return key, value, true, nil
}

func journalFieldStart(payload []byte) int {
	limit := min(len(payload), 17)
	for start := 0; start < limit; start++ {
		for i := start; i < len(payload) && i-start < 64; i++ {
			if payload[i] == '=' && i > start {
				return start
			}
			r := rune(payload[i])
			if !(r == '_' || unicode.IsUpper(r) || unicode.IsDigit(r)) {
				break
			}
		}
	}
	return -1
}

func align8(value uint64) uint64 { return (value + 7) &^ 7 }
