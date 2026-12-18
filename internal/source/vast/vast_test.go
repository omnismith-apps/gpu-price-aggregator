package vast_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
		if len(offers) == 1 && offers[0]["status"] == 429 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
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
	src := vast.New("secret-key", f.srv.Client(), f.srv.URL).WithPace(0)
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

// pool is a fake Vast.ai index: it applies the gpu_name filter (eq, in or
// notin) and returns at most 512 offers, as the real API does.
func pool(offers []bundle) func(q query) []bundle {
	return func(q query) []bundle {
		f := q.f("gpu_name")
		match := func(name string) bool {
			if f == nil {
				return true
			}
			if eq, ok := f["eq"]; ok {
				return name == eq
			}
			list, in := f["in"].([]any)
			if !in {
				list, _ = f["notin"].([]any)
			}
			found := false
			for _, n := range list {
				if n == name {
					found = true
				}
			}
			return found == in
		}
		out := []bundle{}
		for _, o := range offers {
			if match(o["gpu_name"].(string)) && len(out) < 512 {
				out = append(out, o)
			}
		}
		return out
	}
}

// synthetic makes n offers of one GPU name with ids and machines from base.
func synthetic(name string, n, base int) []bundle {
	out := make([]bundle, n)
	for i := range out {
		out[i] = bundle{
			"id": float64(base + i), "machine_id": float64(base + i), "num_gpus": float64(1), "gpu_name": name,
			"gpu_ram": float64(24564), "cpu_cores_effective": float64(16), "cpu_ram": float64(64000),
			"disk_space": float64(500), "dph_total": 0.3, "geolocation": "Texas, US",
		}
	}
	return out
}

func TestFetch_SplitsWhenTruncated(t *testing.T) {
	small := load(t, "bundles.json")
	all := append(append(synthetic("RTX 4090", 300, 1_000_000), synthetic("RTX 3090", 300, 2_000_000)...), small...)
	f := newFake(t, pool(all))
	offers, complete, err := fetch(t, f)
	if err != nil || !complete {
		t.Fatalf("err=%v complete=%v", err, complete)
	}
	if want := 600 + len(small) - 1; len(offers) != want {
		t.Fatalf("want %d offers (2 asks grouped), got %d", want, len(offers))
	}
	var notin bool
	for _, q := range f.queries {
		if names, _ := q.f("gpu_name")["notin"].([]any); len(names) == 2 {
			notin = true
		}
		if q.f("rentable")["eq"] != true || q.f("rented")["eq"] != false {
			t.Fatalf("query lost its base filter: %v", q)
		}
	}
	if !notin {
		t.Fatalf("want a query for the other names: %v", f.queries)
	}
	if len(f.queries) > 6 {
		t.Fatalf("want few queries, got %d", len(f.queries))
	}
}

// Many GPU names: the source queries groups of names, not one name at a time.
func TestFetch_SplitGroupsNames(t *testing.T) {
	var all []bundle
	for i := range 40 {
		all = append(all, synthetic(fmt.Sprintf("GPU %02d", i), 20, 1_000_000*(i+1))...)
	}
	f := newFake(t, pool(all))
	offers, complete, err := fetch(t, f)
	if err != nil || !complete || len(offers) != 800 {
		t.Fatalf("err=%v complete=%v offers=%d", err, complete, len(offers))
	}
	if len(f.queries) > 12 {
		t.Fatalf("want at most 12 queries, got %d", len(f.queries))
	}
}

