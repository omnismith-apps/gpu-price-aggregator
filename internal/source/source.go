// Package source defines what a price source returns.
package source

import (
	"context"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
)

// Result is the outcome of one fetch. Complete is true only when every
// request succeeded, every response parsed and no query was truncated. Only
// a complete result can delist offers.
type Result struct {
	Offers   []offer.Offer
	Complete bool
}

// Source fetches the current offers of one provider.
type Source interface {
	// Name is the provider key: vast, runpod, aws or vultr.
	Name() string
	// Fetch returns the current offers. On error, Complete is false. The
	// offers that were fetched before the error are kept.
	Fetch(ctx context.Context) (Result, error)
}
