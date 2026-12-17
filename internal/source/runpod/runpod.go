// Package runpod reads the lowest GPU prices of RunPod through its public
// GraphQL API.
package runpod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// DefaultURL is the RunPod GraphQL endpoint.
const DefaultURL = "https://api.runpod.io/graphql"

// maxBody limits the size of one response.
const maxBody = 16 << 20

// Source reads RunPod.
type Source struct {
	client *http.Client
	url    string
}

var _ source.Source = (*Source)(nil)

// New makes a RunPod source. An empty url means DefaultURL.
func New(httpClient *http.Client, url string) *Source {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if url == "" {
		url = DefaultURL
	}
	return &Source{client: httpClient, url: url}
}

// Name implements source.Source.
func (s *Source) Name() string { return "runpod" }

type gpuType struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"displayName"`
	MemoryInGb  float64 `json:"memoryInGb"`
	LowestPrice *struct {
		UninterruptablePrice *float64 `json:"uninterruptablePrice"`
		MinimumBidPrice      *float64 `json:"minimumBidPrice"`
		StockStatus          *string  `json:"stockStatus"`
	} `json:"lowestPrice"`
}

// Fetch implements source.Source. It sends one query per cloud. The result
// is complete only when both queries succeed.
func (s *Source) Fetch(ctx context.Context) (source.Result, error) {
	var offers []offer.Offer
	var errs []error
	for _, secure := range []bool{true, false} {
		types, err := s.query(ctx, secure)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		offers = append(offers, parse(types, secure)...)
	}
	sort.Slice(offers, func(i, j int) bool { return offers[i].Key < offers[j].Key })
	if len(errs) > 0 {
		return source.Result{Offers: offers}, errors.Join(errs...)
	}
	return source.Result{Offers: offers, Complete: true}, nil
}

func (s *Source) query(ctx context.Context, secure bool) ([]gpuType, error) {
	cloud := cloudName(secure)
	q := fmt.Sprintf(`query { gpuTypes { id displayName memoryInGb lowestPrice(input: {gpuCount: 1, secureCloud: %t}) { uninterruptablePrice minimumBidPrice stockStatus } } }`, secure)
	body, err := json.Marshal(map[string]string{"query": q})
	if err != nil {
		return nil, fmt.Errorf("runpod %s: encode query: %w", cloud, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("runpod %s: build request: %w", cloud, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("runpod %s: request: %w", cloud, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return nil, fmt.Errorf("runpod %s: HTTP %d", cloud, resp.StatusCode)
	}
	var doc struct {
		Data *struct {
			GPUTypes []gpuType `json:"gpuTypes"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("runpod %s: decode response: %w", cloud, err)
	}
	if len(doc.Errors) > 0 {
		msgs := make([]string, 0, len(doc.Errors))
		for _, e := range doc.Errors {
			msgs = append(msgs, e.Message)
		}
		return nil, fmt.Errorf("runpod %s: GraphQL errors: %s", cloud, strings.Join(msgs, "; "))
	}
	if doc.Data == nil {
		return nil, fmt.Errorf("runpod %s: the response has no data", cloud)
	}
	return doc.Data.GPUTypes, nil
}

// parse makes one offer per GPU type and billing type that has a price.
func parse(types []gpuType, secure bool) []offer.Offer {
	cloud := cloudName(secure)
	var out []offer.Offer
	for _, t := range types {
		lp := t.LowestPrice
		if lp == nil || strings.TrimSpace(t.ID) == "" {
			continue
		}
		available := lp.StockStatus != nil
		for _, p := range []struct {
			price   *float64
			billing offer.Billing
			slug    string
		}{
			{lp.UninterruptablePrice, offer.OnDemand, "on-demand"},
			{lp.MinimumBidPrice, offer.Spot, "spot"},
		} {
			if p.price == nil {
				continue
			}
			out = append(out, offer.Offer{
				Provider:        "runpod",
				Key:             fmt.Sprintf("runpod:%s:%s:%s", t.ID, cloud, p.slug),
				SourceGPUName:   t.ID,
				Region:          "global",
				GPUCount:        1,
				VRAMPerGPUGB:    t.MemoryInGb,
				PricePerHourUSD: *p.price,
				Jurisdiction:    offer.Other,
				Billing:         p.billing,
				Available:       available,
			})
		}
	}
	return out
}

func cloudName(secure bool) string {
	if secure {
		return "secure"
	}
	return "community"
}
