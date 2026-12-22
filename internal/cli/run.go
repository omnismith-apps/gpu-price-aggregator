package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/omnismith-apps/go-kit/schema"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/config"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/poll"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/awsspot"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/runpod"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/vast"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/vultr"
)

const (
	// lastSeenRefresh is the age after which last_seen_at is written again.
	lastSeenRefresh = 6 * time.Hour
	// sourceTimeout limits one HTTP request to a price source.
	sourceTimeout = 2 * time.Minute
	// drainTimeout is how long a stopped daemon waits for its running polls.
	drainTimeout = 60 * time.Second
)

func (a *App) run(ctx context.Context, args []string) int {
	s, err := config.Load(args, a.Getenv)
	if err != nil {
		return a.fail(err)
	}
	if s.Once == s.Daemon {
		return a.fail(errors.New("run: use --once or --daemon"))
	}
	log := a.logger(s.LogLevel)
	c, err := a.client(s, log)
	if err != nil {
		return a.fail(err)
	}
	cur, err := c.ReadSchema(ctx)
	if err != nil {
		return a.fail(err)
	}
	if plan := schema.Diff(catalog.Desired(), cur); !plan.Empty() {
		fmt.Fprint(a.Stderr, plan.Text())
		return a.fail(errors.New("the project schema is not complete: run `gpu-price-aggregator schema apply`"))
	}
	st := poll.NewState()
	n, err := poll.Seed(ctx, c, st)
	if err != nil {
		return a.fail(err)
	}
	log.Info("listed offers read from the project", "records", n)
	runner := poll.NewRunner(c, st, log, poll.RunnerOptions{
		IngestConcurrency: s.IngestConcurrency,
		LastSeenRefresh:   lastSeenRefresh,
		DryRun:            s.DryRun,
		ListOptions:       schema.ResolvedFrom(cur).ListItems,
		Providers:         s.Sources,
	})
	if err := runner.Bootstrap(ctx); err != nil {
		return a.fail(err)
	}
	sources := a.sources(s, log)
	if s.Once {
		return a.once(ctx, runner, sources)
	}
	return a.daemon(ctx, runner, sources, s.Interval, log)
}

// sources makes the enabled sources, in the configured order.
func (a *App) sources(s config.Settings, log *slog.Logger) []source.Source {
	hc := &http.Client{Timeout: sourceTimeout}
	var out []source.Source
	for _, name := range s.Sources {
		switch name {
		case "vast":
			out = append(out, vast.New(s.VastAPIKey, hc, "").WithLogger(log))
		case "runpod":
			out = append(out, runpod.New(hc, ""))
		case "aws":
			out = append(out, awsspot.New(hc, "").WithLogger(log))
		case "vultr":
			out = append(out, vultr.New(hc, ""))
		}
	}
	return out
}

// once polls every source one time and prints one summary line per source.
func (a *App) once(ctx context.Context, runner *poll.Runner, sources []source.Source) int {
	code := ExitOK
	for _, src := range sources {
		sum, err := runner.Poll(ctx, src)
		if err != nil {
			fmt.Fprintf(a.Stderr, "%s: %v\n", src.Name(), err)
			code = ExitError
			continue
		}
		fmt.Fprintf(a.Stdout, "%-6s offers=%d complete=%t created=%d changed=%d delisted=%d ingest_requests=%d errors=%d duration=%s\n",
			sum.Source, sum.Offers, sum.Complete, sum.Created, sum.Changed, sum.Delisted, sum.IngestRequests, sum.Errors,
			sum.Duration.Round(time.Millisecond))
		if sum.Errors > 0 {
			code = ExitError
		}
	}
	return code
}

// daemon polls every source on its own interval, the first time at start.
// When ctx ends, it stops starting polls, lets the running polls finish for
// at most drainTimeout, and returns ExitOK.
func (a *App) daemon(ctx context.Context, runner *poll.Runner, sources []source.Source, intervals map[string]time.Duration, log *slog.Logger) int {
	pollCtx, cancelPolls := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelPolls()
	stop := context.AfterFunc(ctx, func() {
		log.Info("stop requested: waiting for the running polls", "timeout", drainTimeout.String())
		time.AfterFunc(drainTimeout, cancelPolls)
	})
	defer stop()

	var wg sync.WaitGroup
	for _, src := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			every := intervals[src.Name()]
			log.Info("source started", "source", src.Name(), "interval", every.String())
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			for {
				tick(ctx, pollCtx, runner, src, every, log)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	wg.Wait()
	log.Info("stopped")
	return ExitOK
}

// tick polls src one time, unless ctx ended: then a stop is in progress.
// It warns when the poll took longer than every, because the ticker then
// drops ticks and the real poll rate is lower than the configured rate.
func tick(ctx, pollCtx context.Context, runner *poll.Runner, src source.Source, every time.Duration, log *slog.Logger) {
	if ctx.Err() != nil {
		return
	}
	sum, err := runner.Poll(pollCtx, src)
	if err != nil {
		log.Error("poll failed", "source", src.Name(), "error", err)
	}
	if sum.Duration > every {
		log.Warn("poll took longer than its interval: increase the interval or the ingest concurrency",
			"source", src.Name(), "duration", sum.Duration.Round(time.Millisecond).String(), "interval", every.String())
	}
}
