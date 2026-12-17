package runpod_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/runpod"
)

// fixture holds the answer of each cloud: "secure" and "community".
func fixture(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("testdata/gpu_types.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// serve answers a gpuTypes query with answers["secure"] or answers["community"].
func serve(t *testing.T, answers map[string]json.RawMessage) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Query string `json:"query"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || json.Unmarshal(body, &req) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		cloud := "community"
		if strings.Contains(req.Query, "secureCloud: true") {
			cloud = "secure"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(answers[cloud])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, srv *httptest.Server) (map[string]offer.Offer, bool, error) {
	t.Helper()
	res, err := runpod.New(srv.Client(), srv.URL+"/graphql").Fetch(context.Background())
	out := map[string]offer.Offer{}
	for _, o := range res.Offers {
		if _, dup := out[o.Key]; dup {
			t.Fatalf("duplicate key %s", o.Key)
		}
		out[o.Key] = o
	}
	return out, res.Complete, err
}

func TestParse_OneOfferPerCloudAndBilling(t *testing.T) {
	offers, complete, err := fetch(t, serve(t, fixture(t)))
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	od := offers["runpod:NVIDIA H100 80GB HBM3:secure:on-demand"]
	sp := offers["runpod:NVIDIA H100 80GB HBM3:secure:spot"]
	if od.Billing != offer.OnDemand || od.PricePerHourUSD != 4.39 {
		t.Fatalf("on-demand: %+v", od)
	}
	if sp.Billing != offer.Spot || sp.PricePerHourUSD != 2.69 {
		t.Fatalf("spot: %+v", sp)
	}
	if c := offers["runpod:NVIDIA A100-SXM4-80GB:community:on-demand"]; c.PricePerHourUSD != 1.39 {
		t.Fatalf("community: %+v", c)
	}
	// secure: A100, 4090, H100 ×2, L40S. community: A100, 3070, 4090.
	if len(offers) != 8 {
		keys := make([]string, 0, len(offers))
		for k := range offers {
			keys = append(keys, k)
		}
		t.Fatalf("want 8 offers, got %d: %v", len(offers), keys)
	}
}

func TestParse_NullPriceMeansNoOffer(t *testing.T) {
	offers, _, err := fetch(t, serve(t, fixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	for key := range offers {
		if strings.Contains(key, "MI300X") {
			t.Fatalf("all prices null, want no offer: %s", key)
		}
	}
	if _, ok := offers["runpod:NVIDIA H100 80GB HBM3:community:on-demand"]; ok {
		t.Fatal("null community price, want no offer")
	}
	if _, ok := offers["runpod:NVIDIA A100-SXM4-80GB:secure:spot"]; ok {
		t.Fatal("null bid price, want no spot offer")
	}
}

func TestParse_StockStatus(t *testing.T) {
	answers := map[string]json.RawMessage{
		"secure": json.RawMessage(`{"data":{"gpuTypes":[
			{"id":"NVIDIA L4","displayName":"L4","memoryInGb":24,"lowestPrice":{"uninterruptablePrice":0.69,"minimumBidPrice":null,"stockStatus":null}},
			{"id":"NVIDIA L40S","displayName":"L40S","memoryInGb":48,"lowestPrice":{"uninterruptablePrice":1.09,"minimumBidPrice":null,"stockStatus":"Low"}}]}}`),
		"community": json.RawMessage(`{"data":{"gpuTypes":[]}}`),
	}
	offers, complete, err := fetch(t, serve(t, answers))
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	l4 := offers["runpod:NVIDIA L4:secure:on-demand"]
	if l4.Available {
		t.Fatalf("stockStatus null must be unavailable: %+v", l4)
	}
	l40s := offers["runpod:NVIDIA L40S:secure:on-demand"]
	want := offer.Offer{
		Provider: "runpod", Key: "runpod:NVIDIA L40S:secure:on-demand", SourceGPUName: "NVIDIA L40S",
		Region: "global", GPUCount: 1, VRAMPerGPUGB: 48, PricePerHourUSD: 1.09,
		Jurisdiction: offer.Other, Billing: offer.OnDemand, Available: true,
	}
	if l40s != want {
		t.Fatalf("offer:\n got %+v\nwant %+v", l40s, want)
	}
}

func TestFetch_GraphQLErrorIsIncomplete(t *testing.T) {
	answers := fixture(t)
	answers["community"] = json.RawMessage(`{"data":null,"errors":[{"message":"rate limited"}]}`)
	offers, complete, err := fetch(t, serve(t, answers))
	if err == nil || complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	if len(offers) == 0 {
		t.Fatal("the offers of the cloud that answered must be kept")
	}
}

func TestFetch_HTTPErrorIsIncomplete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	_, complete, err := fetch(t, srv)
	if err == nil || complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
}
