package np

import (
	"context"
	"io"
	"runtime/debug"
	"unicode/utf8"
)

// CLIVersion is the Semantic Versioning 2.0.0 fallback version of the np CLI.
const CLIVersion = "0.8.0"

// Runtime supplies the OS and application collaborators required to execute np.
type Runtime struct {
	App        App
	Stdin      io.Reader
	StdinIsTTY bool
	Stdout     io.Writer
	Stderr     io.Writer
	Getenv     func(string) string
	Getwd      func() (string, error)
	BuildInfo  func() (*debug.BuildInfo, bool)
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

// Run executes the np CLI with args (including argv[0]) and returns the process exit code.
func Run(ctx context.Context, rt Runtime, args []string) int {
	if len(args) == 0 {
		args = []string{"np"}
	}

	for _, arg := range args[1:] {
		if !utf8.ValidString(arg) {
			return writeError(rt.Stderr, validationErr("CLI arguments must be valid UTF-8", "", "", ""))
		}
	}

	state := &runState{rt: rt}
	root := buildRootCommand(state)

	if err := root.Run(ctx, args); err != nil {
		return writeError(rt.Stderr, toCLIError(err, state.lastCommand))
	}
	if state.parseErr != nil {
		return writeError(rt.Stderr, toCLIError(state.parseErr, state.lastCommand))
	}
	return ExitSuccess
}
