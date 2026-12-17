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
	"strings"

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

// maxBody limits the size of one response.
const maxBody = 64 << 20

// Source reads Vast.ai.
type Source struct {
	key     string
	client  *http.Client
	baseURL string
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
	return &Source{key: apiKey, client: httpClient, baseURL: strings.TrimRight(baseURL, "/")}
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
// offers, Fetch queries each GPU name that it saw on its own, and then all
// other GPU names together. It repeats this until no query is at the limit,
// so the union of the queries covers every offer.
func (s *Source) Fetch(ctx context.Context) (source.Result, error) {
	asks := map[int64]ask{}
	add := func(list []ask) {
		for _, a := range list {
			asks[a.ID] = a
		}
	}
	first, err := s.query(ctx, nil)
	if err != nil {
		return source.Result{}, err
	}
	add(first)
	complete := len(first) < pageLimit
	queried := map[string]bool{}
	rest := first
	for round := 0; !complete && round < maxRounds; round++ {
		truncated := false
		for _, name := range newNames(rest, queried) {
			queried[name] = true
			list, err := s.query(ctx, map[string]any{"eq": name})
			if err != nil {
				return source.Result{Offers: group(asks)}, err
			}
			add(list)
			if len(list) >= pageLimit {
				truncated = true
			}
		}
		rest, err = s.query(ctx, map[string]any{"notin": sortedKeys(queried)})
		if err != nil {
			return source.Result{Offers: group(asks)}, err
		}
		add(rest)
		complete = !truncated && len(rest) < pageLimit
		if truncated && len(rest) < pageLimit {
			// A single GPU name has more offers than one query returns.
			// More splits by name cannot help.
			break
		}
	}
	return source.Result{Offers: group(asks), Complete: complete}, nil
}

// query sends one bundles query. gpuName is the optional filter on gpu_name.
func (s *Source) query(ctx context.Context, gpuName map[string]any) ([]ask, error) {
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
		return nil, fmt.Errorf("vast: encode query: %w", err)
	}
	u := s.baseURL + "/bundles/?" + url.Values{"q": {string(raw)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("vast: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		// The error of the HTTP client names the URL, not the key.
		return nil, fmt.Errorf("vast: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return nil, fmt.Errorf("vast: HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Offers *[]ask `json:"offers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("vast: decode response: %w", err)
	}
	if doc.Offers == nil {
		return nil, errors.New("vast: the response has no offers field")
	}
	return *doc.Offers, nil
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
