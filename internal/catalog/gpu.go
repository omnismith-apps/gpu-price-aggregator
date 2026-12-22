package catalog

import (
	"strings"
)

// GPUModel is one gpu_model record: Slug is its external key.
type GPUModel struct {
	Slug    string
	Name    string
	Vendor  string
	VRAMGB  float64
	Aliases []string
}

// Vendors. The values are the list options of the vendor attribute.
const (
	VendorNVIDIA = "NVIDIA"
	VendorAMD    = "AMD"
	VendorIntel  = "Intel"
	VendorOther  = "Other"
)

// gpus is the GPU catalog. The first 8 models are seeded in the project with
// the same slugs, names, VRAM and aliases. Aliases are the names that the
// sources use. A lookup ignores case, spaces and punctuation.
var gpus = []GPUModel{
	{Slug: "h100-sxm", Name: "H100 SXM", Vendor: VendorNVIDIA, VRAMGB: 80, Aliases: []string{"H100 SXM", "H100 80GB HBM3", "NVIDIA H100 80GB HBM3"}},
	{Slug: "h100-pcie", Name: "H100 PCIe", Vendor: VendorNVIDIA, VRAMGB: 80, Aliases: []string{"H100 PCIE", "H100 80GB PCIe", "NVIDIA H100 PCIe"}},
	{Slug: "h100-nvl", Name: "H100 NVL", Vendor: VendorNVIDIA, VRAMGB: 94, Aliases: []string{"H100 NVL", "NVIDIA H100 NVL"}},
	{Slug: "h200", Name: "H200", Vendor: VendorNVIDIA, VRAMGB: 141, Aliases: []string{"H200", "H200 SXM", "NVIDIA H200"}},
	{Slug: "h200-nvl", Name: "H200 NVL", Vendor: VendorNVIDIA, VRAMGB: 141, Aliases: []string{"H200 NVL", "NVIDIA H200 NVL"}},
	{Slug: "b200", Name: "B200", Vendor: VendorNVIDIA, VRAMGB: 180, Aliases: []string{"B200", "NVIDIA B200"}},
	{Slug: "b300", Name: "B300", Vendor: VendorNVIDIA, VRAMGB: 288, Aliases: []string{"B300", "NVIDIA B300", "NVIDIA B300 SXM6 AC", "NVIDIA B300 SXM6 PC"}},
	{Slug: "gb200", Name: "GB200", Vendor: VendorNVIDIA, VRAMGB: 186, Aliases: []string{"GB200"}},

	{Slug: "rtx-3090", Name: "RTX 3090", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA GeForce RTX 3090"}},
	{Slug: "rtx-4090", Name: "RTX 4090", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA GeForce RTX 4090"}},
	{Slug: "rtx-5090", Name: "RTX 5090", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"NVIDIA GeForce RTX 5090"}},
	{Slug: "rtx-pro-6000-ws", Name: "RTX PRO 6000 WS", Vendor: VendorNVIDIA, VRAMGB: 96, Aliases: []string{"RTX PRO 6000", "NVIDIA RTX PRO 6000 Blackwell Workstation Edition"}},
	{Slug: "rtx-pro-6000-s", Name: "RTX PRO 6000 S", Vendor: VendorNVIDIA, VRAMGB: 96, Aliases: []string{"NVIDIA RTX PRO 6000 Blackwell Server Edition"}},
	{Slug: "rtx-pro-6000-max-q", Name: "RTX PRO 6000 Max-Q", Vendor: VendorNVIDIA, VRAMGB: 96, Aliases: []string{"RTX PRO 6000 MaxQ", "NVIDIA RTX PRO 6000 Blackwell Max-Q Workstation Edition"}},
	{Slug: "rtx-6000-ada", Name: "RTX 6000 Ada", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"RTX 6000Ada", "NVIDIA RTX 6000 Ada Generation"}},
	{Slug: "rtx-a6000", Name: "RTX A6000", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"NVIDIA RTX A6000"}},
	// "A100 SXM4" and "A100 PCIE" do not say the memory size. They map to
	// the 80 GB models. The offer's own VRAM value stays exact.
	{Slug: "a100-sxm4-80gb", Name: "A100 SXM4 80GB", Vendor: VendorNVIDIA, VRAMGB: 80, Aliases: []string{"A100 SXM4", "A100-SXM4-80GB", "NVIDIA A100-SXM4-80GB", "A100 SXM"}},
	{Slug: "a100-sxm4-40gb", Name: "A100 SXM4 40GB", Vendor: VendorNVIDIA, VRAMGB: 40, Aliases: []string{"A100-SXM4-40GB", "NVIDIA A100-SXM4-40GB"}},
	{Slug: "a100-pcie-80gb", Name: "A100 PCIe 80GB", Vendor: VendorNVIDIA, VRAMGB: 80, Aliases: []string{"A100 PCIE", "A100 80GB PCIe", "NVIDIA A100 80GB PCIe"}},
	{Slug: "a100-pcie-40gb", Name: "A100 PCIe 40GB", Vendor: VendorNVIDIA, VRAMGB: 40, Aliases: []string{"A100-PCIE-40GB", "NVIDIA A100-PCIE-40GB"}},
	{Slug: "a40", Name: "A40", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"NVIDIA A40"}},
	{Slug: "l40s", Name: "L40S", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"NVIDIA L40S"}},
	{Slug: "l4", Name: "L4", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA L4"}},
	{Slug: "a10g", Name: "A10G", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA A10G"}},
	{Slug: "a10", Name: "A10", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA A10"}},
	{Slug: "t4", Name: "T4", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"Tesla T4", "NVIDIA T4"}},
	{Slug: "v100-sxm2-16gb", Name: "V100 SXM2 16GB", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"V100", "Tesla V100", "Tesla V100-SXM2-16GB"}},
	{Slug: "v100-sxm2-32gb", Name: "V100 SXM2 32GB", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"Tesla V100-SXM2-32GB"}},
	{Slug: "mi300x", Name: "MI300X", Vendor: VendorAMD, VRAMGB: 192, Aliases: []string{"AMD Instinct MI300X", "AMD Instinct MI300X OAM"}},
	{Slug: "mi325x", Name: "MI325X", Vendor: VendorAMD, VRAMGB: 256, Aliases: []string{"AMD Instinct MI325X", "AMD Instinct MI325X OAM"}},
	{Slug: "mi350x", Name: "MI350X", Vendor: VendorAMD, VRAMGB: 288, Aliases: []string{"AMD Instinct MI350X", "AMD Instinct MI350X OAM", "AMD Instinct MI350 OAM"}},
	// Consumer and workstation models that Vast.ai and RunPod list.
	{Slug: "rtx-2080-ti", Name: "RTX 2080 Ti", Vendor: VendorNVIDIA, VRAMGB: 11, Aliases: []string{"NVIDIA GeForce RTX 2080 Ti"}},
	{Slug: "rtx-3060", Name: "RTX 3060", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA GeForce RTX 3060"}},
	{Slug: "rtx-3060-ti", Name: "RTX 3060 Ti", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 3060 Ti"}},
	{Slug: "rtx-3070", Name: "RTX 3070", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 3070"}},
	{Slug: "rtx-3070-ti", Name: "RTX 3070 Ti", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 3070 Ti"}},
	{Slug: "rtx-3080", Name: "RTX 3080", Vendor: VendorNVIDIA, VRAMGB: 10, Aliases: []string{"NVIDIA GeForce RTX 3080"}},
	{Slug: "rtx-3080-ti", Name: "RTX 3080 Ti", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA GeForce RTX 3080 Ti"}},
	{Slug: "rtx-3090-ti", Name: "RTX 3090 Ti", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA GeForce RTX 3090 Ti"}},
	{Slug: "rtx-4060", Name: "RTX 4060", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 4060"}},
	{Slug: "rtx-4060-ti", Name: "RTX 4060 Ti", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA GeForce RTX 4060 Ti"}},
	{Slug: "rtx-4070", Name: "RTX 4070", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA GeForce RTX 4070"}},
	{Slug: "rtx-4070-ti", Name: "RTX 4070 Ti", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA GeForce RTX 4070 Ti"}},
	{Slug: "rtx-4070-super", Name: "RTX 4070 SUPER", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"RTX 4070S", "NVIDIA GeForce RTX 4070 SUPER"}},
	{Slug: "rtx-4070-ti-super", Name: "RTX 4070 Ti SUPER", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"RTX 4070S Ti", "NVIDIA GeForce RTX 4070 Ti SUPER"}},
	{Slug: "rtx-4080", Name: "RTX 4080", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA GeForce RTX 4080"}},
	{Slug: "rtx-4080-super", Name: "RTX 4080 SUPER", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"RTX 4080S", "NVIDIA GeForce RTX 4080 SUPER"}},
	{Slug: "rtx-5060", Name: "RTX 5060", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 5060"}},
	{Slug: "rtx-5060-ti", Name: "RTX 5060 Ti", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA GeForce RTX 5060 Ti"}},
	{Slug: "rtx-5070", Name: "RTX 5070", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA GeForce RTX 5070"}},
	{Slug: "rtx-5070-ti", Name: "RTX 5070 Ti", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA GeForce RTX 5070 Ti"}},
	{Slug: "rtx-5080", Name: "RTX 5080", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA GeForce RTX 5080"}},
	{Slug: "rtx-a2000", Name: "RTX A2000", Vendor: VendorNVIDIA, VRAMGB: 6, Aliases: []string{"NVIDIA RTX A2000"}},
	{Slug: "rtx-a4000", Name: "RTX A4000", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA RTX A4000"}},
	{Slug: "rtx-a4500", Name: "RTX A4500", Vendor: VendorNVIDIA, VRAMGB: 20, Aliases: []string{"NVIDIA RTX A4500"}},
	{Slug: "rtx-a5000", Name: "RTX A5000", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA RTX A5000"}},
	{Slug: "rtx-2000-ada", Name: "RTX 2000 Ada", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"RTX 2000Ada", "NVIDIA RTX 2000 Ada Generation"}},
	{Slug: "rtx-4000-ada", Name: "RTX 4000 Ada", Vendor: VendorNVIDIA, VRAMGB: 20, Aliases: []string{"RTX 4000Ada", "NVIDIA RTX 4000 Ada Generation"}},
	{Slug: "rtx-4500-ada", Name: "RTX 4500 Ada", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"RTX 4500Ada", "NVIDIA RTX 4500 Ada Generation"}},
	{Slug: "rtx-5000-ada", Name: "RTX 5000 Ada", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"RTX 5000Ada", "NVIDIA RTX 5000 Ada Generation"}},
	{Slug: "rtx-pro-4000", Name: "RTX PRO 4000", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA RTX PRO 4000 Blackwell"}},
	{Slug: "rtx-pro-4500", Name: "RTX PRO 4500", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"NVIDIA RTX PRO 4500 Blackwell"}},
	{Slug: "rtx-pro-5000", Name: "RTX PRO 5000", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"NVIDIA RTX PRO 5000 Blackwell"}},
	{Slug: "l40", Name: "L40", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"NVIDIA L40"}},
	// Models that RunPod and Vast.ai reported in December 2026. VRAMGB is the
	// vendor's nominal value. The offer keeps the value that the source reports.
	{Slug: "rtx-pro-4500-s", Name: "RTX PRO 4500 S", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"NVIDIA RTX PRO 4500 Blackwell Server Edition"}},
	{Slug: "rtx-pro-6000-s-mig-1g-24gb", Name: "RTX PRO 6000 S MIG 1g.24gb", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA RTX PRO 6000 Blackwell Server Edition MIG 1g.24gb"}},
	{Slug: "rtx-pro-6000-s-mig-2g-48gb", Name: "RTX PRO 6000 S MIG 2g.48gb", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"NVIDIA RTX PRO 6000 Blackwell Server Edition MIG 2g.48gb"}},
	{Slug: "rtx-pro-4000-sff", Name: "RTX PRO 4000 SFF", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA RTX PRO 4000 Blackwell SFF Edition"}},
	{Slug: "gb300", Name: "GB300", Vendor: VendorNVIDIA, VRAMGB: 288},
	{Slug: "gb10", Name: "GB10", Vendor: VendorNVIDIA, VRAMGB: 128, Aliases: []string{"NVIDIA GB10"}},
	{Slug: "a30", Name: "A30", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA A30"}},
	{Slug: "a16", Name: "A16", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA A16"}},
	// "A800 PCIE" does not say the memory size. It maps to the 80 GB model,
	// as "A100 PCIE" does.
	{Slug: "a800-pcie-80gb", Name: "A800 PCIe 80GB", Vendor: VendorNVIDIA, VRAMGB: 80, Aliases: []string{"A800 PCIE", "NVIDIA A800 80GB PCIe"}},
	{Slug: "v100s", Name: "V100S", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"Tesla V100S", "Tesla V100S-PCIE-32GB"}},
	{Slug: "p100", Name: "P100", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"Tesla P100", "Tesla P100-PCIE-16GB"}},
	{Slug: "p40", Name: "P40", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"Tesla P40"}},
	{Slug: "p4", Name: "P4", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"Tesla P4"}},
	{Slug: "cmp-170hx", Name: "CMP 170HX", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA CMP 170HX"}},
	{Slug: "rtx-4090d", Name: "RTX 4090D", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA GeForce RTX 4090 D"}},
	{Slug: "rtx-5090d", Name: "RTX 5090D", Vendor: VendorNVIDIA, VRAMGB: 32, Aliases: []string{"NVIDIA GeForce RTX 5090 D"}},
	{Slug: "rtx-6000d", Name: "RTX 6000D", Vendor: VendorNVIDIA, VRAMGB: 84, Aliases: []string{"RTX PRO 6000D", "NVIDIA RTX PRO 6000D"}},
	{Slug: "rtx-5880-ada", Name: "RTX 5880 Ada", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"RTX 5880Ada", "NVIDIA RTX 5880 Ada Generation"}},
	{Slug: "quadro-rtx-4000", Name: "Quadro RTX 4000", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"Q RTX 4000"}},
	{Slug: "quadro-rtx-5000", Name: "Quadro RTX 5000", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"Q RTX 5000"}},
	{Slug: "quadro-rtx-6000", Name: "Quadro RTX 6000", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"Q RTX 6000"}},
	{Slug: "quadro-rtx-8000", Name: "Quadro RTX 8000", Vendor: VendorNVIDIA, VRAMGB: 48, Aliases: []string{"Q RTX 8000"}},
	{Slug: "quadro-p2000", Name: "Quadro P2000", Vendor: VendorNVIDIA, VRAMGB: 5},
	{Slug: "quadro-p4000", Name: "Quadro P4000", Vendor: VendorNVIDIA, VRAMGB: 8},
	{Slug: "titan-rtx", Name: "Titan RTX", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA TITAN RTX"}},
	{Slug: "titan-xp", Name: "Titan Xp", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA TITAN Xp"}},
	{Slug: "rtx-2060", Name: "RTX 2060", Vendor: VendorNVIDIA, VRAMGB: 6, Aliases: []string{"NVIDIA GeForce RTX 2060"}},
	{Slug: "rtx-2060-super", Name: "RTX 2060 SUPER", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"RTX 2060S", "NVIDIA GeForce RTX 2060 SUPER"}},
	{Slug: "rtx-2070", Name: "RTX 2070", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 2070"}},
	{Slug: "rtx-2070-super", Name: "RTX 2070 SUPER", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"RTX 2070S", "NVIDIA GeForce RTX 2070 SUPER"}},
	{Slug: "rtx-3060-laptop", Name: "RTX 3060 Laptop", Vendor: VendorNVIDIA, VRAMGB: 6},
	{Slug: "rtx-3070-laptop", Name: "RTX 3070 Laptop", Vendor: VendorNVIDIA, VRAMGB: 8},
	{Slug: "rtx-4060-laptop", Name: "RTX 4060 Laptop", Vendor: VendorNVIDIA, VRAMGB: 8},
	{Slug: "rtx-4070-laptop", Name: "RTX 4070 Laptop", Vendor: VendorNVIDIA, VRAMGB: 8},
	{Slug: "rtx-4080-laptop", Name: "RTX 4080 Laptop", Vendor: VendorNVIDIA, VRAMGB: 12},
	{Slug: "gtx-1050-ti", Name: "GTX 1050 Ti", Vendor: VendorNVIDIA, VRAMGB: 4, Aliases: []string{"NVIDIA GeForce GTX 1050 Ti"}},
	{Slug: "gtx-1060", Name: "GTX 1060", Vendor: VendorNVIDIA, VRAMGB: 6, Aliases: []string{"NVIDIA GeForce GTX 1060"}},
	{Slug: "gtx-1070", Name: "GTX 1070", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce GTX 1070"}},
	{Slug: "gtx-1070-ti", Name: "GTX 1070 Ti", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce GTX 1070 Ti"}},
	{Slug: "gtx-1080", Name: "GTX 1080", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce GTX 1080"}},
	{Slug: "gtx-1080-ti", Name: "GTX 1080 Ti", Vendor: VendorNVIDIA, VRAMGB: 11, Aliases: []string{"NVIDIA GeForce GTX 1080 Ti"}},
	{Slug: "gtx-1650", Name: "GTX 1650", Vendor: VendorNVIDIA, VRAMGB: 4, Aliases: []string{"NVIDIA GeForce GTX 1650"}},
	{Slug: "gtx-1660", Name: "GTX 1660", Vendor: VendorNVIDIA, VRAMGB: 6, Aliases: []string{"NVIDIA GeForce GTX 1660"}},
	{Slug: "gtx-1660-super", Name: "GTX 1660 SUPER", Vendor: VendorNVIDIA, VRAMGB: 6, Aliases: []string{"GTX 1660 S", "NVIDIA GeForce GTX 1660 SUPER"}},
	{Slug: "gtx-1660-ti", Name: "GTX 1660 Ti", Vendor: VendorNVIDIA, VRAMGB: 6, Aliases: []string{"NVIDIA GeForce GTX 1660 Ti"}},
	{Slug: "rtx-2080", Name: "RTX 2080", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 2080"}},
	{Slug: "rtx-3050", Name: "RTX 3050", Vendor: VendorNVIDIA, VRAMGB: 8, Aliases: []string{"NVIDIA GeForce RTX 3050"}},
	{Slug: "rtx-pro-2000", Name: "RTX PRO 2000", Vendor: VendorNVIDIA, VRAMGB: 16, Aliases: []string{"NVIDIA RTX PRO 2000 Blackwell"}},
	{Slug: "gtx-titan-x", Name: "GTX TITAN X", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA GeForce GTX TITAN X"}},
	{Slug: "titan-v", Name: "Titan V", Vendor: VendorNVIDIA, VRAMGB: 12, Aliases: []string{"NVIDIA TITAN V"}},
	{Slug: "quadro-k2200", Name: "Quadro K2200", Vendor: VendorNVIDIA, VRAMGB: 4},
	{Slug: "a100x", Name: "A100X", Vendor: VendorNVIDIA, VRAMGB: 80, Aliases: []string{"NVIDIA A100X"}},
	{Slug: "a30x", Name: "A30X", Vendor: VendorNVIDIA, VRAMGB: 24, Aliases: []string{"NVIDIA A30X"}},
}

// byName maps a normalized name or alias to its model.
var byName = func() map[string]GPUModel {
	m := map[string]GPUModel{}
	for _, g := range gpus {
		for _, n := range append([]string{g.Name}, g.Aliases...) {
			k := normalize(n)
			if other, ok := m[k]; ok && other.Slug != g.Slug {
				panic("catalog: " + n + " names both " + other.Slug + " and " + g.Slug)
			}
			m[k] = g
		}
	}
	return m
}()

// vendorPrefixes are words that some sources put before the model name.
var vendorPrefixes = []string{"nvidia", "geforce", "tesla", "amd", "instinct"}

// LookupGPU finds the model of a source GPU name. The match ignores case,
// spaces and punctuation, and a leading vendor word.
func LookupGPU(sourceName string) (GPUModel, bool) {
	key := normalize(sourceName)
	if key == "" {
		return GPUModel{}, false
	}
	if g, ok := byName[key]; ok {
		return clone(g), true
	}
	for trimmed := true; trimmed; {
		trimmed = false
		for _, p := range vendorPrefixes {
			if strings.HasPrefix(key, p) && len(key) > len(p) {
				key = key[len(p):]
				trimmed = true
			}
		}
		if g, ok := byName[key]; ok {
			return clone(g), true
		}
	}
	return GPUModel{}, false
}

// UnknownGPU makes a model for a GPU name that the catalog does not know.
// The slug comes from the name and is stable. The vendor is Other.
func UnknownGPU(sourceName string) GPUModel {
	name := strings.Join(strings.Fields(sourceName), " ")
	slug := slugify(name)
	if name == "" {
		name = "Unknown"
	}
	return GPUModel{Slug: slug, Name: name, Vendor: VendorOther}
}

func clone(g GPUModel) GPUModel {
	g.Aliases = append([]string(nil), g.Aliases...)
	return g
}

// normalize keeps only the lowercase ASCII letters and digits of s.
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(fold(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// slugify makes a slug of [a-z0-9] words joined by single hyphens.
// An empty result becomes "unknown".
func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(fold(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

// latin replaces common Latin letters with diacritics by ASCII letters.
var latin = strings.NewReplacer(
	"ä", "a", "á", "a", "à", "a", "â", "a", "ã", "a", "å", "a", "Ä", "A", "Á", "A", "À", "A", "Â", "A", "Å", "A",
	"ö", "o", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ø", "o", "Ö", "O", "Ó", "O", "Ò", "O", "Ô", "O", "Ø", "O",
	"ü", "u", "ú", "u", "ù", "u", "û", "u", "Ü", "U", "Ú", "U", "Ù", "U", "Û", "U",
	"é", "e", "è", "e", "ê", "e", "ë", "e", "É", "E", "È", "E", "Ê", "E",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "Í", "I",
	"ñ", "n", "Ñ", "N", "ç", "c", "Ç", "C", "ß", "ss",
)

func fold(s string) string { return latin.Replace(s) }
