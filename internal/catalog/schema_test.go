package catalog_test

import (
	"reflect"
	"sort"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/manifest"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/schema"
)

func attrsOf(d manifest.Desired, template string) []string {
	var out []string
	for _, a := range d.Attributes {
		for _, t := range a.Templates {
			if t == template {
				out = append(out, a.Slug)
			}
		}
	}
	sort.Strings(out)
	return out
}

func attr(d manifest.Desired, slug string) manifest.DesiredAttribute {
	for _, a := range d.Attributes {
		if a.Slug == slug {
			return a
		}
	}
	return manifest.DesiredAttribute{}
}

func TestDesired_MatchesSpec(t *testing.T) {
	d := catalog.Desired()

	var tpls []string
	for _, tp := range d.Templates {
		tpls = append(tpls, tp.Slug)
	}
	sort.Strings(tpls)
	if want := []string{"compute_offer", "gpu_model", "provider"}; !reflect.DeepEqual(tpls, want) {
		t.Fatalf("templates: got %v, want %v", tpls, want)
	}

	offer := []string{
		"available", "available_units", "billing_type", "disk_gb", "gpu_count", "gpu_model", "is_listed",
		"jurisdiction", "last_seen_at", "name", "price_per_gpu_hour_current", "price_per_gpu_hour_usd",
		"price_per_hour_usd", "provider", "ram_gb", "region", "source_gpu_name", "total_vram_gb", "vcpu",
		"vram_per_gpu_gb",
	}
	if got := attrsOf(d, "compute_offer"); !reflect.DeepEqual(got, offer) {
		t.Fatalf("compute_offer attributes:\n got %v\nwant %v", got, offer)
	}
	if got, want := attrsOf(d, "provider"), []string{"auth_mode", "name", "website"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("provider attributes: got %v, want %v", got, want)
	}
	if got, want := attrsOf(d, "gpu_model"), []string{"aliases", "name", "vendor", "vram_gb"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("gpu_model attributes: got %v, want %v", got, want)
	}

	for slug, want := range map[string][]string{
		"jurisdiction": {"US", "EU", "UK", "Other"},
		"billing_type": {"On-demand", "Spot", "Interruptible"},
		"auth_mode":    {"None", "Free key"},
		"vendor":       {"NVIDIA", "AMD", "Intel", "Other"},
	} {
		a := attr(d, slug)
		if a.Kind != manifest.KindList || !reflect.DeepEqual(a.Options, want) {
			t.Fatalf("%s: kind %s options %v, want list %v", slug, a.Kind, a.Options, want)
		}
	}
	for _, slug := range []string{"provider", "gpu_model"} {
		a := attr(d, slug)
		if a.Kind != manifest.KindReference || a.Target != slug || a.Display != "name" {
			t.Fatalf("%s: %+v, want reference to %s with display name", slug, a, slug)
		}
	}
	for _, slug := range []string{"price_per_hour_usd", "price_per_gpu_hour_usd", "available", "available_units"} {
		if k := attr(d, slug).Kind; k != manifest.KindMetric {
			t.Fatalf("%s: kind %s, want metric", slug, k)
		}
	}
}

// existingProject mirrors the project "Cloud & GPU Compute Aggregator" as
// created on 2026-12-17.
func existingProject() schema.Current {
	type a struct {
		slug, typ string
		options   []string
		ref       string
	}
	attrs := []a{
		{slug: "name", typ: "string"},
		{slug: "website", typ: "string"},
		{slug: "auth_mode", typ: "list", options: []string{"None", "Free key"}},
		{slug: "vendor", typ: "list", options: []string{"NVIDIA", "AMD", "Intel", "Other"}},
		{slug: "vram_gb", typ: "number"},
		{slug: "aliases", typ: "string"},
		{slug: "provider", typ: "reference", ref: "provider"},
		{slug: "gpu_model", typ: "reference", ref: "gpu_model"},
		{slug: "gpu_count", typ: "number"},
		{slug: "vram_per_gpu_gb", typ: "number"},
		{slug: "total_vram_gb", typ: "number"},
		{slug: "vcpu", typ: "number"},
		{slug: "ram_gb", typ: "number"},
		{slug: "disk_gb", typ: "number"},
		{slug: "region", typ: "string"},
		{slug: "source_gpu_name", typ: "string"},
		{slug: "jurisdiction", typ: "list", options: []string{"US", "EU", "UK", "Other"}},
		{slug: "billing_type", typ: "list", options: []string{"On-demand", "Spot", "Interruptible"}},
		{slug: "is_listed", typ: "boolean"},
		{slug: "price_per_gpu_hour_current", typ: "number"},
		{slug: "last_seen_at", typ: "datetime"},
		{slug: "price_per_hour_usd", typ: "metric"},
		{slug: "price_per_gpu_hour_usd", typ: "metric"},
		{slug: "available", typ: "metric"},
		{slug: "available_units", typ: "metric"},
	}
	bindings := map[string][]string{
		"provider":  {"name", "website", "auth_mode"},
		"gpu_model": {"name", "vendor", "vram_gb", "aliases"},
		"compute_offer": {
			"name", "provider", "gpu_model", "gpu_count", "vram_per_gpu_gb", "total_vram_gb", "vcpu", "ram_gb",
			"disk_gb", "region", "source_gpu_name", "jurisdiction", "billing_type", "is_listed",
			"price_per_gpu_hour_current", "last_seen_at", "price_per_hour_usd", "price_per_gpu_hour_usd",
			"available", "available_units",
		},
	}
	cur := schema.Current{Templates: map[string]schema.CurrentTemplate{}, Attributes: map[string]schema.CurrentAttribute{}}
	for slug := range bindings {
		cur.Templates[slug] = schema.CurrentTemplate{ID: "tpl-" + slug, Slug: slug}
	}
	for _, x := range attrs {
		ca := schema.CurrentAttribute{ID: "attr-" + x.slug, Slug: x.slug, Type: x.typ, Options: x.options}
		if x.ref != "" {
			ca.RefTemplateID = "tpl-" + x.ref
		}
		cur.Attributes[x.slug] = ca
	}
	for tpl, slugs := range bindings {
		ct := cur.Templates[tpl]
		for _, s := range slugs {
			ct.AttributeIDs = append(ct.AttributeIDs, "attr-"+s)
		}
		cur.Templates[tpl] = ct
	}
	return cur
}

func TestDesired_NoChangesAgainstExistingProject(t *testing.T) {
	p := schema.Diff(catalog.Desired(), existingProject())
	if len(p.Actions) != 0 || len(p.Conflicts) != 0 {
		t.Fatalf("want no changes, got:\n%s", p.Text())
	}
}
