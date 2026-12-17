package catalog_test

import (
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
)

func TestJurisdictionFromCountry(t *testing.T) {
	for code, want := range map[string]offer.Jurisdiction{
		"US": offer.US, "us": offer.US, "DE": offer.EU, "FR": offer.EU, "SE": offer.EU, "GB": offer.UK,
		"CH": offer.Other, "NO": offer.Other, "": offer.Other, "XX": offer.Other,
	} {
		if got := catalog.JurisdictionFromCountry(code); got != want {
			t.Errorf("%q: got %s, want %s", code, got, want)
		}
	}
}

func TestJurisdictionFromAWSRegion(t *testing.T) {
	for region, want := range map[string]offer.Jurisdiction{
		"us-east-1": offer.US, "us-gov-west-1": offer.US, "eu-central-1": offer.EU, "eu-west-1": offer.EU,
		"eu-north-1": offer.EU, "eu-south-2": offer.EU, "eu-west-2": offer.UK, "eu-central-2": offer.Other,
		"ap-south-1": offer.Other, "ca-central-1": offer.Other, "": offer.Other,
	} {
		if got := catalog.JurisdictionFromAWSRegion(region); got != want {
			t.Errorf("%q: got %s, want %s", region, got, want)
		}
	}
}
