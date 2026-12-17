package catalog

import (
	"strings"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
)

// euMembers are the ISO 3166-1 alpha-2 codes of the 27 EU member states.
var euMembers = map[string]bool{
	"AT": true, "BE": true, "BG": true, "HR": true, "CY": true, "CZ": true, "DK": true,
	"EE": true, "FI": true, "FR": true, "DE": true, "GR": true, "HU": true, "IE": true,
	"IT": true, "LV": true, "LT": true, "LU": true, "MT": true, "NL": true, "PL": true,
	"PT": true, "RO": true, "SK": true, "SI": true, "ES": true, "SE": true,
}

// JurisdictionFromCountry maps an ISO 3166-1 alpha-2 country code to a jurisdiction.
func JurisdictionFromCountry(code string) offer.Jurisdiction {
	code = strings.ToUpper(strings.TrimSpace(code))
	switch {
	case code == "US":
		return offer.US
	case code == "GB":
		return offer.UK
	case euMembers[code]:
		return offer.EU
	}
	return offer.Other
}

// awsNonEU are the eu-* regions that are not in the EU or the UK.
var awsNonEU = map[string]bool{
	"eu-central-2": true, // Zurich, Switzerland
}

// JurisdictionFromAWSRegion maps an AWS region code to a jurisdiction.
func JurisdictionFromAWSRegion(region string) offer.Jurisdiction {
	region = strings.ToLower(strings.TrimSpace(region))
	switch {
	case strings.HasPrefix(region, "us-"):
		return offer.US
	case region == "eu-west-2":
		return offer.UK
	case strings.HasPrefix(region, "eu-") && !awsNonEU[region]:
		return offer.EU
	}
	return offer.Other
}
