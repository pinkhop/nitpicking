package interrupt

import (
	"context"
	"io"
	"time"
)

// signalDelay is how long a terminal reader waits for a signal that could explain why a read ended.
const signalDelay = 100 * time.Millisecond

type reader struct {
	ctx         context.Context
	source      io.Reader
	signalDelay time.Duration
}

// NewReader returns a reader that reads from source, and stops waiting for it once ctx is done.
//
// Go cannot cancel a blocked read of a terminal or a pipe. An abandoned read goes on in the
// background and can still take input from source, so read nothing more from source after ctx is
// done.
func NewReader(ctx context.Context, source io.Reader) io.Reader {
	return &reader{ctx: ctx, source: source}
}

// NewTerminalReader is like NewReader for a source that is a terminal.
//
// When the user presses Ctrl-C, Windows ends a console read as if at the end of input, and reports
// the signal separately. The read can end first. This reader therefore waits a moment for ctx to be
// done before it reports that input has ended, so that Ctrl-C is not taken for an empty answer.
func NewTerminalReader(ctx context.Context, source io.Reader) io.Reader {
	return &reader{ctx: ctx, source: source, signalDelay: signalDelay}
}

func (r *reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	type result struct {
		data []byte
		err  error
	}
	finished := make(chan result, 1)
	go func() {
		// An abandoned read must not write to p, which belongs to the caller.
		buffer := make([]byte, len(p))
		n, err := r.source.Read(buffer)
		finished <- result{data: buffer[:n], err: err}
	}()
	select {
	case got := <-finished:
		if got.err != nil && r.signalDelay > 0 {
			select {
			case <-r.ctx.Done():
				return 0, r.ctx.Err()
			case <-time.After(r.signalDelay):
			}
		}
		return copy(p, got.data), got.err
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	}
}
