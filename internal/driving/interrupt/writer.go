package interrupt

import (
	"context"
	"io"
)

type writer struct {
	ctx         context.Context
	destination io.Writer
}

// NewWriter returns a writer that writes to destination, and discards everything once ctx is done.
//
// It silences code that does not notice a cancellation and goes on to print.
func NewWriter(ctx context.Context, destination io.Writer) io.Writer {
	return &writer{ctx: ctx, destination: destination}
}

func (w *writer) Write(p []byte) (int, error) {
	if w.ctx.Err() != nil {
		return len(p), nil
	}
	return w.destination.Write(p)
}
