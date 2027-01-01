package interrupt

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

func TestReader_ContextNotDone_ReturnsAllInput(t *testing.T) {
	t.Parallel()

	// Given: more input than one read returns
	input := strings.Repeat("0123456789", 1000)
	reader := NewReader(t.Context(), strings.NewReader(input))

	// When
	got, err := io.ReadAll(reader)
	// Then
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != input {
		t.Errorf("read %d bytes that differ from the %d bytes of input", len(got), len(input))
	}
}

func TestReader_SourceFails_ReturnsItsDataAndError(t *testing.T) {
	t.Parallel()

	// Given
	errSource := errors.New("source failed")
	source := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(errSource))
	reader := NewReader(t.Context(), source)

	// When
	got, err := io.ReadAll(reader)

	// Then
	if string(got) != "partial" || !errors.Is(err, errSource) {
		t.Errorf("read %q, %v; want %q, %v", got, err, "partial", errSource)
	}
}

func TestTerminalReader_InputEndsJustBeforeCancellation_ReportsTheCancellation(t *testing.T) {
	t.Parallel()
	for name, sourceErr := range map[string]error{
		"end of input": io.EOF,
		"read error":   errors.New("read aborted"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				// Given: a console read that Ctrl-C ends shortly before the signal arrives
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				time.AfterFunc(50*time.Millisecond, cancel)
				reader := NewTerminalReader(ctx, iotest.ErrReader(sourceErr))

				// When
				_, err := reader.Read(make([]byte, 8))

				// Then
				if !errors.Is(err, context.Canceled) {
					t.Errorf("error = %v, want %v", err, context.Canceled)
				}
			})
		})
	}
}

func TestTerminalReader_InputEndsWithoutCancellation_ReportsTheEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given
		reader := NewTerminalReader(t.Context(), strings.NewReader("typed"))

		// When
		got, err := io.ReadAll(reader)

		// Then
		if err != nil || string(got) != "typed" {
			t.Errorf("read %q, %v; want %q", got, err, "typed")
		}
	})
}

func TestReader_CanceledDuringBlockedRead_StopsWaiting(t *testing.T) {
	t.Parallel()

	// Given: a source that never delivers anything
	source, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	reading := make(chan struct{})
	reader := NewReader(ctx, io.MultiReader(notifyingReader{reading}, source))

	// When
	go func() {
		<-reading
		cancel()
	}()
	_, err := io.ReadAll(reader)

	// Then
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want %v", err, context.Canceled)
	}
}

// notifyingReader closes started when it is read, and is empty.
type notifyingReader struct{ started chan struct{} }

func (r notifyingReader) Read([]byte) (int, error) {
	close(r.started)
	return 0, io.EOF
}

func TestReader_CanceledBeforeRead_LeavesTheInputAlone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given: input that belongs to the next reader of the terminal once the command is canceled
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		source := strings.NewReader("typed later")
		reader := NewReader(ctx, source)

		// When
		_, err := reader.Read(make([]byte, 8))
		synctest.Wait() // A read in the background would have finished now.

		// Then
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want %v", err, context.Canceled)
		}
		if source.Len() != len("typed later") {
			t.Errorf("%d bytes of input are left, want all %d", source.Len(), len("typed later"))
		}
	})
}

func TestReader_AbandonedReadFinishesLater_DoesNotWriteToTheCallersBuffer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		// Given: a read that is abandoned while it waits for input
		ctx, cancel := context.WithCancel(t.Context())
		source, writer := io.Pipe()
		reader := NewReader(ctx, source)
		buffer := []byte("mine")
		time.AfterFunc(time.Second, cancel)

		// When: input arrives after the reader has returned
		_, readErr := reader.Read(buffer)
		_, writeErr := writer.Write([]byte("late"))
		synctest.Wait()

		// Then
		if !errors.Is(readErr, context.Canceled) || writeErr != nil {
			t.Errorf("read error = %v, write error = %v; want %v, nil", readErr, writeErr, context.Canceled)
		}
		if string(buffer) != "mine" {
			t.Errorf("buffer = %q, want %q", buffer, "mine")
		}
	})
}
