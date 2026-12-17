// Package offer defines one GPU offer as a source reports it, after parsing
// and before it is written to Omnismith.
package offer

import (
	"errors"
	"fmt"
	"math"
)

// Billing is the billing type of an offer. The values are the list options
// of the billing_type attribute.
type Billing string

// The billing types.
const (
	OnDemand      Billing = "On-demand"
	Spot          Billing = "Spot"
	Interruptible Billing = "Interruptible"
)

// Jurisdiction is the legal area of the offer's location. The values are the
// list options of the jurisdiction attribute.
type Jurisdiction string

// The jurisdictions.
const (
	US    Jurisdiction = "US"
	EU    Jurisdiction = "EU"
	UK    Jurisdiction = "UK"
	Other Jurisdiction = "Other"
)

// Offer is one offer of one source. A zero VCPU, RAMGB, DiskGB or
// VRAMPerGPUGB means "unknown", and the value is not written.
type Offer struct {
	// Provider is the provider key: vast, runpod, aws or vultr.
	Provider string
	// Key is the external key of the compute_offer record.
	Key           string
	SourceGPUName string
	Region        string

	GPUCount        int
	VRAMPerGPUGB    float64
	VCPU            float64
	RAMGB           float64
	DiskGB          float64
	PricePerHourUSD float64

	Jurisdiction Jurisdiction
	Billing      Billing
	Available    bool
	// AvailableUnits is the number of free units. It is valid only when HasUnits is true.
	AvailableUnits int
	HasUnits       bool
}

// PricePerGPUHour is the price per hour divided by the GPU count. Call it
// only on an offer that Validate accepts.
func (o Offer) PricePerGPUHour() float64 {
	return o.PricePerHourUSD / float64(o.GPUCount)
}

// Validate returns an error when the offer cannot be written.
func (o Offer) Validate() error {
	var errs []error
	if o.Provider == "" {
		errs = append(errs, errors.New("provider is empty"))
	}
	if o.Key == "" {
		errs = append(errs, errors.New("key is empty"))
	}
	if o.GPUCount < 1 {
		errs = append(errs, fmt.Errorf("gpu count %d is less than 1", o.GPUCount))
	}
	if math.IsNaN(o.PricePerHourUSD) || math.IsInf(o.PricePerHourUSD, 0) || o.PricePerHourUSD <= 0 {
		errs = append(errs, fmt.Errorf("price per hour %v is not a positive number", o.PricePerHourUSD))
	}
	if o.Billing == "" {
		errs = append(errs, errors.New("billing type is empty"))
	}
	if len(errs) > 0 {
		return fmt.Errorf("offer %q: %w", o.Key, errors.Join(errs...))
	}
	return nil
}
