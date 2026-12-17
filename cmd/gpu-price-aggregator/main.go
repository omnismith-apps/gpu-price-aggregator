// Command gpu-price-aggregator polls GPU price sources and writes the offers into Omnismith.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/cli"
)

// version is set at build time through -ldflags.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app := &cli.App{Version: version, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv}
	code := app.Main(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
