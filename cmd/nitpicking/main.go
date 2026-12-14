package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/pinkhop/nitpicking/internal/configurator"
)

func main() {
	signal.Ignore(syscall.SIGPIPE)
	app := configurator.New()
	os.Exit(app.RunNitpicking(context.Background(), os.Args))
}
