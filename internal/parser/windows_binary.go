package parser

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

var (
	ErrEVTXRecordsUnsupported     = errors.New("EVTX BinXML records require a validated BinXML decoder")
	ErrPrefetchDetailsUnsupported = errors.New("Prefetch volume and file metrics require version-specific decoders")
)

// EVTX validates the documented file header and emits only header metadata.
// It deliberately does not scan strings from BinXML records.
type EVTX struct{}

func (EVTX) ID() string { return "windows-evtx" }

func (EVTX) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	header := make([]byte, 4096)
	n, err := io.ReadFull(r, header)
	if err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return fmt.Errorf("evtx: truncated file header (%d of 4096 bytes)", n)
		}
		return err
	}
	if !bytes.Equal(header[:8], []byte{'E', 'l', 'f', 'F', 'i', 'l', 'e', 0}) {
		return fmt.Errorf("evtx: invalid signature")
	}
	headerSize := binary.LittleEndian.Uint32(header[32:36])
	blockSize := binary.LittleEndian.Uint16(header[40:42])
	major := binary.LittleEndian.Uint16(header[38:40])
	if headerSize != 128 || blockSize != 4096 || major != 3 {
		return fmt.Errorf("evtx: invalid header (size=%d block=%d version=%d)", headerSize, blockSize, major)
	}
	first := binary.LittleEndian.Uint64(header[8:16])
	last := binary.LittleEndian.Uint64(header[16:24])
	if last < first && last != ^uint64(0) {
		return fmt.Errorf("evtx: invalid chunk range %d..%d", first, last)
	}
	ext := map[string]string{
		"first_chunk":    strconv.FormatUint(first, 10),
		"last_chunk":     strconv.FormatUint(last, 10),
		"next_record_id": strconv.FormatUint(binary.LittleEndian.Uint64(header[24:32]), 10),
		"chunk_count":    strconv.FormatUint(uint64(binary.LittleEndian.Uint16(header[42:44])), 10),
		"flags":          fmt.Sprintf("0x%08x", binary.LittleEndian.Uint32(header[120:124])),
	}
	if err := emit(RawEvent{ArtifactID: artifactID, ArtifactType: "evtx", EventType: "artifact_metadata", Action: "validated", Description: "validated EVTX file header", ParserID: "windows-evtx", ParserVersion: "1", Extensions: ext}); err != nil {
		return err
	}
	return &CoverageError{Format: "evtx", Coverage: "header_only", Err: ErrEVTXRecordsUnsupported}
}

// Prefetch validates the common SCCA header and emits stable metadata shared by
// supported Windows versions. Version-specific sections are not guessed.
type Prefetch struct{}

func (Prefetch) ID() string { return "windows-prefetch" }

func (Prefetch) Parse(ctx context.Context, r io.Reader, artifactID string, emit EmitFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	header := make([]byte, 84)
	n, err := io.ReadFull(r, header)
	if err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return fmt.Errorf("prefetch: truncated header (%d of 84 bytes)", n)
		}
		return err
	}
	if string(header[4:8]) != "SCCA" {
		return fmt.Errorf("prefetch: invalid signature")
	}
	version := binary.LittleEndian.Uint32(header[:4])
	if version != 17 && version != 23 && version != 26 && version != 30 && version != 31 {
		return fmt.Errorf("prefetch: unsupported version %d", version)
	}
	declaredSize := binary.LittleEndian.Uint32(header[12:16])
	if declaredSize < 84 {
		return fmt.Errorf("prefetch: invalid declared size %d", declaredSize)
	}
	name := decodeUTF16LE(header[16:76])
	if name == "" {
		return fmt.Errorf("prefetch: empty executable name")
	}
	ext := map[string]string{
		"version":       strconv.FormatUint(uint64(version), 10),
		"declared_size": strconv.FormatUint(uint64(declaredSize), 10),
		"prefetch_hash": fmt.Sprintf("%08X", binary.LittleEndian.Uint32(header[76:80])),
	}
	if err := emit(RawEvent{ArtifactID: artifactID, ArtifactType: "prefetch", EventType: "process", Action: "prefetch_observed", Process: name, Description: "validated Prefetch header for " + name, ParserID: "windows-prefetch", ParserVersion: "1", Extensions: ext}); err != nil {
		return err
	}
	return &CoverageError{Format: "prefetch", Coverage: "header_only", Err: ErrPrefetchDetailsUnsupported}
}

func decodeUTF16LE(data []byte) string {
	words := make([]uint16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		word := binary.LittleEndian.Uint16(data[i : i+2])
		if word == 0 {
			break
		}
		words = append(words, word)
	}
	return strings.TrimSpace(string(utf16.Decode(words)))
}
