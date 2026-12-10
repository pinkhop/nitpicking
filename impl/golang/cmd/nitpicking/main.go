// Command nitpicking is the human-oriented CLI for Nitpicking ticket workspaces.
package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	cliadapter "github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking"
	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/forms"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"golang.org/x/term"
)

type appBridge struct {
	app *configurator.App
}

func (b appBridge) Init(ctx context.Context, rootDir, prefix string) error {
	return b.app.Init(ctx, rootDir, prefix)
}

func (b appBridge) DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error) {
	return b.app.DiscoverWorkspace(ctx, startDir, opts)
}

func (b appBridge) Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (cliadapter.Workspace, error) {
	return b.app.Open(ctx, workspacePath, opts)
}

func (b appBridge) Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error) {
	return b.app.Diagnose(ctx, workspacePath, opts)
}

func (b appBridge) CombineBundles(bundles []nitpicking.Bundle) (nitpicking.CombineBundlesResult, error) {
	return b.app.CombineBundles(bundles)
}

func (b appBridge) GenerateSessionAuthor(optionalSeed *string) (string, error) {
	return b.app.GenerateSessionAuthor(optionalSeed)
}

func fdIsTerminal(f *os.File) bool {
	fd := f.Fd()
	if fd > math.MaxInt {
		return false
	}
	return term.IsTerminal(int(fd))
}

func terminalWidth(stdout, stderr *os.File) int {
	for _, f := range []*os.File{stdout, stderr} {
		fd := f.Fd()
		if fd > math.MaxInt {
			continue
		}
		if w, _, err := term.GetSize(int(fd)); err == nil && w > 0 {
			return w
		}
	}
	return 80
}

func main() {
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := configurator.New(configurator.Settings{})
	if err != nil {
		// Best-effort diagnostic on startup failure before exiting.
		_, _ = fmt.Fprintf(os.Stderr, "error[storage_error]: %s\n  Exit code: 1\n", err.Error())
		os.Exit(cliadapter.ExitStorage)
	}

	code := cliadapter.Run(ctx, cliadapter.Runtime{
		App:         appBridge{app: app},
		Stdin:       os.Stdin,
		StdinIsTTY:  fdIsTerminal(os.Stdin),
		Stdout:      os.Stdout,
		StdoutIsTTY: fdIsTerminal(os.Stdout),
		Stderr:      os.Stderr,
		StderrIsTTY: fdIsTerminal(os.Stderr),
		TermWidth:   terminalWidth(os.Stdout, os.Stderr),
		Getenv:      os.Getenv,
		Getwd:       os.Getwd,
		BuildInfo:   debug.ReadBuildInfo,
		Prompter: forms.New(forms.Options{
			Stdin:      os.Stdin,
			Stderr:     os.Stderr,
			NoColor:    os.Getenv("NO_COLOR"),
			Term:       os.Getenv("TERM"),
			Accessible: os.Getenv("ACCESSIBLE"),
		}),
	}, os.Args)
	os.Exit(code)
}
