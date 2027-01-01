package configurator

import (
	"context"
	"crypto/rand"
	"io"
	"os"
	"time"

	"golang.org/x/term"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nit"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

type systemClock struct{}

func (systemClock) NowUTC() time.Time { return time.Now().UTC() }

type cryptoRandom struct{}

func (cryptoRandom) Read(p []byte) error {
	_, err := io.ReadFull(rand.Reader, p)
	return err
}

// App bundles the assembled core service and OS dependencies.
type App struct {
	service *core.Service
	clock   core.ForTellingTime
	rng     core.ForGeneratingRandomness
}

// New constructs the application with production SQLite and filesystem adapters.
func New() *App {
	store := sqlite.NewStore()
	bundles := filesystem.BundleFiles{}
	clk := systemClock{}
	rng := cryptoRandom{}
	return &App{
		service: core.NewService(store, store, store, store, bundles, clk, rng),
		clock:   clk,
		rng:     rng,
	}
}

// RunNit executes the nit CLI and returns the exit code.
func (a *App) RunNit(ctx context.Context, args []string) int {
	streams := osIOStreams()
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return nit.Run(ctx, a.service, a.rng, streams, os.Getenv, cwd, args)
}

// RunNitpicking executes the nitpicking CLI and returns the exit code.
func (a *App) RunNitpicking(ctx context.Context, args []string) int {
	streams := osIOStreams()
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return nitpicking.Run(ctx, a.service, a.clock, a.rng, streams, os.Getenv, cwd, args)
}

func osIOStreams() shared.IOStreams {
	inFD := os.Stdin.Fd()
	outFD := os.Stdout.Fd()
	errFD := os.Stderr.Fd()
	return shared.IOStreams{
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		StdinIsTTY:  term.IsTerminal(int(inFD)),  // #nosec G115 -- valid OS fd
		StdoutIsTTY: term.IsTerminal(int(outFD)), // #nosec G115 -- valid OS fd
		StderrIsTTY: term.IsTerminal(int(errFD)), // #nosec G115 -- valid OS fd
		StdinFD:     inFD,
		StdoutFD:    outFD,
		StderrFD:    errFD,
	}
}
