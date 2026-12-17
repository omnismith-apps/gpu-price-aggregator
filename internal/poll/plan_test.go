package poll_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/poll"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

const refresh = 6 * time.Hour

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func model(o offer.Offer) catalog.GPUModel {
	if m, ok := catalog.LookupGPU(o.SourceGPUName); ok {
		return m
	}
	return catalog.UnknownGPU(o.SourceGPUName)
}

func vastOffer(key string, price float64) offer.Offer {
	return offer.Offer{
		Provider: "vast", Key: key, SourceGPUName: "RTX 5090", Region: "California, US",
		GPUCount: 1, VRAMPerGPUGB: 31.8, VCPU: 16, RAMGB: 64, DiskGB: 500, PricePerHourUSD: price,
		Jurisdiction: offer.US, Billing: offer.OnDemand, Available: true, AvailableUnits: 1, HasUnits: true,
	}
}

func result(complete bool, offers ...offer.Offer) source.Result {
	return source.Result{Offers: offers, Complete: complete}
}

// seed puts the dims of o into st as written at the given time.
func seed(st *poll.State, o offer.Offer, written time.Time) {
	st.Put(o.Key, poll.Record{EntityID: "id-" + o.Key, Dims: poll.DimsOf(o, model(o)), LastSeenWritten: written})
}

func keysOf(us []poll.PendingUpsert) []string {
	var out []string
	for _, u := range us {
		out = append(out, u.Key)
	}
	return out
}

func TestDimsOf(t *testing.T) {
	o := vastOffer("vast:1:1", 0.61926)
	o.GPUCount = 2
	d := poll.DimsOf(o, model(o))
	want := poll.Dims{
		Name: "Vast.ai RTX 5090 x2 California, US On-demand", Provider: "vast", GPUModel: "rtx-5090",
		Region: "California, US", SourceGPUName: "RTX 5090", Jurisdiction: offer.US, Billing: offer.OnDemand,
		GPUCount: 2, VRAMPerGPUGB: 31.8, TotalVRAMGB: 63.6, VCPU: 16, RAMGB: 64, DiskGB: 500,
		PricePerGPUHourCurrent: 0.3096, Listed: true,
	}
	if d != want {
		t.Fatalf("dims:\n got %+v\nwant %+v", d, want)
	}
}

func TestPlan_NewOfferUpsertedWithMetrics(t *testing.T) {
	st := poll.NewState()
	ch := poll.Plan(st, "vast", result(true, vastOffer("vast:1:1", 0.5)), model, now, refresh)
	if len(ch.Upserts) != 1 || !ch.Upserts[0].WriteLastSeen || ch.Upserts[0].Key != "vast:1:1" || !ch.Upserts[0].Dims.Listed {
		t.Fatalf("upserts: %+v", ch.Upserts)
	}
	if len(ch.Metrics) != 1 || ch.Metrics[0].Key != "vast:1:1" {
		t.Fatalf("metrics: %+v", ch.Metrics)
	}
	if _, ok := st.Get("vast:1:1"); ok {
		t.Fatal("Plan must not change the state")
	}
}

func TestPlan_UnchangedOfferOnlyMetrics(t *testing.T) {
	st := poll.NewState()
	o := vastOffer("vast:1:1", 0.5)
	seed(st, o, now.Add(-time.Hour))
	ch := poll.Plan(st, "vast", result(true, o), model, now, refresh)
	if len(ch.Upserts) != 0 || len(ch.Metrics) != 1 || len(ch.Delist) != 0 {
		t.Fatalf("changes: %+v", ch)
	}
}

func TestPlan_PriceChangeBelowRoundingIgnored(t *testing.T) {
	st := poll.NewState()
	seed(st, vastOffer("vast:1:1", 0.5), now.Add(-time.Hour))
	ch := poll.Plan(st, "vast", result(true, vastOffer("vast:1:1", 0.50001)), model, now, refresh)
	if len(ch.Upserts) != 0 {
		t.Fatalf("upserts: %+v", ch.Upserts)
	}
}

func TestPlan_PriceChangeUpserted(t *testing.T) {
	st := poll.NewState()
	seed(st, vastOffer("vast:1:1", 0.5), now.Add(-time.Hour))
	ch := poll.Plan(st, "vast", result(true, vastOffer("vast:1:1", 0.51)), model, now, refresh)
	if len(ch.Upserts) != 1 || !ch.Upserts[0].WriteLastSeen || ch.Upserts[0].Dims.PricePerGPUHourCurrent != 0.51 {
		t.Fatalf("upserts: %+v", ch.Upserts)
	}
}

func TestPlan_LastSeenRefreshedAfter6h(t *testing.T) {
	st := poll.NewState()
	o := vastOffer("vast:1:1", 0.5)
	seed(st, o, now.Add(-7*time.Hour))
	ch := poll.Plan(st, "vast", result(true, o), model, now, refresh)
	if len(ch.Upserts) != 1 || !ch.Upserts[0].WriteLastSeen {
		t.Fatalf("upserts: %+v", ch.Upserts)
	}
}

