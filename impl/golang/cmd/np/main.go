// Command np is the agent-safe, JSON-only CLI for Nitpicking ticket workspaces.
package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/np"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"golang.org/x/term"
)

type appBridge struct {
	app *configurator.App
}

func (b appBridge) DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error) {
	return b.app.DiscoverWorkspace(ctx, startDir, opts)
}

func (b appBridge) Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (np.Workspace, error) {
	return b.app.Open(ctx, workspacePath, opts)
}

func (b appBridge) Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error) {
	return b.app.Diagnose(ctx, workspacePath, opts)
}

func (b appBridge) GenerateSessionAuthor(optionalSeed *string) (string, error) {
	return b.app.GenerateSessionAuthor(optionalSeed)
}

func stdinIsTerminal() bool {
	fd := os.Stdin.Fd()
	if fd > math.MaxInt {
		return false
	}
	return term.IsTerminal(int(fd))
}

func main() {
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := configurator.New(configurator.Settings{})
	if err != nil {
		// Best-effort diagnostic on startup failure before exiting.
		_, _ = fmt.Fprintf(os.Stderr, "{\"category\":\"storage_error\",\"title\":\"Storage Error\",\"detail\":%q,\"exit_code\":1}\n", err.Error())
		os.Exit(np.ExitStorage)
	}

	code := np.Run(ctx, np.Runtime{
		App:        appBridge{app: app},
		Stdin:      os.Stdin,
		StdinIsTTY: stdinIsTerminal(),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Getenv:     os.Getenv,
		Getwd:      os.Getwd,
		BuildInfo:  debug.ReadBuildInfo,
	}, os.Args)
	os.Exit(code)
}
