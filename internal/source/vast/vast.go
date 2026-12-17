// Package vast reads the open GPU offers of Vast.ai.
package vast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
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

// defaultPace is the gap between two queries of one fetch. Vast.ai answers
// 429 to a burst of queries (seen on 2026-12-17).
const defaultPace = 500 * time.Millisecond

// maxRetries is the number of retries of a query after 429 or 503.
const maxRetries = 4

// maxRetryAfter limits the wait that a Retry-After header asks for.
const maxRetryAfter = time.Minute

// maxBody limits the size of one response.
const maxBody = 64 << 20

// Source reads Vast.ai.
type Source struct {
	key     string
	client  *http.Client
	baseURL string
	pace    time.Duration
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
	return &Source{key: apiKey, client: httpClient, baseURL: strings.TrimRight(baseURL, "/"), pace: defaultPace}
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

// Fetch implements source.Source. When the open query returns pageLimit
// offers, Fetch queries the GPU names that it saw in groups (with "in"),
// halves a group that is still at the limit, and then queries all other
// names together (with "notin"). It repeats this until the "notin" query is
// below the limit, so the union of the queries covers every offer. The
// result is incomplete when one GPU name alone is at the limit.
func (s *Source) Fetch(ctx context.Context) (source.Result, error) {
	f := fetcher{s: s, asks: map[int64]ask{}}
	first, err := f.query(ctx, nil)
	if err != nil {
		return source.Result{}, err
	}
	if len(first) < pageLimit {
		return source.Result{Offers: group(f.asks), Complete: true}, nil
	}
	queried := map[string]bool{}
	rest := first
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

// fetcher is the state of one Fetch.
type fetcher struct {
	s         *Source
	asks      map[int64]ask
	requests  int
	truncated bool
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
	list, err := f.s.query(ctx, gpuName)
	for _, a := range list {
		f.asks[a.ID] = a
	}
	return list, err
}

// query sends one bundles query and retries it on 429 and 503. gpuName is
// the optional filter on gpu_name.
func (s *Source) query(ctx context.Context, gpuName map[string]any) ([]ask, error) {
	for attempt := 0; ; attempt++ {
		list, wait, err := s.queryOnce(ctx, gpuName)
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
func (s *Source) queryOnce(ctx context.Context, gpuName map[string]any) ([]ask, time.Duration, error) {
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
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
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
