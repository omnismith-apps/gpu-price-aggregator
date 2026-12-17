package poll

import (
	"fmt"
	"math"
	"time"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// Dims are the dimension values of one compute_offer record. Two Dims are
// equal with == when no written value changes. Prices are rounded to 4
// decimal places, so a smaller change is not a change.
type Dims struct {
	Name, Provider, GPUModel, Region, SourceGPUName string
	Jurisdiction                                    offer.Jurisdiction
	Billing                                         offer.Billing
	GPUCount                                        int
	VRAMPerGPUGB, TotalVRAMGB, VCPU, RAMGB, DiskGB  float64
	PricePerGPUHourCurrent                          float64
	Listed                                          bool
}

// providerNames are the display names of the providers.
var providerNames = map[string]string{
	"vast":   "Vast.ai",
	"runpod": "RunPod",
	"aws":    "AWS",
	"vultr":  "Vultr",
}

// ProviderName returns the display name of a provider key.
func ProviderName(provider string) string {
	if n, ok := providerNames[provider]; ok {
		return n
	}
	return provider
}

// DimsOf returns the dimensions of a listed offer whose GPU model is m.
// Call it only on an offer that Validate accepts.
func DimsOf(o offer.Offer, m catalog.GPUModel) Dims {
	return Dims{
		Name:                   fmt.Sprintf("%s %s x%d %s %s", ProviderName(o.Provider), m.Name, o.GPUCount, o.Region, o.Billing),
		Provider:               o.Provider,
		GPUModel:               m.Slug,
		Region:                 o.Region,
		SourceGPUName:          o.SourceGPUName,
		Jurisdiction:           o.Jurisdiction,
		Billing:                o.Billing,
		GPUCount:               o.GPUCount,
		VRAMPerGPUGB:           round4(o.VRAMPerGPUGB),
		TotalVRAMGB:            round4(o.VRAMPerGPUGB * float64(o.GPUCount)),
		VCPU:                   round4(o.VCPU),
		RAMGB:                  round4(o.RAMGB),
		DiskGB:                 round4(o.DiskGB),
		PricePerGPUHourCurrent: round4(o.PricePerGPUHour()),
		Listed:                 true,
	}
}

// PendingUpsert is one compute_offer record to write.
type PendingUpsert struct {
	Key           string
	Dims          Dims
	WriteLastSeen bool
}

// Changes are the writes of one poll of one source.
type Changes struct {
	// Upserts are the new and changed records.
	Upserts []PendingUpsert
	// Metrics are the offers that get metric observations: every valid offer of the poll.
	Metrics []offer.Offer
	// Delist are the keys of listed records that the complete poll did not return.
	Delist []string
	// Skipped are the offers that were not used, with the reason.
	Skipped []error
}

// Plan computes the writes of one poll. It does not change st: the runner
// updates st after each successful write. A record is delisted only when
// res is complete and has at least one valid offer, so a failed or empty
// fetch never delists.
func Plan(st *State, provider string, res source.Result, gpuModel func(offer.Offer) catalog.GPUModel, now time.Time, lastSeenRefresh time.Duration) Changes {
	var ch Changes
	seen := map[string]bool{}
	for _, o := range res.Offers {
		if err := o.Validate(); err != nil {
			ch.Skipped = append(ch.Skipped, err)
			continue
		}
		if o.Provider != provider {
			ch.Skipped = append(ch.Skipped, fmt.Errorf("offer %q: provider %q in a %q result", o.Key, o.Provider, provider))
			continue
		}
		if seen[o.Key] {
			ch.Skipped = append(ch.Skipped, fmt.Errorf("offer %q: duplicate key in one result", o.Key))
			continue
		}
		seen[o.Key] = true
		dims := DimsOf(o, gpuModel(o))
		rec, ok := st.Get(o.Key)
		if !ok || rec.Dims != dims || now.Sub(rec.LastSeenWritten) >= lastSeenRefresh {
			ch.Upserts = append(ch.Upserts, PendingUpsert{Key: o.Key, Dims: dims, WriteLastSeen: true})
		}
		ch.Metrics = append(ch.Metrics, o)
	}
	if !res.Complete || len(seen) == 0 {
		return ch
	}
	for _, key := range st.KeysOf(provider) {
		if seen[key] {
			continue
		}
		if rec, ok := st.Get(key); ok && rec.Dims.Listed {
			ch.Delist = append(ch.Delist, key)
		}
	}
	return ch
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }
