package testutil

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func TestWritersAndCancellation(t *testing.T) {
	boom := errors.New("boom")
	var output bytes.Buffer
	if _, err := (&FailingWriter{W: &output}).Write([]byte("ok")); err != nil || output.String() != "ok" {
		t.Fatalf("successful write = %q, %v", output.String(), err)
	}
	if _, err := (&FailingWriter{Err: boom, W: &output}).Write([]byte("no")); !errors.Is(err, boom) {
		t.Fatalf("failing writer error = %v", err)
	}
	limited := &LimitedWriter{Remaining: 2, Err: boom, W: &output}
	if n, err := (&LimitedWriter{Remaining: 2, Err: boom, W: &output}).Write([]byte("x")); n != 1 || err != nil {
		t.Fatalf("complete limited write = %d, %v", n, err)
	}
	if n, err := limited.Write([]byte("more")); n != 2 || !errors.Is(err, boom) {
		t.Fatalf("limited write = %d, %v", n, err)
	}
	if _, err := limited.Write([]byte("x")); !errors.Is(err, boom) {
		t.Fatalf("exhausted writer error = %v", err)
	}
	if _, err := (&LimitedWriter{Remaining: 2, Err: boom, W: failingWriter{boom}}).Write([]byte("x")); !errors.Is(err, boom) {
		t.Fatalf("underlying writer error = %v", err)
	}
	if !errors.Is(context.Cause(CancelWithErr(boom)), boom) {
		t.Fatal("CancelWithErr did not preserve cause")
	}
	ctx := CancelAfter(context.Background(), time.Millisecond)
	<-ctx.Done()
	if !errors.Is(context.Cause(ctx), errCancelNow) {
		t.Fatal("CancelAfter did not preserve cause")
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }
