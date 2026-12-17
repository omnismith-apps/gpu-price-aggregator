package config_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/config"
)

func env(kv ...string) func(string) string {
	m := map[string]string{ //nolint:gosec // a fake test value
		"OMNISMITH_ACCESS_TOKEN": "omni_live_x",
		"OMNISMITH_PROJECT_ID":   "00000000-0000-0000-0000-000000000001",
		"VAST_API_KEY":           "vast-key",
	}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestLoad_Defaults(t *testing.T) {
	s, err := config.Load(nil, env())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"vast", "runpod", "aws", "vultr"}; !reflect.DeepEqual(s.Sources, want) {
		t.Fatalf("sources: %v", s.Sources)
	}
	for _, src := range s.Sources {
		if s.Interval[src] != 15*time.Minute {
			t.Fatalf("interval %s: %v", src, s.Interval[src])
		}
	}
	if s.IngestConcurrency != 4 || s.BaseURL != "https://api.omnismith.io/v1" || s.LogLevel != "info" {
		t.Fatalf("settings: %+v", s)
	}
	if s.Token != "omni_live_x" || s.VastAPIKey != "vast-key" || s.DryRun || s.Once || s.Daemon {
		t.Fatalf("settings: %+v", s)
	}
	// An empty OMNISMITH_BASE_URL, as in .env.example after copying, is the default.
	s, err = config.Load(nil, env("OMNISMITH_BASE_URL", ""))
	if err != nil || s.BaseURL != "https://api.omnismith.io/v1" {
		t.Fatalf("empty base url: %v %v", s.BaseURL, err)
	}
}

func TestLoad_PerSourceInterval(t *testing.T) {
	s, err := config.Load(nil, env("AGGREGATOR_INTERVAL", "5m", "AGGREGATOR_INTERVAL_VAST", "1m"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Duration{"vast": time.Minute, "runpod": 5 * time.Minute, "aws": 5 * time.Minute, "vultr": 5 * time.Minute}
	if !reflect.DeepEqual(s.Interval, want) {
		t.Fatalf("intervals: %v", s.Interval)
	}
}

func TestLoad_FlagsOverrideEnv(t *testing.T) {
	s, err := config.Load(
		[]string{"--sources", "aws,vultr", "--interval", "10m", "--interval-aws", "2m", "--ingest-concurrency", "8", "--log-level", "debug", "--dry-run", "--once"},
		env("AGGREGATOR_SOURCES", "vast", "AGGREGATOR_INTERVAL", "5m", "AGGREGATOR_INTERVAL_AWS", "1m", "AGGREGATOR_INGEST_CONCURRENCY", "2", "AGGREGATOR_LOG_LEVEL", "warn"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Sources, []string{"aws", "vultr"}) || s.Interval["aws"] != 2*time.Minute || s.Interval["vultr"] != 10*time.Minute {
		t.Fatalf("sources and intervals: %v %v", s.Sources, s.Interval)
	}
	if s.IngestConcurrency != 8 || s.LogLevel != "debug" || !s.DryRun || !s.Once || s.Daemon {
		t.Fatalf("settings: %+v", s)
	}
}

func TestLoad_Errors(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		env  func(string) string
		want string
	}{
		"missing token":       {nil, env("OMNISMITH_ACCESS_TOKEN", ""), "OMNISMITH_ACCESS_TOKEN"},
		"missing project":     {nil, env("OMNISMITH_PROJECT_ID", ""), "OMNISMITH_PROJECT_ID"},
		"unknown source":      {nil, env("AGGREGATOR_SOURCES", "vast,lambda"), "AGGREGATOR_SOURCES"},
		"no source":           {nil, env("AGGREGATOR_SOURCES", " , "), "AGGREGATOR_SOURCES"},
		"interval below 30s":  {nil, env("AGGREGATOR_INTERVAL", "10s"), "AGGREGATOR_INTERVAL"},
		"bad source interval": {nil, env("AGGREGATOR_INTERVAL_RUNPOD", "soon"), "AGGREGATOR_INTERVAL_RUNPOD"},
		"vast without key":    {nil, env("VAST_API_KEY", ""), "VAST_API_KEY"},
		"bad concurrency":     {nil, env("AGGREGATOR_INGEST_CONCURRENCY", "0"), "AGGREGATOR_INGEST_CONCURRENCY"},
		"bad log level":       {nil, env("AGGREGATOR_LOG_LEVEL", "loud"), "AGGREGATOR_LOG_LEVEL"},
		"once and daemon":     {[]string{"--once", "--daemon"}, env(), "--once"},
		"unknown flag":        {[]string{"--fast"}, env(), "fast"},
	} {
		_, err := config.Load(c.args, c.env)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error naming %s, got %v", name, c.want, err)
		}
	}
	// vast disabled: no key needed.
	if _, err := config.Load(nil, env("VAST_API_KEY", "", "AGGREGATOR_SOURCES", "aws")); err != nil {
		t.Errorf("vast disabled: %v", err)
	}
}

func TestLoadAPI(t *testing.T) {
	s, err := config.LoadAPI(env("VAST_API_KEY", "", "AGGREGATOR_SOURCES", "nonsense"))
	if err != nil || s.Token != "omni_live_x" {
		t.Fatalf("the schema commands need only the Omnismith values: %+v %v", s, err)
	}
	if _, err := config.LoadAPI(env("OMNISMITH_PROJECT_ID", "")); err == nil || !strings.Contains(err.Error(), "OMNISMITH_PROJECT_ID") {
		t.Fatalf("missing project: %v", err)
	}
}
