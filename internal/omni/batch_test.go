package omni_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/omni"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/omni/omnitest"
)

func batchServer(t *testing.T) (*omnitest.Server, *omni.Client) {
	t.Helper()
	srv := omnitest.New()
	t.Cleanup(srv.Close)
	srv.AddAttribute("name", "string")
	srv.AddAttribute("gpu_count", "number")
	srv.AddTemplate("compute_offer", "Compute offer", "name", "gpu_count")
	return srv, newClient(t, srv, omnitest.Token, omnitest.ProjectID)
}

func TestBatchUpsert_CreatesAndUpdates(t *testing.T) {
	srv, c := batchServer(t)
	existing := srv.AddEntity("compute_offer", map[string]any{"name": "old"}, "")
	srv.SetEntityKey(existing, "vast:1:1")

	res, err := c.BatchUpsert(context.Background(), []omni.Upsert{
		{Template: "compute_offer", Key: "vast:2:1", Attrs: map[string]any{"name": "new", "gpu_count": 1}},
		{Template: "compute_offer", Key: "vast:1:1", Attrs: map[string]any{"name": "changed", "gpu_count": 2.5}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("results: %+v", res)
	}
	if res[0].Key != "vast:2:1" || !res[0].Created || res[0].ID == "" || res[0].Err != nil {
		t.Fatalf("result 0: %+v", res[0])
	}
	if res[1].Key != "vast:1:1" || res[1].Created || res[1].ID != existing || res[1].Err != nil {
		t.Fatalf("result 1: %+v", res[1])
	}
	if v := srv.EntityValues(existing); v["name"] != "changed" || fmt.Sprint(v["gpu_count"]) != "2.5" {
		t.Fatalf("stored: %v", v)
	}
	reqs := srv.Requests()
	if last := reqs[len(reqs)-1]; last.Method != "POST" || last.Path != "/entities/batch" {
		t.Fatalf("request: %+v", last)
	}
}

func TestBatchUpsert_PerOpFailure(t *testing.T) {
	srv, c := batchServer(t)
	srv.FailBatchKey("vast:9:1", 422)

	res, err := c.BatchUpsert(context.Background(), []omni.Upsert{
		{Template: "compute_offer", Key: "vast:8:1", Attrs: map[string]any{"name": "ok"}},
		{Template: "compute_offer", Key: "vast:9:1", Attrs: map[string]any{"name": "bad"}},
	})
	if err != nil {
		t.Fatalf("a per-op failure must not fail the call: %v", err)
	}
	if res[0].Err != nil || res[0].ID == "" {
		t.Fatalf("result 0: %+v", res[0])
	}
	var ae *omni.APIError
	if !errors.As(res[1].Err, &ae) || ae.Status != 422 || len(ae.Fields["attributes.name"]) == 0 {
		t.Fatalf("result 1: want *APIError 422 with a field, got %v", res[1].Err)
	}
	if !errors.Is(res[1].Err, omni.ErrValidation) {
		t.Fatalf("result 1 must match ErrValidation: %v", res[1].Err)
	}
}

func TestBatchUpsert_RejectsOver100(t *testing.T) {
	srv, c := batchServer(t)
	ops := make([]omni.Upsert, 101)
	for i := range ops {
		ops[i] = omni.Upsert{Template: "compute_offer", Key: fmt.Sprintf("k%d", i), Attrs: map[string]any{}}
	}
	n := len(srv.Requests())
	if _, err := c.BatchUpsert(context.Background(), ops); err == nil {
		t.Fatal("101 ops must be rejected")
	}
	if len(srv.Requests()) != n {
		t.Fatal("no request may be sent")
	}
}

// The index of a result is optional in the API. Without it, the results
// are in input order.
func TestBatchUpsert_ResultsWithoutIndex(t *testing.T) {
	srv, c := batchServer(t)
	srv.OmitBatchIndex = true
	srv.FailBatchKey("vast:2:1", 422)
	res, err := c.BatchUpsert(context.Background(), []omni.Upsert{
		{Template: "compute_offer", Key: "vast:1:1", Attrs: map[string]any{"name": "a"}},
		{Template: "compute_offer", Key: "vast:2:1", Attrs: map[string]any{"name": "b"}},
		{Template: "compute_offer", Key: "vast:3:1", Attrs: map[string]any{"name": "c"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err != nil || res[0].ID == "" || res[1].Err == nil || res[2].Err != nil || res[2].ID == "" || res[0].ID == res[2].ID {
		t.Fatalf("results: %+v", res)
	}
}

func TestRecordsWhereTrue_ReadsAllPagesWithLinks(t *testing.T) {
	srv := omnitest.New()
	t.Cleanup(srv.Close)
	srv.AddAttribute("is_listed", "boolean")
	srv.AddAttribute("billing_type", "list", "On-demand")
	srv.AddTemplate("provider", "Provider")
	srv.AddReference("provider", "provider", "")
	srv.AddTemplate("compute_offer", "Compute offer", "is_listed", "billing_type", "provider")
	providerID := srv.AddEntity("provider", map[string]any{}, "")
	billingID := srv.Attributes()[1].OptionIDs["On-demand"]
	want := map[string]string{}
	for i := range 250 {
		key := fmt.Sprintf("vast:%d:1", i)
		want[key] = srv.AddEntity("compute_offer", map[string]any{"is_listed": true, "provider": providerID, "billing_type": billingID}, "")
		srv.SetEntityKey(want[key], key)
	}
	for i := range 2 {
		id := srv.AddEntity("compute_offer", map[string]any{"is_listed": false}, "")
		srv.SetEntityKey(id, fmt.Sprintf("vast:delisted%d:1", i))
	}
	c := newClient(t, srv, omnitest.Token, omnitest.ProjectID)

	got, err := c.RecordsWhereTrue(context.Background(), "compute_offer", "is_listed", "provider", "billing_type")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("records: got %d, want %d", len(got), len(want))
	}
	for _, e := range got {
		if want[e.Key] != e.ID {
			t.Fatalf("record %+v: want id %q", e, want[e.Key])
		}
		if e.Links["provider"] != providerID || e.Links["billing_type"] != billingID {
			t.Fatalf("record %+v: links", e)
		}
	}
}
