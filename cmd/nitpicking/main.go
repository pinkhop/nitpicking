package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/pinkhop/nitpicking/internal/configurator"
	"github.com/pinkhop/nitpicking/internal/driving/interrupt"
)

func main() {
	signal.Ignore(syscall.SIGPIPE)
	app := configurator.New()
	os.Exit(interrupt.Supervise(func(ctx context.Context) int {
		return app.RunNitpicking(ctx, os.Args)
	}))
}
