// Package vast reads the open GPU offers of Vast.ai.
package vast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// DefaultBaseURL is the Vast.ai API.
const DefaultBaseURL = "https://console.vast.ai/api/v0"

// pageLimit is the most offers that Vast.ai returns for one query. A query
// that returns this many offers may be truncated.
const pageLimit = 512

// maxRounds limits the split rounds of one fetch.
const maxRounds = 10

// groupSize is the number of GPU names in one "in" query of a split.
const groupSize = 8

// defaultPace is the gap between two queries of one fetch. The 429 answer
// seen on 2026-12-17 was the daily quota of rows, not a rate limit, so a
// longer gap does not help.
const defaultPace = 500 * time.Millisecond

// groupRows is the most rows (from the last fetch) that one "in" group of a
// planned fetch may hold. It is below pageLimit to leave room for growth.
const groupRows = 400

// maxQuotaBody limits the size of the body that is read from a 429 answer.
const maxQuotaBody = 64 << 10

// maxRetries is the number of retries of a query after 429 or 503.
const maxRetries = 4

// maxRetryAfter limits the wait that a Retry-After header asks for.
const maxRetryAfter = time.Minute

// maxBody limits the size of one response.
const maxBody = 64 << 20

// ErrQuotaExhausted means that the daily quota of search rows is gone. Use
// errors.Is to detect it. The message gives the reset time in UTC.
var ErrQuotaExhausted = errors.New("vast: daily search quota exhausted")

// Source reads Vast.ai. One Source must live for all polls, because it
// keeps the GPU name counts and the quota reset time between fetches.
type Source struct {
	key     string
	client  *http.Client
	baseURL string
	pace    time.Duration
	log     *slog.Logger
	now     func() time.Time

	mu         sync.Mutex
	counts     map[string]int // asks per GPU name, from the last fetch without error
	quotaUntil time.Time      // no request before this time
}

var _ source.Source = (*Source)(nil)

// New makes a Vast.ai source. An empty baseURL means DefaultBaseURL.
func New(apiKey string, httpClient *http.Client, baseURL string) *Source {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Source{key: apiKey, client: httpClient, baseURL: strings.TrimRight(baseURL, "/"), pace: defaultPace, log: slog.Default(), now: time.Now}
}

// WithLogger sets the logger for the summary of each fetch and returns s.
func (s *Source) WithLogger(l *slog.Logger) *Source {
	if l != nil {
		s.log = l
	}
	return s
}

// WithClock sets the clock that Fetch uses for the quota reset and returns s.
func (s *Source) WithClock(now func() time.Time) *Source {
	if now != nil {
		s.now = now
	}
	return s
}

// WithPace sets the gap between two queries of one fetch and returns s.
func (s *Source) WithPace(d time.Duration) *Source {
	s.pace = d
	return s
}

// Name implements source.Source.
func (s *Source) Name() string { return "vast" }

// ask is one Vast.ai ask, with only the fields that the parser reads.
type ask struct {
	ID                int64   `json:"id"`
	MachineID         int64   `json:"machine_id"`
	NumGPUs           int     `json:"num_gpus"`
	GPUName           string  `json:"gpu_name"`
	GPURAM            float64 `json:"gpu_ram"`
	CPUCoresEffective float64 `json:"cpu_cores_effective"`
	CPURAM            float64 `json:"cpu_ram"`
	DiskSpace         float64 `json:"disk_space"`
	DPHTotal          float64 `json:"dph_total"`
	Geolocation       *string `json:"geolocation"`
}

