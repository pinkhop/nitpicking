package nitpicking

import (
	"context"
	"io"
	"runtime/debug"
	"time"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
)

// CLIVersion is the Semantic Versioning 2.0.0 fallback version of the nitpicking CLI.
const CLIVersion = "0.8.0"

// Runtime supplies the OS and application collaborators required to execute nitpicking.
type Runtime struct {
	App         App
	Stdin       io.Reader
	StdinIsTTY  bool
	Stdout      io.Writer
	StdoutIsTTY bool
	Stderr      io.Writer
	StderrIsTTY bool
	TermWidth   int
	Getenv      func(string) string
	Getwd       func() (string, error)
	BuildInfo   func() (*debug.BuildInfo, bool)
	Now         func() time.Time
	Prompter    AuthoringPrompter
}

func (rt Runtime) env(key string) string {
	if rt.Getenv == nil {
		return ""
	}
	return rt.Getenv(key)
}

func (rt Runtime) readBuildInfo() (*debug.BuildInfo, bool) {
	if rt.BuildInfo != nil {
		return rt.BuildInfo()
	}
	return debug.ReadBuildInfo()
}

func (rt Runtime) displayConfig() render.Config {
	return render.Config{
		StdoutIsTTY: rt.StdoutIsTTY,
		StderrIsTTY: rt.StderrIsTTY,
		TermWidth:   rt.TermWidth,
		NoColor:     rt.env("NO_COLOR"),
		ColorForce:  rt.env("CLICOLOR_FORCE"),
		Term:        rt.env("TERM"),
		Now:         rt.Now,
	}
}

// Run executes the nitpicking CLI with args (including argv[0]) and returns the process exit code.
func Run(ctx context.Context, rt Runtime, args []string) int {
	if len(args) == 0 {
		args = []string{"nitpicking"}
	}

	cfg := rt.displayConfig()
	for _, arg := range args[1:] {
		if !utf8.ValidString(arg) {
			return writeError(rt.Stderr, cfg, validationErr("CLI arguments must be valid UTF-8", "", "", ""))
		}
	}

	state := &runState{rt: rt}
	root := buildRootCommand(state)

	if err := root.Run(ctx, args); err != nil {
		return writeError(rt.Stderr, cfg, toCLIError(err, state.lastCommand))
	}
	if state.parseErr != nil {
		return writeError(rt.Stderr, cfg, toCLIError(state.parseErr, state.lastCommand))
	}
	return ExitSuccess
}
