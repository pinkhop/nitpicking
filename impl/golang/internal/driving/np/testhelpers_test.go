package np_test

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/np"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type memAppBridge struct {
	app *configurator.App
}

func (b memAppBridge) DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error) {
	return b.app.DiscoverWorkspace(ctx, startDir, opts)
}

func (b memAppBridge) Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (np.Workspace, error) {
	return b.app.Open(ctx, workspacePath, opts)
}

func (b memAppBridge) Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error) {
	return b.app.Diagnose(ctx, workspacePath, opts)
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
		t.Fatalf("configurator.New failed: %v", err)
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
		t.Fatalf("configurator.New bbolt failed: %v", err)
	}
	return app
}

func mkDirAll(dirs ...string) error {
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	return nil
}

func runCLI(
	t *testing.T,
	app np.App,
	cwd string,
	env map[string]string,
	stdin string,
	args ...string,
) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rt := np.Runtime{
		App:    app,
		Stdin:  strings.NewReader(stdin),
		Stdout: &stdout,
		Stderr: &stderr,
		Getenv: func(k string) string { return env[k] },
		Getwd:  func() (string, error) { return cwd, nil },
	}
	argv := append([]string{"np"}, args...)
	code := np.Run(t.Context(), rt, argv)
	return code, stdout.String(), stderr.String()
}

func decodeJSONObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := jsonv2.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("invalid JSON object %q: %v", raw, err)
	}
	return out
}

func decodeJSONArray(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := jsonv2.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("invalid JSON array %q: %v", raw, err)
	}
	return out
}

func assertExactKeys(t *testing.T, obj map[string]any, want ...string) {
	t.Helper()
	if len(obj) != len(want) {
		t.Fatalf("key count mismatch: got %d (%v), want %d (%v)", len(obj), obj, len(want), want)
	}
	for _, k := range want {
		if _, ok := obj[k]; !ok {
			t.Fatalf("missing expected key %q in %v", k, obj)
		}
	}
}

func mustString(t *testing.T, obj map[string]any, key string) string {
	t.Helper()
	v, ok := obj[key].(string)
	if !ok {
		t.Fatalf("expected string for %q in %v", key, obj)
	}
	return v
}

func mustMap(t *testing.T, obj map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := obj[key].(map[string]any)
	if !ok {
		t.Fatalf("expected object for %q in %v", key, obj)
	}
	return v
}

func mustSlice(t *testing.T, obj map[string]any, key string) []any {
	t.Helper()
	v, ok := obj[key].([]any)
	if !ok {
		t.Fatalf("expected array for %q in %v", key, obj)
	}
	return v
}

type fakeApp struct {
	discoverFn func(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error)
	openFn     func(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (np.Workspace, error)
	diagnoseFn func(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error)
	authorFn   func(optionalSeed *string) (string, error)
}

func (f fakeApp) DiscoverWorkspace(ctx context.Context, startDir string, opts nitpicking.DiscoverOptions) (string, error) {
	if f.discoverFn != nil {
		return f.discoverFn(ctx, startDir, opts)
	}
	return "", &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "not found"}
}

func (f fakeApp) Open(ctx context.Context, workspacePath string, opts nitpicking.OpenOptions) (np.Workspace, error) {
	if f.openFn != nil {
		return f.openFn(ctx, workspacePath, opts)
	}
	return nil, &nitpicking.Error{Category: nitpicking.ErrCategoryNotFound, Message: "not found"}
}

func (f fakeApp) Diagnose(ctx context.Context, workspacePath string, opts nitpicking.DiagnoseOptions) (nitpicking.DiagnosticReport, error) {
	if f.diagnoseFn != nil {
		return f.diagnoseFn(ctx, workspacePath, opts)
	}
	return nitpicking.DiagnosticReport{}, nil
}

func (f fakeApp) GenerateSessionAuthor(optionalSeed *string) (string, error) {
	if f.authorFn != nil {
		return f.authorFn(optionalSeed)
	}
	return "fake-author", nil
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func fakeBuildInfo(version string) func() (*debug.BuildInfo, bool) {
	return func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			GoVersion: "go1.27.4",
			Main:      debug.Module{Version: version},
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "deadbeef"},
				{Key: "vcs.time", Value: "2026-12-06T00:00:00Z"},
				{Key: "vcs.modified", Value: "false"},
			},
		}, true
	}
}