// Fetch implements source.Source. Until the quota reset time, Fetch returns
// ErrQuotaExhausted and sends no request.
//
// When the Source has no GPU name counts, Fetch sends the open query. When
// that query returns pageLimit offers, Fetch queries the GPU names that it
// saw in groups (with "in"), halves a group that is still at the limit, and
// then queries all other names together (with "notin"). It repeats this
// until the "notin" query is below the limit, so the union of the queries
// covers every offer. The result is incomplete when one GPU name alone is at
// the limit.
//
// When the Source has the counts of the last fetch without error, Fetch skips the
// open query. It packs the known names into "in" groups of at most
// groupRows rows, and sends one "notin" query for all other names. A query
// at the limit uses the split logic above.
func (s *Source) Fetch(ctx context.Context) (res source.Result, err error) {
	if until := s.quotaReset(); s.now().Before(until) {
		return source.Result{}, quotaError(until)
	}
	f := &fetcher{s: s, asks: map[int64]ask{}}
	known := s.knownCounts()
	defer func() {
		// Keep the counts also when one GPU name is at the limit. Without
		// them, each later fetch sends the open query again and uses more rows.
		if err == nil {
			s.remember(f.asks)
		}
		f.report(known != nil, res.Complete, err)
	}()
	queried := map[string]bool{}
	var rest []ask
	if known != nil {
		for _, chunk := range pack(known) {
			if err := f.split(ctx, chunk); err != nil {
				return source.Result{Offers: group(f.asks)}, err
			}
			for _, n := range chunk {
				queried[n] = true
			}
		}
		rest, err = f.query(ctx, map[string]any{"notin": sortedKeys(queried)})
		if err != nil {
			return source.Result{Offers: group(f.asks)}, err
		}
		if len(rest) < pageLimit {
			return source.Result{Offers: group(f.asks), Complete: !f.truncated}, nil
		}
	} else {
		rest, err = f.query(ctx, nil)
		if err != nil {
			return source.Result{}, err
		}
		if len(rest) < pageLimit {
			return source.Result{Offers: group(f.asks), Complete: true}, nil
		}
	}
	for range maxRounds {
		names := newNames(rest, queried)
		for i := 0; i < len(names); i += groupSize {
			chunk := names[i:min(i+groupSize, len(names))]
			if err := f.split(ctx, chunk); err != nil {
				return source.Result{Offers: group(f.asks)}, err
			}
			for _, n := range chunk {
				queried[n] = true
			}
		}
		rest, err = f.query(ctx, map[string]any{"notin": sortedKeys(queried)})
		if err != nil {
			return source.Result{Offers: group(f.asks)}, err
		}
		if len(rest) < pageLimit {
			return source.Result{Offers: group(f.asks), Complete: !f.truncated}, nil
		}
	}
	return source.Result{Offers: group(f.asks)}, nil
}

// quotaReset returns the time before which no request may be sent.
func (s *Source) quotaReset() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quotaUntil
}

// knownCounts returns a copy of the counts of the last fetch without error, or
// nil when there are none.
func (s *Source) knownCounts() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.counts) == 0 {
		return nil
	}
	out := make(map[string]int, len(s.counts))
	for k, v := range s.counts {
		out[k] = v
	}
	return out
}

// remember keeps the number of asks of each GPU name.
func (s *Source) remember(asks map[int64]ask) {
	counts := map[string]int{}
	for _, a := range asks {
		counts[a.GPUName]++
	}
	s.mu.Lock()
	s.counts = counts
	s.mu.Unlock()
}

