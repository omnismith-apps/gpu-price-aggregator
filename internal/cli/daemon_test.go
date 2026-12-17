package cli

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/poll"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// slowSource counts its fetches. Each fetch takes delay.
type slowSource struct {
	delay time.Duration
	calls int
}

func (s *slowSource) Name() string { return "vast" }

func (s *slowSource) Fetch(context.Context) (source.Result, error) {
	s.calls++
	time.Sleep(s.delay)
	return source.Result{}, nil
}

func dryRunner(log *slog.Logger) *poll.Runner {
	return poll.NewRunner(nil, poll.NewState(), log, poll.RunnerOptions{DryRun: true, IngestConcurrency: 1})
}

func TestTick_WarnsWhenPollIsLongerThanInterval(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	src := &slowSource{delay: 20 * time.Millisecond}
	tick(context.Background(), context.Background(), dryRunner(log), src, 5*time.Millisecond, log)
	if !strings.Contains(logs.String(), "poll took longer than its interval") {
		t.Fatalf("no overrun warning:\n%s", logs.String())
	}
	logs.Reset()
	tick(context.Background(), context.Background(), dryRunner(log), src, time.Minute, log)
	if strings.Contains(logs.String(), "longer than its interval") {
		t.Fatalf("a warning without an overrun:\n%s", logs.String())
	}
}

func TestTick_NoPollAfterStop(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src := &slowSource{}
	tick(ctx, context.Background(), dryRunner(log), src, time.Minute, log)
	if src.calls != 0 {
		t.Fatalf("fetches after stop: %d", src.calls)
	}
}
