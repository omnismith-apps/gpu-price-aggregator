package vast_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source/vast"
)

type bundle = map[string]any

func load(t *testing.T, file string) []bundle {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + file) //nolint:gosec // a fixed test fixture
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Offers []bundle `json:"offers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Offers
}

// query is the decoded q parameter of one request.
type query map[string]any

// f returns the filter on one field, or nil.
func (q query) f(field string) map[string]any {
	m, _ := q[field].(map[string]any)
	return m
}

// fakeVast answers every request with answer(q) and records the queries.
type fakeVast struct {
	mu      sync.Mutex
	queries []query
	auth    []string
	srv     *httptest.Server
}

func newFake(t *testing.T, answer func(q query) []bundle) *fakeVast {
	t.Helper()
	f := &fakeVast{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/bundles/" {
			http.Error(w, "bad route", http.StatusNotFound)
			return
		}
		var q query
		if err := json.Unmarshal([]byte(r.URL.Query().Get("q")), &q); err != nil {
			http.Error(w, "bad q", http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.queries = append(f.queries, q)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		offers := answer(q)
		if offers == nil {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offers": offers, "truncated": false})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func fetch(t *testing.T, f *fakeVast) (map[string]offer.Offer, bool, error) {
	t.Helper()
	src := vast.New("secret-key", f.srv.Client(), f.srv.URL)
	res, err := src.Fetch(context.Background())
	byKey := map[string]offer.Offer{}
	for _, o := range res.Offers {
		if _, dup := byKey[o.Key]; dup {
			t.Fatalf("duplicate key %s", o.Key)
		}
		byKey[o.Key] = o
	}
	return byKey, res.Complete, err
}

func TestParse_GroupsAsksPerMachineAndCount(t *testing.T) {
	fx := load(t, "bundles.json")
	f := newFake(t, func(query) []bundle { return fx })
	offers, complete, err := fetch(t, f)
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	if len(offers) != len(fx)-1 {
		t.Fatalf("want %d offers (2 asks grouped), got %d", len(fx)-1, len(offers))
	}
	o, ok := offers["vast:152091:2"]
	if !ok {
		t.Fatalf("missing vast:152091:2: %v", offers)
	}
	if math.Abs(o.PricePerHourUSD-0.7481481481481482) > 1e-12 || o.AvailableUnits != 2 || !o.HasUnits || o.GPUCount != 2 {
		t.Fatalf("grouped offer: %+v", o)
	}
	if single := offers["vast:114069:1"]; single.AvailableUnits != 1 || !single.HasUnits {
		t.Fatalf("single ask: %+v", single)
	}
}

func TestParse_Fields(t *testing.T) {
	fx := load(t, "bundles.json")
	f := newFake(t, func(query) []bundle { return fx })
	offers, _, err := fetch(t, f)
	if err != nil {
		t.Fatal(err)
	}
	o := offers["vast:114069:1"]
	want := offer.Offer{
		Provider: "vast", Key: "vast:114069:1", SourceGPUName: "RTX 5090", Region: "California, US",
		GPUCount: 1, VRAMPerGPUGB: 31.8, Jurisdiction: offer.US, Billing: offer.OnDemand,
		Available: true, AvailableUnits: 1, HasUnits: true,
	}
	got := o
	got.VCPU, got.RAMGB, got.DiskGB, got.PricePerHourUSD = 0, 0, 0, 0
	if got != want {
		t.Fatalf("offer:\n got %+v\nwant %+v", got, want)
	}
	if o.VCPU <= 0 || o.RAMGB <= 0 || o.DiskGB <= 0 || o.PricePerHourUSD <= 0 {
		t.Fatalf("hardware and price must be set: %+v", o)
	}
	if lv := offers["vast:152091:2"]; lv.Jurisdiction != offer.EU || lv.Region != "Latvia, LV" {
		t.Fatalf("Latvia: %+v", lv)
	}
}

func TestFetch_SplitsWhenTruncated(t *testing.T) {
	full := load(t, "bundles_512.json")
	small := load(t, "bundles.json")
	f := newFake(t, func(q query) []bundle {
		name := q.f("gpu_name")
		switch {
		case name == nil:
			return full
		case name["eq"] == "RTX 4090":
			return full[:300]
		case name["notin"] != nil:
			return small
		}
		return []bundle{}
	})
	offers, complete, err := fetch(t, f)
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	// The union of all queries: the 512 of the open query (the 300 of the
	// per-name query are among them) and the other names, 2 asks grouped.
	if want := len(full) + len(small) - 1; len(offers) != want {
		t.Fatalf("want %d offers, got %d", want, len(offers))
	}
	var eq, notin bool
	for _, q := range f.queries {
		if q.f("gpu_name")["eq"] == "RTX 4090" {
			eq = true
		}
		if names, _ := q.f("gpu_name")["notin"].([]any); len(names) == 1 && names[0] == "RTX 4090" {
			notin = true
		}
		if q.f("rentable")["eq"] != true || q.f("rented")["eq"] != false {
			t.Fatalf("query lost its base filter: %v", q)
		}
	}
	if !eq || !notin {
		t.Fatalf("want a per-name query and a query for the other names: %v", f.queries)
	}
}

func TestFetch_StillAt512IsIncomplete(t *testing.T) {
	full := load(t, "bundles_512.json")
	f := newFake(t, func(q query) []bundle {
		if q.f("gpu_name")["notin"] != nil {
			return []bundle{}
		}
		return full
	})
	offers, complete, err := fetch(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if complete {
		t.Fatal("a per-name query at 512 must make the result incomplete")
	}
	if len(offers) != 512 {
		t.Fatalf("offers must be kept: %d", len(offers))
	}
}

func TestFetch_HTTPErrorIsIncomplete(t *testing.T) {
	f := newFake(t, func(query) []bundle { return nil })
	_, complete, err := fetch(t, f)
	if err == nil || complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
}

func TestFetch_SendsBearerKey(t *testing.T) {
	fx := load(t, "bundles.json")
	f := newFake(t, func(query) []bundle { return fx })
	if _, _, err := fetch(t, f); err != nil {
		t.Fatal(err)
	}
	if len(f.auth) == 0 || f.auth[0] != "Bearer secret-key" {
		t.Fatalf("authorization: %v", f.auth)
	}
}