// pack puts the names in groups. The counts of one group sum to groupRows or
// less. A name with a higher count has a group of its own.
func pack(counts map[string]int) [][]string {
	var out [][]string
	var cur []string
	sum := 0
	for _, n := range sortedCountKeys(counts) {
		c := counts[n]
		if len(cur) > 0 && sum+c > groupRows {
			out = append(out, cur)
			cur, sum = nil, 0
		}
		cur = append(cur, n)
		sum += c
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

func sortedCountKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// quotaError makes the error for a quota that resets at t.
func quotaError(t time.Time) error {
	return fmt.Errorf("%w: resets at %s UTC", ErrQuotaExhausted, t.UTC().Format("2006-01-02 15:04:05"))
}

// fetcher is the state of one Fetch.
type fetcher struct {
	s         *Source
	asks      map[int64]ask
	requests  int
	rows      int
	remaining string // last x-ratelimit-remaining value
	truncated bool
}

// report logs the summary of one fetch.
func (f *fetcher) report(planned, complete bool, err error) {
	remaining := f.remaining
	if remaining == "" {
		remaining = "unknown"
	}
	attrs := []any{
		"requests", f.requests, "rows", f.rows, "offers", len(f.asks),
		"ratelimit_remaining", remaining, "planned", planned, "complete", complete,
	}
	if err != nil {
		f.s.log.Warn("vast: fetch failed", append(attrs, "err", err)...)
		return
	}
	f.s.log.Info("vast: fetch done", attrs...)
}

// split queries a group of GPU names, and halves the group while the answer
// is at the limit.
func (f *fetcher) split(ctx context.Context, names []string) error {
	list, err := f.query(ctx, map[string]any{"in": names})
	if err != nil {
		return err
	}
	if len(list) < pageLimit {
		return nil
	}
	if len(names) == 1 {
		f.truncated = true // more offers of one GPU name than one query returns
		return nil
	}
	half := len(names) / 2
	if err := f.split(ctx, names[:half]); err != nil {
		return err
	}
	return f.split(ctx, names[half:])
}

// query sends one query, after the pacing gap, and keeps its asks.
func (f *fetcher) query(ctx context.Context, gpuName map[string]any) ([]ask, error) {
	if f.requests > 0 && f.s.pace > 0 {
		if err := sleep(ctx, f.s.pace); err != nil {
			return nil, err
		}
	}
	f.requests++
	list, err := f.s.query(ctx, gpuName, &f.remaining)
	f.rows += len(list)
	for _, a := range list {
		f.asks[a.ID] = a
	}
	return list, err
}

// query sends one bundles query and retries it on 429 and 503. gpuName is
// the optional filter on gpu_name.
// It writes the last x-ratelimit-remaining value to remaining.
func (s *Source) query(ctx context.Context, gpuName map[string]any, remaining *string) ([]ask, error) {
	for attempt := 0; ; attempt++ {
		list, wait, err := s.queryOnce(ctx, gpuName, remaining)
		if wait == noRetry || attempt >= maxRetries {
			return list, err
		}
		if wait == backoff {
			wait = time.Duration(1<<attempt) * time.Second
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// Special waits of queryOnce.
const (
	noRetry = time.Duration(-1) // do not retry
	backoff = time.Duration(-2) // retry after the exponential backoff
)

// queryOnce sends one bundles query. It returns the wait before a retry:
// a duration, backoff, or noRetry.
func (s *Source) queryOnce(ctx context.Context, gpuName map[string]any, remaining *string) ([]ask, time.Duration, error) {
	q := map[string]any{
		"rentable": map[string]any{"eq": true},
		"rented":   map[string]any{"eq": false},
		"limit":    10000,
	}
	if gpuName != nil {
		q["gpu_name"] = gpuName
	}
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, noRetry, fmt.Errorf("vast: encode query: %w", err)
	}
	u := s.baseURL + "/bundles/?" + url.Values{"q": {string(raw)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, noRetry, fmt.Errorf("vast: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		// The error of the HTTP client names the URL, not the key.
		return nil, noRetry, fmt.Errorf("vast: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if v := resp.Header.Get("X-Ratelimit-Remaining"); v != "" {
		*remaining = v
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxQuotaBody))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		if resp.StatusCode == http.StatusTooManyRequests && isQuota(resp.Header, body) {
			reset := s.resetTime(resp.Header)
			s.mu.Lock()
			s.quotaUntil = reset
			s.mu.Unlock()
			return nil, noRetry, quotaError(reset)
		}
		err := fmt.Errorf("vast: HTTP %d", resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			return nil, retryAfter(resp.Header.Get("Retry-After")), err
		}
		return nil, noRetry, err
	}
	var doc struct {
		Offers *[]ask `json:"offers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&doc); err != nil {
		return nil, noRetry, fmt.Errorf("vast: decode response: %w", err)
	}
	if doc.Offers == nil {
		return nil, noRetry, errors.New("vast: the response has no offers field")
	}
	return *doc.Offers, noRetry, nil
}

// isQuota tells if a 429 answer means that the daily quota is gone.
func isQuota(h http.Header, body []byte) bool {
	var doc struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &doc) == nil && doc.Error == "search_quota_exceeded" {
		return true
	}
	return strings.TrimSpace(h.Get("X-Ratelimit-Remaining")) == "0"
}

// resetTime finds the time when the quota resets. It reads x-ratelimit-reset
// (unix seconds), then Retry-After (seconds), then uses the next 00:00 UTC.
func (s *Source) resetTime(h http.Header) time.Time {
	now := s.now()
	if n, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-Ratelimit-Reset")), 10, 64); err == nil {
		if t := time.Unix(n, 0); t.After(now) {
			return t.UTC()
		}
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(h.Get("Retry-After")), 10, 64); err == nil && n > 0 {
		return now.Add(time.Duration(n) * time.Second).UTC()
	}
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)
}

// retryAfter reads a Retry-After value in seconds, at most maxRetryAfter.
// A missing or unreadable value gives backoff.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 0 {
		return backoff
	}
	return min(time.Duration(n)*time.Second, maxRetryAfter)
}

// sleep waits for d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// newNames returns the GPU names of list that are not in queried, sorted.
func newNames(list []ask, queried map[string]bool) []string {
	set := map[string]bool{}
	for _, a := range list {
		if !queried[a.GPUName] {
			set[a.GPUName] = true
		}
	}
	return sortedKeys(set)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// group makes one offer per machine and GPU count. The offer takes the
// lowest price, and AvailableUnits is the number of asks.
func group(asks map[int64]ask) []offer.Offer {
	type acc struct {
		best  ask
		count int
	}
	groups := map[string]*acc{}
	for _, a := range asks {
		key := fmt.Sprintf("vast:%d:%d", a.MachineID, a.NumGPUs)
		g, ok := groups[key]
		if !ok {
			groups[key] = &acc{best: a, count: 1}
			continue
		}
		g.count++
		if a.DPHTotal < g.best.DPHTotal || (a.DPHTotal == g.best.DPHTotal && a.ID < g.best.ID) {
			g.best = a
		}
	}
	out := make([]offer.Offer, 0, len(groups))
	for key, g := range groups {
		a := g.best
		region, country := location(a.Geolocation)
		out = append(out, offer.Offer{
			Provider:        "vast",
			Key:             key,
			SourceGPUName:   strings.TrimSpace(a.GPUName),
			Region:          region,
			GPUCount:        a.NumGPUs,
			VRAMPerGPUGB:    round1(a.GPURAM / 1024),
			VCPU:            round1(a.CPUCoresEffective),
			RAMGB:           round1(a.CPURAM / 1024),
			DiskGB:          round1(a.DiskSpace),
			PricePerHourUSD: a.DPHTotal,
			Jurisdiction:    catalog.JurisdictionFromCountry(country),
			Billing:         offer.OnDemand,
			Available:       true,
			AvailableUnits:  g.count,
			HasUnits:        true,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// location splits a geolocation such as "California, US" into the region
// text and the country code after the last comma.
func location(geo *string) (region, country string) {
	if geo == nil || strings.TrimSpace(*geo) == "" {
		return "unknown", ""
	}
	region = strings.TrimSpace(*geo)
	country = region
	if i := strings.LastIndex(region, ","); i >= 0 {
		country = strings.TrimSpace(region[i+1:])
	}
	if len(country) != 2 {
		country = ""
	}
	return region, country
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