func TestFetch_StillAt512IsIncomplete(t *testing.T) {
	f := newFake(t, pool(append(load(t, "bundles_512.json"), synthetic("RTX 4090", 100, 3_000_000)...)))
	offers, complete, err := fetch(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if complete {
		t.Fatal("a one-name query at 512 must make the result incomplete")
	}
	if len(offers) != 512 {
		t.Fatalf("offers must be kept: %d", len(offers))
	}
}

func TestFetch_RetriesOn429(t *testing.T) {
	fx := load(t, "bundles.json")
	var calls int
	f := newFake(t, func(query) []bundle {
		calls++
		if calls == 1 {
			return []bundle{{"status": 429}}
		}
		return fx
	})
	offers, complete, err := fetch(t, f)
	if err != nil || !complete || len(offers) != len(fx)-1 {
		t.Fatalf("err=%v complete=%v offers=%d", err, complete, len(offers))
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

const quotaBody = `{"error":"search_quota_exceeded","msg":"Daily search row quota exhausted","limit":20000,"remaining":0}`

// quotaServer answers 429 with the quota body and the given headers. It
// counts the requests.
func quotaServer(t *testing.T, headers map[string]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(quotaBody))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func TestQuota_NoRetryAndBlocksLaterFetches(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour)
	srv, n := quotaServer(t, map[string]string{
		"X-Ratelimit-Remaining": "0", "X-Ratelimit-Reset": strconv.FormatInt(reset.Unix(), 10), "Retry-After": "8223",
	})
	clock := now
	src := vast.New("k", srv.Client(), srv.URL).WithPace(0).WithClock(func() time.Time { return clock })
	res, err := src.Fetch(context.Background())
	if !errors.Is(err, vast.ErrQuotaExhausted) || res.Complete {
		t.Fatalf("err=%v complete=%v", err, res.Complete)
	}
	if !strings.Contains(err.Error(), "2026-12-18 12:00:00 UTC") {
		t.Fatalf("message must give the reset time: %v", err)
	}
	if n.Load() != 1 {
		t.Fatalf("want 1 request, got %d", n.Load())
	}
	clock = now.Add(time.Hour)
	if _, err := src.Fetch(context.Background()); !errors.Is(err, vast.ErrQuotaExhausted) {
		t.Fatalf("err=%v", err)
	}
	if n.Load() != 1 {
		t.Fatalf("no request before the reset time, got %d", n.Load())
	}
	clock = reset.Add(time.Second)
	if _, err := src.Fetch(context.Background()); !errors.Is(err, vast.ErrQuotaExhausted) {
		t.Fatalf("err=%v", err)
	}
	if n.Load() != 2 {
		t.Fatalf("a request after the reset time, got %d", n.Load())
	}
}

func TestQuota_ResetSources(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"x-ratelimit-reset", map[string]string{"X-Ratelimit-Reset": strconv.FormatInt(now.Add(time.Hour).Unix(), 10), "Retry-After": "7200"}, "2026-12-18 11:00:00 UTC"},
		{"retry-after", map[string]string{"Retry-After": "8223"}, "2026-12-18 12:17:03 UTC"},
		{"next midnight", nil, "2026-12-19 00:00:00 UTC"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := quotaServer(t, tc.headers)
			src := vast.New("k", srv.Client(), srv.URL).WithPace(0).WithClock(func() time.Time { return now })
			_, err := src.Fetch(context.Background())
			if !errors.Is(err, vast.ErrQuotaExhausted) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want reset %s, got %v", tc.want, err)
			}
		})
	}
}

func TestQuota_Other429StillRetries(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "0")
		http.Error(w, `{"error":"slow_down"}`, http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	src := vast.New("k", srv.Client(), srv.URL).WithPace(0)
	_, err := src.Fetch(context.Background())
	if err == nil || errors.Is(err, vast.ErrQuotaExhausted) {
		t.Fatalf("err=%v", err)
	}
	if n.Load() != 5 {
		t.Fatalf("want 1 try and 4 retries, got %d", n.Load())
	}
	if _, err := src.Fetch(context.Background()); errors.Is(err, vast.ErrQuotaExhausted) || n.Load() != 10 {
		t.Fatalf("a plain 429 must not block later fetches: err=%v n=%d", err, n.Load())
	}
}

// countRows wraps an answer function and counts the rows that it returns.
func countRows(answer func(q query) []bundle, rows *int) func(q query) []bundle {
	return func(q query) []bundle {
		out := answer(q)
		*rows += len(out)
		return out
	}
}

