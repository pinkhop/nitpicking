// Package interrupt lets a command clean up when a signal asks the process to stop, and still ends
// the process when the command cannot.
package interrupt

import (
	"context"
	"maps"
	"os"
	"os/signal"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// gracePeriod is how long an interrupted command has to clean up.
	gracePeriod = 2 * time.Second

	// forcedEndLimit is how long the OnForcedEnd functions can delay the end of the process.
	forcedEndLimit = 200 * time.Millisecond
)

// Supervise runs command and returns the exit code for the process.
//
// The first SIGINT or SIGTERM cancels the command's context, so that the command can roll back and
// remove its temporary files. The process then ends by that signal, as it would without a handler.
// It does not wait for the command after a second signal or the grace period, because a canceled
// context cannot release a system call that is blocked, for example on a stalled network volume.
//
// If command returns 0 after a signal, its work was already done, and Supervise returns 0.
func Supervise(command func(ctx context.Context) int) int {
	received := make(chan os.Signal, 2) // Holds both signals that matter if they arrive together.
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		// Shells start background jobs with SIGINT ignored. Notify would undo that.
		if !signal.Ignored(sig) {
			signal.Notify(received, sig)
		}
	}
	return supervise(command, received, terminateBy)
}

func supervise(command func(context.Context) int, received <-chan os.Signal, terminate func(os.Signal) int) int {
	state := &supervision{forcedEndFuncs: make(map[int]func())}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), supervisionKey{}, state))
	defer cancel()

	finished := make(chan int, 1)
	go func() { finished <- command(ctx) }()

	var first os.Signal
	for first == nil {
		select {
		case code := <-finished:
			return code
		case sig := <-received:
			if sig != os.Interrupt || !state.keyboardHeld.Load() {
				first = sig
			}
		}
	}
	cancel()

	select {
	case code := <-finished:
		if code == 0 {
			return 0
		}
		return terminate(first)
	case <-received:
	case <-time.After(gracePeriod):
	}
	state.runForcedEndFuncs()
	return terminate(first)
}

type supervisionKey struct{}

// supervision is what a command shares with the supervisor through its context.
type supervision struct {
	keyboardHeld atomic.Bool

	mu             sync.Mutex
	forcedEndFuncs map[int]func()
	nextFuncID     int
}

func (s *supervision) runForcedEndFuncs() {
	s.mu.Lock()
	funcs := slices.Collect(maps.Values(s.forcedEndFuncs))
	s.mu.Unlock()
	if len(funcs) == 0 {
		return
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for _, f := range funcs {
			f()
		}
	}()
	select {
	case <-finished:
	case <-time.After(forcedEndLimit):
	}
}

// OnForcedEnd makes Supervise call f if it ends the process without waiting for the command, until
// unregister is called. The command is still running at that point, so f must be safe to call at any
// moment. It has little time, so it should do only what the user would otherwise have to repair, such
// as restoring the terminal. ctx must come from Supervise; with any other context, f is never called.
func OnForcedEnd(ctx context.Context, f func()) (unregister func()) {
	state, ok := ctx.Value(supervisionKey{}).(*supervision)
	if !ok {
		return func() {}
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	id := state.nextFuncID
	state.nextFuncID++
	state.forcedEndFuncs[id] = f
	return func() {
		state.mu.Lock()
		defer state.mu.Unlock()
		delete(state.forcedEndFuncs, id)
	}
}

// HoldKeyboardInterrupts makes Supervise ignore SIGINT until release is called. ctx must come from
// Supervise; with any other context, it does nothing.
//
// A command needs this while it shares the terminal with a child process such as a text editor. The
// terminal sends SIGINT to both, but the user means it for the child.
//
// A SIGINT that arrives during the hold is lost unless the command handles it. A full-screen form
// does, except for moments just after the hold begins and just before it is released. SIGINT cannot
// be kept for later instead, because one that was meant for the child looks the same.
func HoldKeyboardInterrupts(ctx context.Context) (release func()) {
	state, ok := ctx.Value(supervisionKey{}).(*supervision)
	if !ok {
		return func() {}
	}
	state.keyboardHeld.Store(true)
	return func() { state.keyboardHeld.Store(false) }
}
