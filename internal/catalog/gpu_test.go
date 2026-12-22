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
		"Tesla V100-SXM2-32GB":  "v100-sxm2-32gb",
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

// RunPod ids and Vast.ai names of the same GPU map to the same model.
func TestLookupGPU_SourcesAgree(t *testing.T) {
	for runpod, vast := range map[string]string{
		"NVIDIA GeForce RTX 3070":        "RTX 3070",
		"NVIDIA GeForce RTX 4080 SUPER":  "RTX 4080S",
		"NVIDIA GeForce RTX 5080":        "RTX 5080",
		"NVIDIA RTX 4000 Ada Generation": "RTX 4000Ada",
		"NVIDIA RTX A5000":               "RTX A5000",
		"NVIDIA RTX PRO 4500 Blackwell":  "RTX PRO 4500",
		"NVIDIA L40":                     "L40",
		"AMD Instinct MI350 OAM":         "MI350X",
		"NVIDIA B300 SXM6 AC":            "B300",
		"NVIDIA H100 80GB HBM3":          "H100 SXM",
	} {
		a, okA := catalog.LookupGPU(runpod)
		b, okB := catalog.LookupGPU(vast)
		if !okA || !okB || a.Slug != b.Slug {
			t.Errorf("%q → %q (%v), %q → %q (%v)", runpod, a.Slug, okA, vast, b.Slug, okB)
		}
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

// The GPU names that RunPod and Vast.ai reported in December 2026 and that
// the first catalog did not know. Each name maps to an NVIDIA model.
func TestLookupGPU_ReportedNames(t *testing.T) {
	for name, slug := range map[string]string{
		"NVIDIA B300 SXM6 PC":                                      "b300",
		"NVIDIA RTX PRO 4500 Blackwell Server Edition":             "rtx-pro-4500-s",
		"NVIDIA RTX PRO 6000 Blackwell Server Edition MIG 1g.24gb": "rtx-pro-6000-s-mig-1g-24gb",
		"NVIDIA RTX PRO 6000 Blackwell Server Edition MIG 2g.48gb": "rtx-pro-6000-s-mig-2g-48gb",
		"A16":              "a16",
		"A30":              "a30",
		"A800 PCIE":        "a800-pcie-80gb",
		"CMP 170HX":        "cmp-170hx",
		"GB10":             "gb10",
		"GB300":            "gb300",
		"GTX 1050 Ti":      "gtx-1050-ti",
		"GTX 1060":         "gtx-1060",
		"GTX 1070":         "gtx-1070",
		"GTX 1070 Ti":      "gtx-1070-ti",
		"GTX 1080":         "gtx-1080",
		"GTX 1080 Ti":      "gtx-1080-ti",
		"GTX 1650":         "gtx-1650",
		"GTX 1660":         "gtx-1660",
		"GTX 1660 S":       "gtx-1660-super",
		"GTX 1660 Ti":      "gtx-1660-ti",
		"Q RTX 4000":       "quadro-rtx-4000",
		"Q RTX 5000":       "quadro-rtx-5000",
		"Q RTX 6000":       "quadro-rtx-6000",
		"Q RTX 8000":       "quadro-rtx-8000",
		"Quadro P2000":     "quadro-p2000",
		"Quadro P4000":     "quadro-p4000",
		"RTX 2060":         "rtx-2060",
		"RTX 2060S":        "rtx-2060-super",
		"RTX 2070":         "rtx-2070",
		"RTX 2070S":        "rtx-2070-super",
		"RTX 3060 laptop":  "rtx-3060-laptop",
		"RTX 3070 laptop":  "rtx-3070-laptop",
		"RTX 4060 laptop":  "rtx-4060-laptop",
		"RTX 4070 laptop":  "rtx-4070-laptop",
		"RTX 4080 laptop":  "rtx-4080-laptop",
		"RTX 4090D":        "rtx-4090d",
		"RTX 5090D":        "rtx-5090d",
		"RTX 5880Ada":      "rtx-5880-ada",
		"RTX 6000D":        "rtx-6000d",
		"RTX PRO 4000 SFF": "rtx-pro-4000-sff",
		"Tesla P100":       "p100",
		"Tesla P40":        "p40",
		"Tesla P4":         "p4",
		"Tesla V100S":      "v100s",
		"Titan RTX":        "titan-rtx",
		"Titan Xp":         "titan-xp",
		"A100X":            "a100x",
		"A30X":             "a30x",
		"GTX TITAN X":      "gtx-titan-x",
		"Quadro K2200":     "quadro-k2200",
		"RTX 2080":         "rtx-2080",
		"RTX 3050":         "rtx-3050",
		"RTX PRO 2000":     "rtx-pro-2000",
		"Titan V":          "titan-v",
	} {
		m, ok := catalog.LookupGPU(name)
		if !ok || m.Slug != slug || m.Vendor != "NVIDIA" {
			t.Errorf("%q: got %q vendor=%q found=%v, want %q", name, m.Slug, m.Vendor, ok, slug)
		}
	}
}
