package nitpicking

import (
	"bytes"
	"context"
	"maps"
	"path/filepath"
	"runtime/debug"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type memAppBridge struct {
	app *configurator.App
}

func (b memAppBridge) Init(ctx context.Context, rootDir, prefix string) error {
	return b.app.Init(ctx, rootDir, prefix)
}

func (b memAppBridge) DiscoverWorkspace(ctx context.Context, startDir string, opts domain.DiscoverOptions) (string, error) {
	return b.app.DiscoverWorkspace(ctx, startDir, opts)
}

func (b memAppBridge) Open(ctx context.Context, workspacePath string, opts domain.OpenOptions) (Workspace, error) {
	return b.app.Open(ctx, workspacePath, opts)
}

func (b memAppBridge) Diagnose(ctx context.Context, workspacePath string, opts domain.DiagnoseOptions) (domain.DiagnosticReport, error) {
	return b.app.Diagnose(ctx, workspacePath, opts)
}

func (b memAppBridge) CombineBundles(bundles []domain.Bundle) (domain.CombineBundlesResult, error) {
	return b.app.CombineBundles(bundles)
}

func (b memAppBridge) GenerateSessionAuthor(optionalSeed *string) (string, error) {
	return b.app.GenerateSessionAuthor(optionalSeed)
}

func newMemApp(t *testing.T, clock func() time.Time) *configurator.App {
	t.Helper()
	app, err := configurator.New(configurator.Settings{
		Persistence: configurator.BackendMemory,
		Search:      configurator.SearchMemory,
		Clock:       clock,
	})
	if err != nil {
		t.Fatalf("configurator.New: %v", err)
	}
	return app
}

func newBBoltApp(t *testing.T, clock func() time.Time) *configurator.App {
	t.Helper()
	app, err := configurator.New(configurator.Settings{
		Persistence: configurator.BackendBBolt,
		Search:      configurator.SearchBBolt,
		Clock:       clock,
	})
	if err != nil {
		t.Fatalf("configurator.New bbolt: %v", err)
	}
	return app
}

func initMemWorkspace(t *testing.T, app *configurator.App, rootDir, prefix string) string {
	t.Helper()
	if err := app.Init(t.Context(), rootDir, prefix); err != nil {
		t.Fatalf("Init(%q, %q): %v", rootDir, prefix, err)
	}
	return filepath.Join(rootDir, ".np")
}

func openMemWorkspace(t *testing.T, app *configurator.App, wsPath string) *configurator.Workspace {
	t.Helper()
	ws, err := app.Open(t.Context(), wsPath, domain.OpenOptions{})
	if err != nil {
		t.Fatalf("Open(%q): %v", wsPath, err)
	}
	t.Cleanup(func() {
		// Best-effort cleanup at test end.
		_ = ws.Close()
	})
	return ws
}

type cliRunResult struct {
	Code   int
	Stdout string
	Stderr string
}

type runOpts struct {
	App         App
	CWD         string
	Env         map[string]string
	StdoutIsTTY bool
	StderrIsTTY bool
	StdinIsTTY  bool
	TermWidth   int
	Now         func() time.Time
	BuildInfo   func() (*debug.BuildInfo, bool)
	Prompter    AuthoringPrompter
}

func runCLI(t *testing.T, opts runOpts, args ...string) cliRunResult {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cwd := opts.CWD
	if cwd == "" {
		cwd = "/work/repo"
	}
	envMap := maps.Clone(opts.Env)
	rt := Runtime{
		App:         opts.App,
		Stdin:       bytes.NewReader(nil),
		StdinIsTTY:  opts.StdinIsTTY,
		Stdout:      &stdout,
		StdoutIsTTY: opts.StdoutIsTTY,
		Stderr:      &stderr,
		StderrIsTTY: opts.StderrIsTTY,
		TermWidth:   opts.TermWidth,
		Getenv: func(k string) string {
			if envMap == nil {
				return ""
			}
			return envMap[k]
		},
		Getwd:     func() (string, error) { return cwd, nil },
		BuildInfo: opts.BuildInfo,
		Now:       opts.Now,
		Prompter:  opts.Prompter,
	}
	code := Run(t.Context(), rt, append([]string{"nitpicking"}, args...))
	return cliRunResult{
		Code:   code,
		Stdout: stdout.String(),
		Stderr: stderr.String(),
	}
}
