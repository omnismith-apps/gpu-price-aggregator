// Package cli implements the commands of gpu-price-aggregator.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/omnismith-apps/go-kit/omni"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/config"
)

// appName is the product name in the User-Agent of the Omnismith client.
const appName = "gpu-price-aggregator"

// Exit codes.
const (
	ExitOK      = 0
	ExitError   = 1
	ExitPending = 2 // schema plan: changes are pending
)

const usage = `usage:
  gpu-price-aggregator version
  gpu-price-aggregator schema plan            # exit 2 when changes are pending
  gpu-price-aggregator schema apply           # create what is missing, additive only
  gpu-price-aggregator run --once [--dry-run]
  gpu-price-aggregator run --daemon [--dry-run]

run flags (each overrides the environment variable in brackets):
  --sources vast,runpod,aws,vultr   [AGGREGATOR_SOURCES]
  --interval 15m                    [AGGREGATOR_INTERVAL]
  --interval-<source> 5m            [AGGREGATOR_INTERVAL_<SOURCE>]
  --ingest-concurrency 4            [AGGREGATOR_INGEST_CONCURRENCY]
  --log-level info                  [AGGREGATOR_LOG_LEVEL]
`

// App holds what every command needs.
type App struct {
	Version string
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
}

// Main runs one command and returns its exit code.
func (a *App) Main(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.Stderr, usage)
		return ExitError
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(a.Stdout, a.Version)
		return ExitOK
	case "schema":
		return a.schema(ctx, args[1:])
	case "run":
		return a.run(ctx, args[1:])
	case "help", "-h", "--help":
		fmt.Fprint(a.Stdout, usage)
		return ExitOK
	}
	fmt.Fprintf(a.Stderr, "unknown command %q\n%s", args[0], usage)
	return ExitError
}

// logger writes text logs to stderr at the given level.
func (a *App) logger(level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(strings.ToUpper(level)))
	return slog.New(slog.NewTextHandler(a.Stderr, &slog.HandlerOptions{Level: l}))
}

// client makes the Omnismith client. It performs no network I/O.
func (a *App) client(s config.Settings, log *slog.Logger) (*omni.Client, error) {
	return omni.New(omni.Settings{
		BaseURL: s.BaseURL, Token: s.Token, ProjectID: s.ProjectID,
		Retries: omni.DefaultRetries, AppName: appName, Version: a.Version, Logger: log,
	})
}

// fail prints an error and returns ExitError.
func (a *App) fail(err error) int {
	fmt.Fprintln(a.Stderr, "error:", explain(err))
	return ExitError
}

// explain adds operator guidance to well-known API errors.
func explain(err error) error {
	switch {
	case errors.Is(err, omni.ErrUnauthorized):
		return fmt.Errorf("check %s: %w", config.EnvToken, err)
	case errors.Is(err, omni.ErrNoProject), errors.Is(err, omni.ErrProjectDeny):
		return fmt.Errorf("check %s: %w", config.EnvProjectID, err)
	case errors.Is(err, omni.ErrStaleGrant):
		return fmt.Errorf("create a new access token for this project: %w", err)
	}
	return err
}
