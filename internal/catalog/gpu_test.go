package catalog_test

import (
	"regexp"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
)

func TestLookupGPU(t *testing.T) {
	for name, slug := range map[string]string{
		"H100 SXM":              "h100-sxm",
		"NVIDIA H100 80GB HBM3": "h100-sxm",
		"h100  sxm":             "h100-sxm",
		"RTX 4090":              "rtx-4090",
		"H100 PCIe":             "h100-pcie",
		"B200":                  "b200",
		"L40S":                  "l40s",
	} {
		m, ok := catalog.LookupGPU(name)
		if !ok || m.Slug != slug {
			t.Errorf("%q: got %q found=%v, want %q", name, m.Slug, ok, slug)
		}
	}
	if m, ok := catalog.LookupGPU("A100 SXM4"); !ok || m.Vendor != "NVIDIA" {
		t.Errorf("A100 SXM4: %+v %v", m, ok)
	}
	if m, ok := catalog.LookupGPU("MI300X"); !ok || m.Vendor != "AMD" {
		t.Errorf("MI300X: %+v %v", m, ok)
	}
	if _, ok := catalog.LookupGPU("Foo X1"); ok {
		t.Error("Foo X1 must not be found")
	}
}

// The 8 models seeded in the project keep their slugs, names and VRAM.
func TestLookupGPU_SeededModels(t *testing.T) {
	for slug, want := range map[string]struct {
		name string
		vram float64
	}{
		"h100-sxm": {"H100 SXM", 80}, "h100-pcie": {"H100 PCIe", 80}, "h100-nvl": {"H100 NVL", 94},
		"h200": {"H200", 141}, "h200-nvl": {"H200 NVL", 141}, "b200": {"B200", 180},
		"b300": {"B300", 288}, "gb200": {"GB200", 186},
	} {
		m, ok := catalog.LookupGPU(want.name)
		if !ok || m.Slug != slug || m.Name != want.name || m.VRAMGB != want.vram || m.Vendor != "NVIDIA" {
			t.Errorf("%s: got %+v found=%v", slug, m, ok)
		}
	}
}

func TestUnknownModel_Slug(t *testing.T) {
	valid := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	for name, want := range map[string]string{
		"RTX PRO 6000 S":       "rtx-pro-6000-s",
		"Tesla V100-SXM2-16GB": "tesla-v100-sxm2-16gb",
		"":                     "unknown",
		"  !!  ":               "unknown",
	} {
		if got := catalog.UnknownGPU(name).Slug; got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"Ünknown GPU!", "--Foo__Bar--", "Радеон 9000", "A/B (c)"} {
		got := catalog.UnknownGPU(name).Slug
		if !valid.MatchString(got) {
			t.Errorf("%q: slug %q is not [a-z0-9-] without leading, trailing or double -", name, got)
		}
		if again := catalog.UnknownGPU(name).Slug; again != got {
			t.Errorf("%q: slug not stable: %q then %q", name, got, again)
		}
	}
	m := catalog.UnknownGPU("Foo X1")
	if m.Vendor != "Other" || m.Name != "Foo X1" || m.Slug != "foo-x1" {
		t.Errorf("Foo X1: %+v", m)
	}
}