func manyNames() []bundle {
	var all []bundle
	for i := range 40 {
		all = append(all, synthetic(fmt.Sprintf("GPU %02d", i), 20, 1_000_000*(i+1))...)
	}
	return all
}

func TestFetch_SecondFetchUsesCounts(t *testing.T) {
	var rows int
	f := newFake(t, countRows(pool(manyNames()), &rows))
	src := vast.New("k", f.srv.Client(), f.srv.URL).WithPace(0)
	first, err := src.Fetch(context.Background())
	if err != nil || !first.Complete {
		t.Fatalf("err=%v complete=%v", err, first.Complete)
	}
	firstRows, firstQueries := rows, len(f.queries)
	if f.queries[0].f("gpu_name") != nil {
		t.Fatal("the first fetch must start with the open query")
	}
	rows, f.queries = 0, nil
	second, err := src.Fetch(context.Background())
	if err != nil || !second.Complete {
		t.Fatalf("err=%v complete=%v", err, second.Complete)
	}
	for _, q := range f.queries {
		if q.f("gpu_name") == nil {
			t.Fatalf("the second fetch must skip the open query: %v", f.queries)
		}
	}
	if rows >= firstRows || len(f.queries) > firstQueries {
		t.Fatalf("want fewer rows: first %d, second %d; queries %d, %d", firstRows, rows, firstQueries, len(f.queries))
	}
	// 40 names of 20 rows: groups of 20 names, then one "notin" query.
	if len(f.queries) != 3 {
		t.Fatalf("want 2 groups and 1 notin query, got %d", len(f.queries))
	}
	if len(second.Offers) != len(first.Offers) {
		t.Fatalf("offers: %d then %d", len(first.Offers), len(second.Offers))
	}
	for i := range first.Offers {
		if first.Offers[i] != second.Offers[i] {
			t.Fatalf("offer %d differs: %+v vs %+v", i, first.Offers[i], second.Offers[i])
		}
	}
}

// A remembered group that is now at the limit uses the split.
func TestFetch_GroupAtLimitFallsBackToSplit(t *testing.T) {
	all := append(synthetic("RTX 4090", 100, 1_000_000), synthetic("RTX 3090", 100, 2_000_000)...)
	f := newFake(t, func(q query) []bundle { return pool(all)(q) })
	src := vast.New("k", f.srv.Client(), f.srv.URL).WithPace(0)
	if res, err := src.Fetch(context.Background()); err != nil || !res.Complete {
		t.Fatalf("err=%v complete=%v", err, res.Complete)
	}
	// Both names grow: the remembered group (200 rows) now returns 512 rows.
	all = append(synthetic("RTX 4090", 300, 1_000_000), synthetic("RTX 3090", 300, 2_000_000)...)
	f.queries = nil
	res, err := src.Fetch(context.Background())
	if err != nil || !res.Complete || len(res.Offers) != 600 {
		t.Fatalf("err=%v complete=%v offers=%d", err, res.Complete, len(res.Offers))
	}
	var singles int
	for _, q := range f.queries {
		if in, _ := q.f("gpu_name")["in"].([]any); len(in) == 1 {
			singles++
		}
	}
	if singles != 2 {
		t.Fatalf("want the group halved into 2 single-name queries: %v", f.queries)
	}
}

// A fetch with one GPU name at the limit is incomplete, but the next fetch
// still uses the counts and skips the open query.
func TestFetch_TruncatedFetchStillKeepsCounts(t *testing.T) {
	f := newFake(t, pool(append(load(t, "bundles_512.json"), synthetic("RTX 4090", 100, 3_000_000)...)))
	src := vast.New("k", f.srv.Client(), f.srv.URL).WithPace(0)
	if res, err := src.Fetch(context.Background()); err != nil || res.Complete {
		t.Fatalf("err=%v complete=%v", err, res.Complete)
	}
	f.queries = nil
	if _, err := src.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, q := range f.queries {
		if q.f("gpu_name") == nil {
			t.Fatalf("the second fetch must skip the open query: %v", f.queries)
		}
	}
}
