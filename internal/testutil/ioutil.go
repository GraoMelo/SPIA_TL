package testutil

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"
)

type FailingWriter struct {
	Err error
	W   io.Writer
}

func (w *FailingWriter) Write(p []byte) (int, error) {
	if w.Err != nil {
		return 0, w.Err
	}
	return w.W.Write(p)
}

type LimitedWriter struct {
	Remaining int64
	Err       error
	W         io.Writer
}

func (w *LimitedWriter) Write(p []byte) (int, error) {
	remaining := atomic.LoadInt64(&w.Remaining)
	if remaining <= 0 {
		return 0, w.Err
	}
	n := len(p)
	if int64(len(p)) > remaining {
		n = int(remaining)
	}
	nn, err := w.W.Write(p[:n])
	atomic.AddInt64(&w.Remaining, -int64(nn))
	if err != nil {
		return nn, err
	}
	if int64(len(p)) > remaining {
		return n, w.Err
	}
	return n, nil
}

var errCancelNow = errors.New("cancel now")

func CancelAfter(ctx context.Context, d time.Duration) context.Context {
	ctx2, cancel := context.WithCancelCause(ctx)
	time.AfterFunc(d, func() { cancel(errCancelNow) })
	return ctx2
}

func CancelWithErr(err error) context.Context {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(err)
	return ctx
}