func TestPlan_DelistOnlyWhenComplete(t *testing.T) {
	st := poll.NewState()
	a, b := vastOffer("vast:A:1", 0.5), vastOffer("vast:B:1", 0.5)
	seed(st, a, now.Add(-time.Hour))
	seed(st, b, now.Add(-time.Hour))
	ch := poll.Plan(st, "vast", result(true, b), model, now, refresh)
	if !reflect.DeepEqual(ch.Delist, []string{"vast:A:1"}) {
		t.Fatalf("complete: delist %v", ch.Delist)
	}
	ch = poll.Plan(st, "vast", result(false, b), model, now, refresh)
	if len(ch.Delist) != 0 {
		t.Fatalf("incomplete: delist %v", ch.Delist)
	}
}

func TestPlan_EmptyCompleteResultDelistsNothing(t *testing.T) {
	st := poll.NewState()
	for _, k := range []string{"vast:A:1", "vast:B:1", "vast:C:1"} {
		seed(st, vastOffer(k, 0.5), now.Add(-time.Hour))
	}
	ch := poll.Plan(st, "vast", result(true), model, now, refresh)
	if len(ch.Delist) != 0 || len(ch.Upserts) != 0 || len(ch.Metrics) != 0 {
		t.Fatalf("changes: %+v", ch)
	}
	// Only invalid offers is the same as no offers.
	bad := vastOffer("vast:D:1", 0)
	ch = poll.Plan(st, "vast", result(true, bad), model, now, refresh)
	if len(ch.Delist) != 0 {
		t.Fatalf("only invalid offers: delist %v", ch.Delist)
	}
}

func TestPlan_DelistedOfferGetsNoMetrics(t *testing.T) {
	st := poll.NewState()
	a, b := vastOffer("vast:A:1", 0.5), vastOffer("vast:B:1", 0.5)
	seed(st, b, now.Add(-time.Hour))
	rec := poll.Record{EntityID: "id-A", Dims: poll.DimsOf(a, model(a)), LastSeenWritten: now.Add(-time.Hour)}
	rec.Dims.Listed = false
	st.Put(a.Key, rec)
	ch := poll.Plan(st, "vast", result(true, b), model, now, refresh)
	if len(ch.Delist) != 0 {
		t.Fatalf("delisted again: %v", ch.Delist)
	}
	for _, m := range ch.Metrics {
		if m.Key == a.Key {
			t.Fatal("a delisted offer gets no metric")
		}
	}
}

func TestPlan_RelistedOfferUpserted(t *testing.T) {
	st := poll.NewState()
	a := vastOffer("vast:A:1", 0.5)
	rec := poll.Record{EntityID: "id-A", Dims: poll.DimsOf(a, model(a)), LastSeenWritten: now.Add(-time.Hour)}
	rec.Dims.Listed = false
	st.Put(a.Key, rec)
	ch := poll.Plan(st, "vast", result(true, a), model, now, refresh)
	if len(ch.Upserts) != 1 || !ch.Upserts[0].Dims.Listed || len(ch.Metrics) != 1 {
		t.Fatalf("changes: %+v", ch)
	}
}

func TestPlan_OtherProviderUntouched(t *testing.T) {
	st := poll.NewState()
	aws := offer.Offer{
		Provider: "aws", Key: "aws:g4dn.xlarge:us-east-1", SourceGPUName: "T4", Region: "us-east-1",
		GPUCount: 1, PricePerHourUSD: 0.22, Jurisdiction: offer.US, Billing: offer.Spot, Available: true,
	}
	seed(st, aws, now.Add(-time.Hour))
	seed(st, vastOffer("vast:A:1", 0.5), now.Add(-time.Hour))
	ch := poll.Plan(st, "vast", result(true, vastOffer("vast:B:1", 0.5)), model, now, refresh)
	if !reflect.DeepEqual(ch.Delist, []string{"vast:A:1"}) {
		t.Fatalf("delist: %v", ch.Delist)
	}
	if got := st.KeysOf("aws"); !reflect.DeepEqual(got, []string{"aws:g4dn.xlarge:us-east-1"}) {
		t.Fatalf("KeysOf(aws): %v", got)
	}
}

func TestPlan_InvalidOfferSkipped(t *testing.T) {
	st := poll.NewState()
	bad := vastOffer("vast:X:1", 0.5)
	bad.GPUCount = 0
	ch := poll.Plan(st, "vast", result(true, bad, vastOffer("vast:Y:1", 0.5)), model, now, refresh)
	if got := keysOf(ch.Upserts); !reflect.DeepEqual(got, []string{"vast:Y:1"}) {
		t.Fatalf("upserts: %v", got)
	}
	if len(ch.Metrics) != 1 || ch.Metrics[0].Key != "vast:Y:1" {
		t.Fatalf("metrics: %+v", ch.Metrics)
	}
	if len(ch.Skipped) != 1 {
		t.Fatalf("skipped: %v", ch.Skipped)
	}
}

func TestPlan_DuplicateKeySkipped(t *testing.T) {
	st := poll.NewState()
	ch := poll.Plan(st, "vast", result(true, vastOffer("vast:Y:1", 0.5), vastOffer("vast:Y:1", 0.7)), model, now, refresh)
	if len(ch.Upserts) != 1 || len(ch.Metrics) != 1 || len(ch.Skipped) != 1 {
		t.Fatalf("changes: %+v", ch)
	}
}
