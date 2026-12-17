package awsspot_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/awsspot"
)

func serveBody(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/spot.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func fetch(t *testing.T, src *awsspot.Source) (map[string]offer.Offer, bool, error) {
	t.Helper()
	res, err := src.Fetch(context.Background())
	out := map[string]offer.Offer{}
	for _, o := range res.Offers {
		if _, dup := out[o.Key]; dup {
			t.Fatalf("duplicate key %s", o.Key)
		}
		out[o.Key] = o
	}
	return out, res.Complete, err
}

func newSource(srv *httptest.Server, log *slog.Logger) *awsspot.Source {
	return awsspot.New(srv.Client(), srv.URL+"/spot.js").WithLogger(log)
}

func TestParse_GPUInstancesOnly(t *testing.T) {
	offers, complete, err := fetch(t, newSource(serveBody(t, fixture(t)), slog.New(slog.DiscardHandler)))
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	o := offers["aws:g4dn.xlarge:us-east-1"]
	want := offer.Offer{
		Provider: "aws", Key: "aws:g4dn.xlarge:us-east-1", SourceGPUName: "T4", Region: "us-east-1",
		GPUCount: 1, VRAMPerGPUGB: 16, PricePerHourUSD: 0.2204, Jurisdiction: offer.US,
		Billing: offer.Spot, Available: true,
	}
	got := o
	got.VCPU, got.RAMGB = 0, 0
	if got != want {
		t.Fatalf("offer:\n got %+v\nwant %+v", got, want)
	}
	if p5 := offers["aws:p5.48xlarge:us-east-1"]; p5.GPUCount != 8 || p5.SourceGPUName != "H100 SXM" || p5.PricePerHourUSD != 57.7618 {
		t.Fatalf("p5: %+v", p5)
	}
	if g := offers["aws:g4dn.12xlarge:eu-west-2"]; g.GPUCount != 4 || g.Jurisdiction != offer.UK {
		t.Fatalf("g4dn.12xlarge eu-west-2: %+v", g)
	}
	for key := range offers {
		if strings.Contains(key, "m5.large") {
			t.Fatalf("non-GPU size listed: %s", key)
		}
	}
	// us-east-1: g4dn ×2, g5, p5. lax: g4dn ×2. eu-west-2: g4dn ×2 (g5 has no Linux price).
	if len(offers) != 8 {
		t.Fatalf("want 8 offers, got %d: %v", len(offers), offers)
	}
}

func TestParse_NonNumericPriceSkipped(t *testing.T) {
	offers, complete, err := fetch(t, newSource(serveBody(t, fixture(t)), slog.New(slog.DiscardHandler)))
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	if _, ok := offers["aws:g5.xlarge:eu-west-2"]; ok {
		t.Fatal(`"N/A*" price must give no offer`)
	}
}

func TestParse_RegionCodes(t *testing.T) {
	offers, _, err := fetch(t, newSource(serveBody(t, fixture(t)), slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatal(err)
	}
	// The feed uses region codes. A Local Zone code is kept as is.
	lax := offers["aws:g4dn.xlarge:us-west-2-lax-1"]
	if lax.Region != "us-west-2-lax-1" || lax.Jurisdiction != offer.US {
		t.Fatalf("local zone: %+v", lax)
	}
	odd := strings.Replace(fixture(t), `"region": "eu-west-2"`, `"region": "Mars Central"`, 1)
	offers, _, err = fetch(t, newSource(serveBody(t, odd), slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := offers["aws:g4dn.xlarge:Mars Central"]; !ok || o.Region != "Mars Central" || o.Jurisdiction != offer.Other {
		t.Fatalf("unknown region name: %+v %v", o, ok)
	}
}

func TestParse_MalformedFeed(t *testing.T) {
	for name, body := range map[string]string{
		"no callback":  `{"vers":0.01,"config":{"regions":[]}}`,
		"invalid json": `callback({"vers":0.01,"config":{"regions":[}});`,
		"no regions":   `callback({"vers":0.01,"config":{}});`,
		"empty":        ``,
	} {
		_, complete, err := fetch(t, newSource(serveBody(t, body), slog.New(slog.DiscardHandler)))
		if err == nil || complete {
			t.Errorf("%s: err=%v complete=%v", name, err, complete)
		}
	}
}

func TestParse_UnknownGPUSizeIgnored(t *testing.T) {
	var buf bytes.Buffer
	src := newSource(serveBody(t, fixture(t)), slog.New(slog.NewTextHandler(&buf, nil)))
	for range 2 {
		offers, _, err := fetch(t, src)
		if err != nil {
			t.Fatal(err)
		}
		for key := range offers {
			if strings.Contains(key, "p6-b200") {
				t.Fatalf("unknown GPU size listed: %s", key)
			}
		}
	}
	if n := strings.Count(buf.String(), "p6-b200.48xlarge"); n != 1 {
		t.Fatalf("want the unknown size logged once, got %d:\n%s", n, buf.String())
	}
}

func TestFetch_HTTPErrorIsIncomplete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	_, complete, err := fetch(t, newSource(srv, slog.New(slog.DiscardHandler)))
	if err == nil || complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
}
