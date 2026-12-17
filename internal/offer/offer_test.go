package offer_test

import (
	"math"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
)

func valid() offer.Offer {
	return offer.Offer{
		Provider: "vast", Key: "vast:1:8", SourceGPUName: "H100 SXM", Region: "California, US",
		GPUCount: 8, PricePerHourUSD: 16, Jurisdiction: offer.US, Billing: offer.OnDemand, Available: true,
	}
}

func TestValidate_RejectsBadOffers(t *testing.T) {
	if err := valid().Validate(); err != nil {
		t.Fatalf("valid offer: %v", err)
	}
	for name, mutate := range map[string]func(*offer.Offer){
		"gpu count 0":    func(o *offer.Offer) { o.GPUCount = 0 },
		"gpu count -1":   func(o *offer.Offer) { o.GPUCount = -1 },
		"price 0":        func(o *offer.Offer) { o.PricePerHourUSD = 0 },
		"price negative": func(o *offer.Offer) { o.PricePerHourUSD = -1 },
		"price NaN":      func(o *offer.Offer) { o.PricePerHourUSD = math.NaN() },
		"price infinite": func(o *offer.Offer) { o.PricePerHourUSD = math.Inf(1) },
		"empty key":      func(o *offer.Offer) { o.Key = "" },
		"empty billing":  func(o *offer.Offer) { o.Billing = "" },
		"empty provider": func(o *offer.Offer) { o.Provider = "" },
	} {
		o := valid()
		mutate(&o)
		if err := o.Validate(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestPricePerGPUHour(t *testing.T) {
	if got := valid().PricePerGPUHour(); got != 2.0 {
		t.Fatalf("got %v, want 2", got)
	}
}
