package vultr_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/vultr"
)

type page struct {
	Plans []map[string]any `json:"plans"`
	Meta  struct {
		Total int `json:"total"`
		Links struct {
			Next string `json:"next"`
			Prev string `json:"prev"`
		} `json:"links"`
	} `json:"meta"`
}

func fixture(t *testing.T) page {
	t.Helper()
	raw, err := os.ReadFile("testdata/plans.json")
	if err != nil {
		t.Fatal(err)
	}
	var p page
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// serve answers GET /v2/plans with pages[cursor].
func serve(t *testing.T, pages map[string]page, cursors *[]string) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v2/plans" {
			http.Error(w, "bad route", http.StatusNotFound)
			return
		}
		c := r.URL.Query().Get("cursor")
		mu.Lock()
		if cursors != nil {
			*cursors = append(*cursors, c)
		}
		mu.Unlock()
		p, ok := pages[c]
		if !ok {
			http.Error(w, "unknown cursor", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(p)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, srv *httptest.Server) (map[string]offer.Offer, bool, error) {
	t.Helper()
	res, err := vultr.New(srv.Client(), srv.URL+"/v2").Fetch(context.Background())
	out := map[string]offer.Offer{}
	for _, o := range res.Offers {
		out[o.Key] = o
	}
	return out, res.Complete, err
}

func TestParse_GPUPlansOnly(t *testing.T) {
	offers, complete, err := fetch(t, serve(t, map[string]page{"": fixture(t)}, nil))
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	if len(offers) != 3 {
		t.Fatalf("want 3 offers, got %d: %v", len(offers), offers)
	}
	got := offers["vultr:vcg-l40s-32c-375g-96vram:global"]
	want := offer.Offer{
		Provider: "vultr", Key: "vultr:vcg-l40s-32c-375g-96vram:global", SourceGPUName: "L40S", Region: "global",
		GPUCount: 2, VRAMPerGPUGB: 48, VCPU: 32, RAMGB: 375, DiskGB: 2200, PricePerHourUSD: 3.342,
		Jurisdiction: offer.Other, Billing: offer.OnDemand, Available: true,
	}
	if got != want {
		t.Fatalf("offer:\n got %+v\nwant %+v", got, want)
	}
}

func TestFetch_FollowsPagination(t *testing.T) {
	full := fixture(t)
	first := page{Plans: full.Plans[:2]}
	first.Meta.Links.Next = "bmV4dA=="
	second := page{Plans: full.Plans[2:]}
	var cursors []string
	offers, complete, err := fetch(t, serve(t, map[string]page{"": first, "bmV4dA==": second}, &cursors))
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	if len(cursors) != 2 || cursors[1] != "bmV4dA==" {
		t.Fatalf("cursors: %v", cursors)
	}
	if len(offers) != 3 {
		t.Fatalf("want 3 offers across pages, got %d", len(offers))
	}
}

func TestFetch_HTTPErrorIsIncomplete(t *testing.T) {
	_, complete, err := fetch(t, serve(t, map[string]page{}, nil))
	if err == nil || complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
}
