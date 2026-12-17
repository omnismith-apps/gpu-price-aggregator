// Package catalog holds what this application knows before it polls: the
// Omnismith schema it needs, the GPU models it recognises and the mapping of
// locations to jurisdictions.
package catalog

import "github.com/omnismith-apps/gpu-price-aggregator/internal/manifest"

// Template slugs.
const (
	TemplateProvider = "provider"
	TemplateGPUModel = "gpu_model"
	TemplateOffer    = "compute_offer"
)

// Desired returns the schema of the project "Cloud & GPU Compute Aggregator".
// The name attribute is shared by the 3 templates and is their display attribute.
func Desired() manifest.Desired {
	offer := []string{TemplateOffer}
	attr := func(slug, name string, kind manifest.Kind, templates []string) manifest.DesiredAttribute {
		return manifest.DesiredAttribute{Slug: slug, Name: name, Kind: kind, Templates: templates}
	}
	list := func(slug, name string, templates []string, options ...string) manifest.DesiredAttribute {
		a := attr(slug, name, manifest.KindList, templates)
		a.Options = options
		return a
	}
	ref := func(slug, name, target string) manifest.DesiredAttribute {
		a := attr(slug, name, manifest.KindReference, offer)
		a.Target, a.Display = target, "name"
		return a
	}
	withDesc := func(a manifest.DesiredAttribute, desc string) manifest.DesiredAttribute {
		a.Description = desc
		return a
	}
	return manifest.Desired{
		Templates: []manifest.DesiredTemplate{
			{Slug: TemplateProvider, Name: "Provider"},
			{Slug: TemplateGPUModel, Name: "GPU Model"},
			{Slug: TemplateOffer, Name: "Compute Offer"},
		},
		Attributes: []manifest.DesiredAttribute{
			attr("name", "Name", manifest.KindText, []string{TemplateProvider, TemplateGPUModel, TemplateOffer}),

			attr("website", "Website", manifest.KindText, []string{TemplateProvider}),
			list("auth_mode", "Auth Mode", []string{TemplateProvider}, "None", "Free key"),

			list("vendor", "Vendor", []string{TemplateGPUModel}, "NVIDIA", "AMD", "Intel", "Other"),
			attr("vram_gb", "VRAM GB", manifest.KindNumber, []string{TemplateGPUModel}),
			withDesc(attr("aliases", "Aliases", manifest.KindText, []string{TemplateGPUModel}), "Provider names for the same GPU, comma-separated"),

			ref("provider", "Provider", TemplateProvider),
			ref("gpu_model", "GPU Model", TemplateGPUModel),
			attr("gpu_count", "GPU Count", manifest.KindNumber, offer),
			attr("vram_per_gpu_gb", "VRAM per GPU GB", manifest.KindNumber, offer),
			attr("total_vram_gb", "Total VRAM GB", manifest.KindNumber, offer),
			attr("vcpu", "vCPU", manifest.KindNumber, offer),
			attr("ram_gb", "RAM GB", manifest.KindNumber, offer),
			attr("disk_gb", "Disk GB", manifest.KindNumber, offer),
			attr("price_per_gpu_hour_current", "Price per GPU Hour Current", manifest.KindNumber, offer),
			attr("region", "Region", manifest.KindText, offer),
			withDesc(attr("source_gpu_name", "Source GPU Name", manifest.KindText, offer), "Raw GPU name from the source"),
			list("jurisdiction", "Jurisdiction", offer, "US", "EU", "UK", "Other"),
			list("billing_type", "Billing Type", offer, "On-demand", "Spot", "Interruptible"),
			attr("is_listed", "Is Listed", manifest.KindBoolean, offer),
			attr("last_seen_at", "Last Seen At", manifest.KindDatetime, offer),
			attr("price_per_hour_usd", "Price per Hour USD", manifest.KindMetric, offer),
			attr("price_per_gpu_hour_usd", "Price per GPU Hour USD", manifest.KindMetric, offer),
			withDesc(attr("available", "Available", manifest.KindMetric, offer), "0 or 1"),
			attr("available_units", "Available Units", manifest.KindMetric, offer),
		},
	}
}
