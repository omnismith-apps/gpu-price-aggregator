// Package catalog holds what this application knows before it polls: the
// Omnismith schema it needs, the GPU models it recognises and the mapping of
// locations to jurisdictions.
package catalog

import "github.com/omnismith-apps/go-kit/schema"

// Template slugs.
const (
	TemplateProvider = "provider"
	TemplateGPUModel = "gpu_model"
	TemplateOffer    = "compute_offer"
)

// Desired returns the schema of the project "Cloud & GPU Compute Aggregator".
// The name attribute is shared by the 3 templates and is their display attribute.
func Desired() schema.Desired {
	offer := []string{TemplateOffer}
	attr := func(slug, name string, kind schema.Kind, templates []string) schema.DesiredAttribute {
		return schema.DesiredAttribute{Slug: slug, Name: name, Kind: kind, Templates: templates}
	}
	list := func(slug, name string, templates []string, options ...string) schema.DesiredAttribute {
		a := attr(slug, name, schema.KindList, templates)
		a.Options = options
		return a
	}
	ref := func(slug, name, target string) schema.DesiredAttribute {
		a := attr(slug, name, schema.KindReference, offer)
		a.Target, a.Display = target, "name"
		return a
	}
	withDesc := func(a schema.DesiredAttribute, desc string) schema.DesiredAttribute {
		a.Description = desc
		return a
	}
	return schema.Desired{
		Templates: []schema.DesiredTemplate{
			{Slug: TemplateProvider, Name: "Provider"},
			{Slug: TemplateGPUModel, Name: "GPU Model"},
			{Slug: TemplateOffer, Name: "Compute Offer"},
		},
		Attributes: []schema.DesiredAttribute{
			attr("name", "Name", schema.KindText, []string{TemplateProvider, TemplateGPUModel, TemplateOffer}),

			attr("website", "Website", schema.KindText, []string{TemplateProvider}),
			list("auth_mode", "Auth Mode", []string{TemplateProvider}, "None", "Free key"),

			list("vendor", "Vendor", []string{TemplateGPUModel}, "NVIDIA", "AMD", "Intel", "Other"),
			attr("vram_gb", "VRAM GB", schema.KindNumber, []string{TemplateGPUModel}),
			withDesc(attr("aliases", "Aliases", schema.KindText, []string{TemplateGPUModel}), "Provider names for the same GPU, comma-separated"),

			ref("provider", "Provider", TemplateProvider),
			ref("gpu_model", "GPU Model", TemplateGPUModel),
			attr("gpu_count", "GPU Count", schema.KindNumber, offer),
			attr("vram_per_gpu_gb", "VRAM per GPU GB", schema.KindNumber, offer),
			attr("total_vram_gb", "Total VRAM GB", schema.KindNumber, offer),
			attr("vcpu", "vCPU", schema.KindNumber, offer),
			attr("ram_gb", "RAM GB", schema.KindNumber, offer),
			attr("disk_gb", "Disk GB", schema.KindNumber, offer),
			attr("price_per_gpu_hour_current", "Price per GPU Hour Current", schema.KindNumber, offer),
			attr("region", "Region", schema.KindText, offer),
			withDesc(attr("source_gpu_name", "Source GPU Name", schema.KindText, offer), "Raw GPU name from the source"),
			list("jurisdiction", "Jurisdiction", offer, "US", "EU", "UK", "Other"),
			list("billing_type", "Billing Type", offer, "On-demand", "Spot", "Interruptible"),
			attr("is_listed", "Is Listed", schema.KindBoolean, offer),
			attr("last_seen_at", "Last Seen At", schema.KindDatetime, offer),
			attr("price_per_hour_usd", "Price per Hour USD", schema.KindMetric, offer),
			attr("price_per_gpu_hour_usd", "Price per GPU Hour USD", schema.KindMetric, offer),
			withDesc(attr("available", "Available", schema.KindMetric, offer), "0 or 1"),
			attr("available_units", "Available Units", schema.KindMetric, offer),
		},
	}
}
