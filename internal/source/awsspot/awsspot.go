// Package awsspot reads the Linux spot prices of EC2 GPU instances from the
// spot.js feed of the AWS spot price page. The feed is not an official API
// and can change without notice: every change that the parser cannot read
// gives an error and an incomplete result.
package awsspot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// DefaultURL is the spot price feed.
const DefaultURL = "https://website.spot.ec2.aws.a2z.com/spot.js"

// maxBody limits the size of the feed (about 8 MB on 2026-12-17).
const maxBody = 64 << 20

// gpuFamily matches the instance families that have GPUs: p*, g* and gr*.
var gpuFamily = regexp.MustCompile(`^(p|g|gr)[0-9]`)

// ignoredFamilies are GPU families that the instance table leaves out on
// purpose: old GPUs (p2 K80, g3 M60), the AMD Radeon Pro V520 (g4ad) and
// Graviton with T4G (g5g). They are skipped without a warning.
var ignoredFamilies = map[string]bool{"p2": true, "g3": true, "g3s": true, "g4ad": true, "g5g": true}

// Source reads the AWS spot feed.
type Source struct {
	client *http.Client
	url    string
	log    *slog.Logger

	mu     sync.Mutex
	warned map[string]bool
}

var _ source.Source = (*Source)(nil)

// New makes an AWS spot source. An empty url means DefaultURL.
func New(httpClient *http.Client, url string) *Source {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if url == "" {
		url = DefaultURL
	}
	return &Source{client: httpClient, url: url, log: slog.Default(), warned: map[string]bool{}}
}

// WithLogger sets the logger for unknown GPU sizes and returns s.
func (s *Source) WithLogger(l *slog.Logger) *Source {
	if l != nil {
		s.log = l
	}
	return s
}

// Name implements source.Source.
func (s *Source) Name() string { return "aws" }

type feed struct {
	Config *struct {
		Regions *[]struct {
			Region        string `json:"region"`
			InstanceTypes []struct {
				Sizes []struct {
					Size         string `json:"size"`
					ValueColumns []struct {
						Name   string            `json:"name"`
						Prices map[string]string `json:"prices"`
					} `json:"valueColumns"`
				} `json:"sizes"`
			} `json:"instanceTypes"`
		} `json:"regions"`
	} `json:"config"`
}

// Fetch implements source.Source.
func (s *Source) Fetch(ctx context.Context) (source.Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, http.NoBody)
	if err != nil {
		return source.Result{}, fmt.Errorf("aws spot: build request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return source.Result{}, fmt.Errorf("aws spot: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return source.Result{}, fmt.Errorf("aws spot: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return source.Result{}, fmt.Errorf("aws spot: HTTP %d", resp.StatusCode)
	}
	offers, err := s.parse(body)
	if err != nil {
		return source.Result{}, err
	}
	return source.Result{Offers: offers, Complete: true}, nil
}

// parse reads the feed: a JSON object inside "callback(...);".
func (s *Source) parse(body []byte) ([]offer.Offer, error) {
	body = bytes.TrimSpace(body)
	if !bytes.HasPrefix(body, []byte("callback(")) {
		return nil, errors.New("aws spot: the feed does not start with callback(")
	}
	body = bytes.TrimSuffix(bytes.TrimSuffix(body, []byte(";")), []byte(")"))
	body = bytes.TrimPrefix(body, []byte("callback("))
	var f feed
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, fmt.Errorf("aws spot: decode feed: %w", err)
	}
	if f.Config == nil || f.Config.Regions == nil || len(*f.Config.Regions) == 0 {
		return nil, errors.New("aws spot: the feed has no regions")
	}
	var out []offer.Offer
	for _, r := range *f.Config.Regions {
		region := strings.TrimSpace(r.Region)
		if region == "" {
			continue
		}
		for _, it := range r.InstanceTypes {
			for _, sz := range it.Sizes {
				family := strings.SplitN(sz.Size, ".", 2)[0]
				if !gpuFamily.MatchString(family) || ignoredFamilies[family] {
					continue
				}
				gpu, ok := instances[sz.Size]
				if !ok {
					s.warnOnce(sz.Size)
					continue
				}
				price, ok := linuxPrice(sz.ValueColumns)
				if !ok {
					continue
				}
				out = append(out, offer.Offer{
					Provider:        "aws",
					Key:             "aws:" + sz.Size + ":" + region,
					SourceGPUName:   gpu.GPU,
					Region:          region,
					GPUCount:        gpu.Count,
					VRAMPerGPUGB:    gpu.VRAMGB,
					PricePerHourUSD: price,
					Jurisdiction:    catalog.JurisdictionFromAWSRegion(region),
					Billing:         offer.Spot,
					Available:       true,
				})
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("aws spot: the feed has no GPU instance with a Linux price")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// linuxPrice returns the Linux price in USD, when it is a positive number.
func linuxPrice(cols []struct {
	Name   string            `json:"name"`
	Prices map[string]string `json:"prices"`
}) (float64, bool) {
	for _, c := range cols {
		if c.Name != "linux" {
			continue
		}
		p, err := strconv.ParseFloat(strings.TrimSpace(c.Prices["USD"]), 64)
		if err != nil || p <= 0 {
			return 0, false
		}
		return p, true
	}
	return 0, false
}

// warnOnce logs a GPU instance size that the table does not know, once per size.
func (s *Source) warnOnce(size string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.warned[size] {
		return
	}
	s.warned[size] = true
	s.log.Warn("aws spot: GPU instance size not in the instance table, skipped", "size", size)
}
