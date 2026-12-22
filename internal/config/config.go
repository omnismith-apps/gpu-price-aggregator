// Package config reads the settings from the environment and the command
// flags. A flag overrides the environment variable of the same name.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/omnismith-apps/go-kit/omni"
)

// Environment variables.
const (
	EnvToken       = omni.EnvToken
	EnvProjectID   = omni.EnvProjectID
	EnvBaseURL     = omni.EnvBaseURL
	EnvVastKey     = "VAST_API_KEY"
	EnvSources     = "AGGREGATOR_SOURCES"
	EnvInterval    = "AGGREGATOR_INTERVAL"
	EnvConcurrency = "AGGREGATOR_INGEST_CONCURRENCY"
	EnvLogLevel    = "AGGREGATOR_LOG_LEVEL"
)

// Defaults.
const (
	DefaultBaseURL     = "https://api.omnismith.io/v1"
	DefaultInterval    = 15 * time.Minute
	DefaultConcurrency = 4
	MinInterval        = 30 * time.Second
)

// AllSources are the known source names.
var AllSources = []string{"vast", "runpod", "aws", "vultr"}

// DefaultSources are the sources that run when no source is given. AWS is not
// one of them: the last change of its spot.js feed was on 2024-05-13.
var DefaultSources = []string{"vast", "runpod", "vultr"}

// Settings are the settings of one command. Token, ProjectID and VastAPIKey
// are secrets or tenant ids: never log them.
type Settings struct {
	BaseURL, Token, ProjectID, VastAPIKey string
	Sources                               []string
	Interval                              map[string]time.Duration
	IngestConcurrency                     int
	DryRun, Once, Daemon                  bool
	LogLevel                              string
}

// IntervalEnv is the environment variable of the interval of one source,
// for example AGGREGATOR_INTERVAL_VAST.
func IntervalEnv(src string) string { return EnvInterval + "_" + strings.ToUpper(src) }

// LoadAPI reads only the Omnismith settings, for the schema commands.
func LoadAPI(getenv func(string) string) (Settings, error) {
	s := Settings{
		BaseURL:   strings.TrimSpace(getenv(EnvBaseURL)),
		Token:     strings.TrimSpace(getenv(EnvToken)),
		ProjectID: strings.TrimSpace(getenv(EnvProjectID)),
	}
	if s.BaseURL == "" {
		s.BaseURL = DefaultBaseURL
	}
	var errs []error
	if s.Token == "" {
		errs = append(errs, fmt.Errorf("%s is not set: create an access token for the project", EnvToken))
	}
	if s.ProjectID == "" {
		errs = append(errs, fmt.Errorf("%s is not set", EnvProjectID))
	}
	return s, errors.Join(errs...)
}

// Load reads the settings of the run command from the environment and args.
func Load(args []string, getenv func(string) string) (Settings, error) {
	s, apiErr := LoadAPI(getenv)
	s.VastAPIKey = strings.TrimSpace(getenv(EnvVastKey))

	// Flags have the names of the variables without the prefix, in kebab case.
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fSources := fs.String("sources", "", "comma-separated sources (env "+EnvSources+")")
	fInterval := fs.String("interval", "", "poll interval of every source (env "+EnvInterval+")")
	fSourceInterval := map[string]*string{}
	for _, src := range AllSources {
		fSourceInterval[src] = fs.String("interval-"+src, "", "poll interval of "+src+" (env "+IntervalEnv(src)+")")
	}
	fConcurrency := fs.String("ingest-concurrency", "", "concurrent metric ingest requests (env "+EnvConcurrency+")")
	fLogLevel := fs.String("log-level", "", "debug, info, warn or error (env "+EnvLogLevel+")")
	fs.BoolVar(&s.DryRun, "dry-run", false, "fetch and plan, write nothing")
	fs.BoolVar(&s.Once, "once", false, "poll every source once, then exit")
	fs.BoolVar(&s.Daemon, "daemon", false, "poll every source on its interval until stopped")
	if err := fs.Parse(args); err != nil {
		return s, fmt.Errorf("run: %w", err)
	}
	if fs.NArg() > 0 {
		return s, fmt.Errorf("run: unexpected argument %q", fs.Arg(0))
	}
	pick := func(flagValue *string, env string) (string, string) {
		if *flagValue != "" {
			return *flagValue, "--" + strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(env, "AGGREGATOR_"), "_", "-"))
		}
		return strings.TrimSpace(getenv(env)), env
	}

	errs := []error{apiErr}
	if s.Once && s.Daemon {
		errs = append(errs, errors.New("run: use --once or --daemon, not both"))
	}

	raw, name := pick(fSources, EnvSources)
	if raw == "" {
		s.Sources = slices.Clone(DefaultSources)
	} else {
		seen := map[string]bool{}
		for _, part := range strings.Split(raw, ",") {
			src := strings.ToLower(strings.TrimSpace(part))
			switch {
			case src == "":
				continue
			case !slices.Contains(AllSources, src):
				errs = append(errs, fmt.Errorf("%s: unknown source %q (known: %s)", name, src, strings.Join(AllSources, ", ")))
			case !seen[src]:
				seen[src] = true
				s.Sources = append(s.Sources, src)
			}
		}
		if len(s.Sources) == 0 && len(seen) == 0 {
			errs = append(errs, fmt.Errorf("%s: no source given", name))
		}
	}

	base := DefaultInterval
	if raw, name := pick(fInterval, EnvInterval); raw != "" {
		d, err := interval(name, raw)
		errs = append(errs, err)
		base = d
	}
	s.Interval = map[string]time.Duration{}
	for _, src := range s.Sources {
		s.Interval[src] = base
		if raw, name := pick(fSourceInterval[src], IntervalEnv(src)); raw != "" {
			d, err := interval(name, raw)
			errs = append(errs, err)
			s.Interval[src] = d
		}
	}

	s.IngestConcurrency = DefaultConcurrency
	if raw, name := pick(fConcurrency, EnvConcurrency); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 64 {
			errs = append(errs, fmt.Errorf("%s: %q is not a number from 1 to 64", name, raw))
		} else {
			s.IngestConcurrency = n
		}
	}

	s.LogLevel = "info"
	if raw, name := pick(fLogLevel, EnvLogLevel); raw != "" {
		lvl := strings.ToLower(raw)
		if !slices.Contains([]string{"debug", "info", "warn", "error"}, lvl) {
			errs = append(errs, fmt.Errorf("%s: %q is not debug, info, warn or error", name, raw))
		} else {
			s.LogLevel = lvl
		}
	}

	if slices.Contains(s.Sources, "vast") && s.VastAPIKey == "" {
		errs = append(errs, fmt.Errorf("%s is not set: the vast source needs it (or remove vast from %s)", EnvVastKey, EnvSources))
	}
	return s, errors.Join(errs...)
}

// interval parses a poll interval of at least MinInterval.
func interval(name, raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil {
		return DefaultInterval, fmt.Errorf("%s: %q is not a duration such as 15m", name, raw)
	}
	if d < MinInterval {
		return DefaultInterval, fmt.Errorf("%s: %s is less than %s", name, d, MinInterval)
	}
	return d, nil
}
