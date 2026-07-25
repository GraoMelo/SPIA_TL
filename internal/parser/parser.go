package parser

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// RawEvent is parser output. Normalize is the only component that turns it
// into a domain.EventRecord and assigns an event ID.
type RawEvent struct {
	ArtifactID         string
	ArtifactType       string
	EventType          string
	Action             string
	Outcome            string
	Severity           string
	User               string
	Process            string
	CommandLine        string
	SourceIP           string
	DestinationIP      string
	FilePath           string
	Description        string
	Timestamp          *time.Time
	TimestampOriginal  string
	TimezoneOriginal   string
	TimestampType      string
	TimestampPrecision string
	Line               int64
	Offset             int64
	SourceSHA256       string
	ParserID           string
	ParserVersion      string
	Tags               []string
	Extensions         map[string]string
	VerificationState  string
}

type EmitFunc func(RawEvent) error

type Parser interface {
	ID() string
	Parse(context.Context, io.Reader, string, EmitFunc) error
}

type CoverageError struct {
	Format   string
	Coverage string
	Err      error
}

func (e *CoverageError) Error() string {
	return fmt.Sprintf("%s parser coverage %s: %v", e.Format, e.Coverage, e.Err)
}

func (e *CoverageError) Unwrap() error { return e.Err }

var ErrBinaryJournaldUnsupported = errors.New("binary journald requires validated object and compression readers")

func scanLines(ctx context.Context, r io.Reader, emit func(line string, number, offset int64) error) error {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var line, offset int64
	for s.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line++
		text := s.Text()
		if err := emit(text, line, offset); err != nil {
			return err
		}
		offset += int64(len(s.Bytes())) + 1
	}
	return s.Err()
}

func utc(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}
