// Package vultr reads the GPU plans of Vultr from its public plans list.
package vultr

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

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// DefaultBaseURL is the Vultr API.
const DefaultBaseURL = "https://api.vultr.com/v2"

// maxPages limits the pages of one fetch.
const maxPages = 20

// maxBody limits the size of one response.
const maxBody = 16 << 20

// Source reads Vultr.
type Source struct {
	client  *http.Client
	baseURL string
}

var _ source.Source = (*Source)(nil)

// New makes a Vultr source. An empty baseURL means DefaultBaseURL.
func New(httpClient *http.Client, baseURL string) *Source {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Source{client: httpClient, baseURL: strings.TrimRight(baseURL, "/")}
}

// Name implements source.Source.
func (s *Source) Name() string { return "vultr" }

type plan struct {
	ID             string  `json:"id"`
	VCPUCount      float64 `json:"vcpu_count"`
	RAM            float64 `json:"ram"`
	Disk           float64 `json:"disk"`
	HourlyCost     float64 `json:"hourly_cost"`
	DeployOnDemand bool    `json:"deploy_ondemand"`
	GPUType        string  `json:"gpu_type"`
	GPUCount       int     `json:"gpu_count"`
	GPUVRAMGB      float64 `json:"gpu_vram_gb"`
}

type page struct {
	Plans *[]plan `json:"plans"`
	Meta  struct {
		Links struct {
			Next string `json:"next"`
		} `json:"links"`
	} `json:"meta"`
}

// Fetch implements source.Source. It follows meta.links.next.
func (s *Source) Fetch(ctx context.Context) (source.Result, error) {
	var offers []offer.Offer
	cursor := ""
	for range maxPages {
		p, err := s.page(ctx, cursor)
		if err != nil {
			return source.Result{Offers: offers}, err
		}
		offers = append(offers, parse(*p.Plans)...)
		cursor = p.Meta.Links.Next
		if cursor == "" {
			sort.Slice(offers, func(i, j int) bool { return offers[i].Key < offers[j].Key })
			return source.Result{Offers: offers, Complete: true}, nil
		}
	}
	return source.Result{Offers: offers}, fmt.Errorf("vultr: more than %d pages", maxPages)
}

func (s *Source) page(ctx context.Context, cursor string) (page, error) {
	q := url.Values{"per_page": {"500"}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/plans?"+q.Encode(), http.NoBody)
	if err != nil {
		return page{}, fmt.Errorf("vultr: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return page{}, fmt.Errorf("vultr: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return page{}, fmt.Errorf("vultr: HTTP %d", resp.StatusCode)
	}
	var p page
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&p); err != nil {
		return page{}, fmt.Errorf("vultr: decode response: %w", err)
	}
	if p.Plans == nil {
		return page{}, errors.New("vultr: the response has no plans field")
	}
	return p, nil
}

// parse makes one offer per GPU plan.
func parse(plans []plan) []offer.Offer {
	var out []offer.Offer
	for _, p := range plans {
		if p.GPUType == "" || p.GPUCount < 1 || p.ID == "" {
			continue
		}
		out = append(out, offer.Offer{
			Provider:        "vultr",
			Key:             "vultr:" + p.ID + ":global",
			SourceGPUName:   strings.TrimPrefix(p.GPUType, "NVIDIA_"),
			Region:          "global",
			GPUCount:        p.GPUCount,
			VRAMPerGPUGB:    round1(p.GPUVRAMGB / float64(p.GPUCount)),
			VCPU:            p.VCPUCount,
			RAMGB:           round1(p.RAM / 1024),
			DiskGB:          p.Disk,
			PricePerHourUSD: p.HourlyCost,
			Jurisdiction:    offer.Other,
			Billing:         offer.OnDemand,
			Available:       p.DeployOnDemand,
		})
	}
	return out
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
