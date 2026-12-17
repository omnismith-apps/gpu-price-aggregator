package omni

import (
	"context"
	"fmt"
	"time"

	omnismithsdk "github.com/omnismith-sdk/go"
)

// Metric is one metric observation.
type Metric struct {
	Slug  string
	Value string
	At    time.Time
}

// Backfill is one dimension value with the time it was observed.
type Backfill struct {
	Value any
	At    time.Time
}

// stamp renders an observation time the way the platform accepts it: UTC,
// at most microsecond precision (RFC 3339 with nanoseconds is rejected with
// 422 — found in the 003 sandbox run).
func stamp(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

// UpdateEntity is a partial update
// whose every attribute is a backfill object `{value, updated_at}`.
func (c *Client) UpdateEntity(ctx context.Context, entityID string, attrs map[string]Backfill) error {
	values := make(map[string]omnismithsdk.EntityAttributesInputValue, len(attrs))
	for slug, b := range attrs {
		var v omnismithsdk.EntityAttributesInputValueAnyOfValue
		switch x := b.Value.(type) {
		case string:
			v.String = &x
		case bool:
			v.Bool = &x
		default:
			return fmt.Errorf("update entity: unsupported value type %T for %s", b.Value, slug)
		}
		bf := omnismithsdk.NewEntityAttributesInputValueAnyOf(v)
		at := stamp(b.At)
		bf.UpdatedAt = &at
		values[slug] = omnismithsdk.EntityAttributesInputValue{EntityAttributesInputValueAnyOf: bf}
	}
	req := omnismithsdk.NewUpdateEntityRequest()
	req.SetAttributes(values)
	resp, err := c.sdk.EntityAPI.UpdateEntity(ctx, entityID).UpdateEntityRequest(*req).Execute() //nolint:bodyclose // Execute drains and closes the body
	return mapErr("update entity", resp, err)
}

// IngestMetrics sends observations
// by slug, values as decimal strings, explicit timestamps.
func (c *Client) IngestMetrics(ctx context.Context, entityID string, obs []Metric) error {
	values := make([]omnismithsdk.IngestMetricsRequestMetricValuesInner, 0, len(obs))
	for _, o := range obs {
		mv := omnismithsdk.NewIngestMetricsRequestMetricValuesInner()
		mv.SetAttributeSlug(o.Slug)
		mv.SetValue(o.Value)
		mv.SetUpdatedAt(stamp(o.At))
		values = append(values, *mv)
	}
	req := omnismithsdk.NewIngestMetricsRequest()
	req.SetMetricValues(values)
	resp, err := c.sdk.EntityAPI.IngestEntityMetrics(ctx, entityID).IngestMetricsRequest(*req).Execute() //nolint:bodyclose // Execute drains and closes the body
	return mapErr("ingest metrics", resp, err)
}
