package poll_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/omnismith-apps/go-kit/omni"
	"github.com/omnismith-apps/go-kit/omni/omnitest"
	"github.com/omnismith-apps/go-kit/schema"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/poll"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// project starts a fake API with the schema of catalog.Desired and returns
// it with a client and the list option ids.
func project(t *testing.T) (*omnitest.Server, *omni.Client, map[string]map[string]string) {
	t.Helper()
	srv := omnitest.New()
	t.Cleanup(srv.Close)
	d := catalog.Desired()
	byTemplate := map[string][]string{}
	var refs []schema.DesiredAttribute
	for _, a := range d.Attributes {
		if a.Kind == schema.KindReference {
			refs = append(refs, a)
			continue
		}
		typ := string(a.Kind)
		if a.Kind == schema.KindText {
			typ = "string"
		}
		srv.AddAttribute(a.Slug, typ, a.Options...)
		for _, tpl := range a.Templates {
			byTemplate[tpl] = append(byTemplate[tpl], a.Slug)
		}
	}
	for _, tpl := range d.Templates {
		srv.AddTemplate(tpl.Slug, tpl.Name, byTemplate[tpl.Slug]...)
	}
	for _, a := range refs {
		srv.AddReference(a.Slug, a.Target, a.Display)
		for _, tpl := range a.Templates {
			srv.Bind(tpl, a.Slug)
		}
	}
	c, err := omni.New(omni.Settings{BaseURL: srv.URL, Token: omnitest.Token, ProjectID: omnitest.ProjectID, Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	cur, err := c.ReadSchema(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	opts := map[string]map[string]string{}
	for slug, a := range cur.Attributes {
		if len(a.OptionIDs) > 0 {
			opts[slug] = a.OptionIDs
		}
	}
	return srv, c, opts
}

// fakeSource returns its results in order, then the last one again.
type fakeSource struct {
	name    string
	results []source.Result
	calls   int
}

func (f *fakeSource) Name() string { return f.name }

func (f *fakeSource) Fetch(context.Context) (source.Result, error) {
	i := min(f.calls, len(f.results)-1)
	f.calls++
	return f.results[i], nil
}

func offers(n int) []offer.Offer {
	out := make([]offer.Offer, n)
	for i := range out {
		out[i] = vastOffer(fmt.Sprintf("vast:%d:1", i), 0.5+float64(i)/100)
	}
	return out
}

type runEnv struct {
	srv   *omnitest.Server
	opts  map[string]map[string]string
	st    *poll.State
	r     *poll.Runner
	logs  *bytes.Buffer
	clock time.Time
}

func newRun(t *testing.T) *runEnv {
	t.Helper()
	srv, c, opts := project(t)
	env := &runEnv{srv: srv, opts: opts, st: poll.NewState(), logs: &bytes.Buffer{}, clock: now}
	o := poll.RunnerOptions{IngestConcurrency: 4, LastSeenRefresh: refresh, ListOptions: opts, Now: func() time.Time { return env.clock }}
	env.r = poll.NewRunner(c, env.st, slog.New(slog.NewTextHandler(env.logs, nil)), o)
	if err := env.r.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *runEnv) poll(t *testing.T, src source.Source) poll.Summary {
	t.Helper()
	sum, err := e.r.Poll(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func entitiesOf(srv *omnitest.Server, tpl string) map[string]omnitest.EntitySnapshot {
	out := map[string]omnitest.EntitySnapshot{}
	for _, e := range srv.Entities() {
		if e.TemplateSlug == tpl {
			out[e.ExternalKey] = e
		}
	}
	return out
}

// requestsTo counts the requests whose method and path match.
func requestsTo(srv *omnitest.Server, method, pathPart string) []omnitest.Request {
	var out []omnitest.Request
	for _, r := range srv.Requests() {
		if r.Method == method && strings.Contains(r.Path, pathPart) {
			out = append(out, r)
		}
	}
	return out
}

func metricSlugs(t *testing.T, body string) map[string]string {
	t.Helper()
	var req struct {
		MetricValues []struct {
			Slug  string `json:"attribute_slug"`
			Value string `json:"value"`
		} `json:"metric_values"`
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range req.MetricValues {
		out[m.Slug] = m.Value
	}
	return out
}

func TestRunner_BootstrapProviders(t *testing.T) {
	env := newRun(t)
	prov := entitiesOf(env.srv, "provider")
	if len(prov) != 4 {
		t.Fatalf("providers: %+v", prov)
	}
	vast := prov["vast"]
	if vast.Values["name"] != "Vast.ai" || vast.Values["website"] != "https://vast.ai" || vast.Values["auth_mode"] != env.opts["auth_mode"]["Free key"] {
		t.Fatalf("vast: %+v", vast.Values)
	}
	if aws := prov["aws"]; aws.Values["auth_mode"] != env.opts["auth_mode"]["None"] {
		t.Fatalf("aws: %+v", aws.Values)
	}
}

func TestRunner_BootstrapUpsertsOnlyTheEnabledProviders(t *testing.T) {
	srv, c, opts := project(t)
	r := poll.NewRunner(c, poll.NewState(), slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		poll.RunnerOptions{ListOptions: opts, Providers: []string{"vast", "vultr"}})
	if err := r.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	prov := entitiesOf(srv, "provider")
	if len(prov) != 2 || prov["vast"].ExternalKey == "" || prov["vultr"].ExternalKey == "" {
		t.Fatalf("providers: %+v", prov)
	}
}

func TestRunner_FirstPollCreatesRecords(t *testing.T) {
	env := newRun(t)
	src := &fakeSource{name: "vast", results: []source.Result{{Offers: offers(3), Complete: true}}}
	sum := env.poll(t, src)
	if sum.Offers != 3 || sum.Created != 3 || sum.Changed != 0 || sum.Errors != 0 || sum.IngestRequests != 3 || sum.Source != "vast" {
		t.Fatalf("summary: %+v", sum)
	}
	recs := entitiesOf(env.srv, "compute_offer")
	if len(recs) != 3 {
		t.Fatalf("records: %d", len(recs))
	}
	provID := entitiesOf(env.srv, "provider")["vast"].ID
	modelID := entitiesOf(env.srv, "gpu_model")["rtx-5090"].ID
	r := recs["vast:1:1"]
	v := r.Values
	if v["provider"] != provID || v["gpu_model"] != modelID || v["is_listed"] != true {
		t.Fatalf("references and listing: %+v", v)
	}
	if v["name"] != "Vast.ai RTX 5090 x1 California, US On-demand" || v["billing_type"] != env.opts["billing_type"]["On-demand"] || v["jurisdiction"] != env.opts["jurisdiction"]["US"] {
		t.Fatalf("values: %+v", v)
	}
	if v["last_seen_at"] != "2026-12-17T12:00:00Z" {
		t.Fatalf("last_seen_at: %v", v["last_seen_at"])
	}
	ingests := requestsTo(env.srv, "POST", "/metrics")
	if len(ingests) != 3 {
		t.Fatalf("ingest requests: %d", len(ingests))
	}
	got := env.srv.EntityMetrics(r.ID)
	if got["price_per_hour_usd"][0].Value != "0.51" || got["price_per_gpu_hour_usd"][0].Value != "0.51" ||
		got["available"][0].Value != "1" || got["available_units"][0].Value != "1" {
		t.Fatalf("metrics: %+v", got)
	}
	if got["available"][0].UpdatedAt != "2026-12-17T12:00:00Z" {
		t.Fatalf("metric time: %+v", got["available"][0])
	}
}

func TestRunner_NoUnitsNoUnitsMetric(t *testing.T) {
	env := newRun(t)
	o := vastOffer("vast:1:1", 0.5)
	o.HasUnits = false
	env.poll(t, &fakeSource{name: "vast", results: []source.Result{{Offers: []offer.Offer{o}, Complete: true}}})
	ingests := requestsTo(env.srv, "POST", "/metrics")
	if len(ingests) != 1 {
		t.Fatalf("ingests: %d", len(ingests))
	}
	if m := metricSlugs(t, ingests[0].Body); len(m) != 3 || m["available_units"] != "" {
		t.Fatalf("metrics: %v", m)
	}
}

func TestRunner_UnknownGPUCreatesModel(t *testing.T) {
	env := newRun(t)
	o := vastOffer("vast:1:1", 0.5)
	o.SourceGPUName = "Foo X1"
	src := &fakeSource{name: "vast", results: []source.Result{{Offers: []offer.Offer{o}, Complete: true}}}
	env.poll(t, src)
	m, ok := entitiesOf(env.srv, "gpu_model")["foo-x1"]
	if !ok || m.Values["vendor"] != env.opts["vendor"]["Other"] || m.Values["name"] != "Foo X1" {
		t.Fatalf("gpu_model: %+v %v", m, ok)
	}
	if n := strings.Count(env.logs.String(), "Foo X1"); n != 1 {
		t.Fatalf("want one warning, got %d:\n%s", n, env.logs.String())
	}
	before := len(env.srv.Entities())
	byKey := len(requestsTo(env.srv, "PUT", "/by-key"))
	env.clock = env.clock.Add(15 * time.Minute)
	env.poll(t, src)
	if len(env.srv.Entities()) != before || len(requestsTo(env.srv, "PUT", "/by-key")) != byKey {
		t.Fatal("the second poll must create nothing and must not resolve the model again")
	}
	if n := strings.Count(env.logs.String(), "Foo X1"); n != 1 {
		t.Fatalf("want one warning after 2 polls, got %d", n)
	}
}

func TestRunner_BatchesOf100(t *testing.T) {
	env := newRun(t)
	sum := env.poll(t, &fakeSource{name: "vast", results: []source.Result{{Offers: offers(250), Complete: true}}})
	if n := len(requestsTo(env.srv, "POST", "/entities/batch")); n != 3 {
		t.Fatalf("batch requests: %d", n)
	}
	if sum.Created != 250 || len(entitiesOf(env.srv, "compute_offer")) != 250 {
		t.Fatalf("summary: %+v", sum)
	}
}

func TestRunner_UnchangedOfferOnlyIngests(t *testing.T) {
	env := newRun(t)
	src := &fakeSource{name: "vast", results: []source.Result{{Offers: offers(2), Complete: true}}}
	env.poll(t, src)
	batches := len(requestsTo(env.srv, "POST", "/entities/batch"))
	env.clock = env.clock.Add(15 * time.Minute)
	sum := env.poll(t, src)
	if sum.Created != 0 || sum.Changed != 0 || sum.IngestRequests != 2 {
		t.Fatalf("summary: %+v", sum)
	}
	if len(requestsTo(env.srv, "POST", "/entities/batch")) != batches {
		t.Fatal("an unchanged poll must send no batch")
	}
}

// opAttrs returns the attributes of the operation for key in the last batch.
func opAttrs(t *testing.T, srv *omnitest.Server, key string) map[string]any {
	t.Helper()
	batches := requestsTo(srv, "POST", "/entities/batch")
	var body struct {
		Operations []struct {
			Key        string         `json:"external_key"`
			Attributes map[string]any `json:"attributes"`
		} `json:"operations"`
	}
	if err := json.Unmarshal([]byte(batches[len(batches)-1].Body), &body); err != nil {
		t.Fatal(err)
	}
	for _, op := range body.Operations {
		if op.Key == key {
			return op.Attributes
		}
	}
	t.Fatalf("no operation for %s in the last batch", key)
	return nil
}

// requiredLinks are the attributes that the project rule "Required offer
// links" requires. The platform can check the rule against a stored record
// that lags the writes, so every write sends them.
var requiredLinks = []string{"provider", "gpu_model", "billing_type"}

func hasLinks(t *testing.T, attrs map[string]any) {
	t.Helper()
	for _, slug := range requiredLinks {
		if v, _ := attrs[slug].(string); v == "" {
			t.Fatalf("no %s in the write: %v", slug, attrs)
		}
	}
}

func TestRunner_ChangeWritesOnlyChangedValues(t *testing.T) {
	env := newRun(t)
	a := vastOffer("vast:1:1", 0.5)
	b := a
	b.PricePerHourUSD = 0.6
	src := &fakeSource{name: "vast", results: []source.Result{{Offers: []offer.Offer{a}, Complete: true}, {Offers: []offer.Offer{b}, Complete: true}}}
	env.poll(t, src)
	env.clock = env.clock.Add(15 * time.Minute)
	sum := env.poll(t, src)
	if sum.Changed != 1 {
		t.Fatalf("summary: %+v", sum)
	}
	batches := requestsTo(env.srv, "POST", "/entities/batch")
	var body struct {
		Operations []struct {
			Attributes map[string]any `json:"attributes"`
		} `json:"operations"`
	}
	if err := json.Unmarshal([]byte(batches[len(batches)-1].Body), &body); err != nil {
		t.Fatal(err)
	}
	attrs := body.Operations[0].Attributes
	if len(attrs) != 5 || attrs["price_per_gpu_hour_current"] == nil || attrs["last_seen_at"] != "2026-12-17T12:15:00Z" {
		t.Fatalf("want only the changed price, last_seen_at and the required links: %v", attrs)
	}
	hasLinks(t, attrs)
}

func TestRunner_DelistWritesFlagAndZero(t *testing.T) {
	env := newRun(t)
	a, b := vastOffer("vast:A:1", 0.5), vastOffer("vast:B:1", 0.5)
	src := &fakeSource{name: "vast", results: []source.Result{
		{Offers: []offer.Offer{a, b}, Complete: true},
		{Offers: []offer.Offer{b}, Complete: true},
	}}
	env.poll(t, src)
	env.clock = env.clock.Add(15 * time.Minute)
	sum := env.poll(t, src)
	if sum.Delisted != 1 || sum.Errors != 0 {
		t.Fatalf("summary: %+v", sum)
	}
	hasLinks(t, opAttrs(t, env.srv, "vast:A:1"))
	rec := entitiesOf(env.srv, "compute_offer")["vast:A:1"]
	if rec.Values["is_listed"] != false {
		t.Fatalf("is_listed: %v", rec.Values["is_listed"])
	}
	got := env.srv.EntityMetrics(rec.ID)["available"]
	if len(got) != 2 || got[1].Value != "0" {
		t.Fatalf("available: %+v", got)
	}
	// A third poll sends nothing more for A.
	n := len(env.srv.EntityMetrics(rec.ID)["available"])
	env.clock = env.clock.Add(15 * time.Minute)
	if sum := env.poll(t, src); sum.Delisted != 0 {
		t.Fatalf("delisted again: %+v", sum)
	}
	if len(env.srv.EntityMetrics(rec.ID)["available"]) != n {
		t.Fatal("a delisted offer gets no more metrics")
	}
}

func TestRunner_FailedUpsertRetriedNextPoll(t *testing.T) {
	env := newRun(t)
	src := &fakeSource{name: "vast", results: []source.Result{{Offers: offers(3), Complete: true}}}
	env.srv.FailBatchKey("vast:1:1", 500)
	sum := env.poll(t, src)
	if sum.Errors != 1 || sum.Created != 2 {
		t.Fatalf("summary: %+v", sum)
	}
	if _, ok := env.st.Get("vast:1:1"); ok {
		t.Fatal("a failed write must not enter the state")
	}
	if !strings.Contains(env.logs.String(), "vast:1:1") {
		t.Fatalf("the failure must be logged with its key:\n%s", env.logs.String())
	}
	env.clock = env.clock.Add(15 * time.Minute)
	sum = env.poll(t, src)
	if sum.Errors != 0 || sum.Created != 1 {
		t.Fatalf("second poll: %+v", sum)
	}
	if _, ok := env.st.Get("vast:1:1"); !ok {
		t.Fatal("the retried write must enter the state")
	}
}

func TestRunner_RejectedOpLogsField(t *testing.T) {
	env := newRun(t)
	env.srv.FailBatchKey("vast:1:1", 422)
	sum := env.poll(t, &fakeSource{name: "vast", results: []source.Result{{Offers: offers(2), Complete: true}}})
	if sum.Errors != 1 {
		t.Fatalf("summary: %+v", sum)
	}
	if !strings.Contains(env.logs.String(), "attributes.") {
		t.Fatalf("the field must be logged:\n%s", env.logs.String())
	}
}

func TestRunner_RestartUpdatesExistingRecords(t *testing.T) {
	env := newRun(t)
	src := &fakeSource{name: "vast", results: []source.Result{{Offers: offers(3), Complete: true}}}
	env.poll(t, src)
	// A new runner with an empty state, as after a restart.
	srv := env.srv
	c2, err := omni.New(omni.Settings{BaseURL: srv.URL, Token: omnitest.Token, ProjectID: omnitest.ProjectID, Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	r2 := poll.NewRunner(c2, poll.NewState(), slog.New(slog.DiscardHandler), poll.RunnerOptions{
		IngestConcurrency: 4, LastSeenRefresh: refresh, ListOptions: env.opts, Now: func() time.Time { return now.Add(time.Hour) },
	})
	if err := r2.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	sum, err := r2.Poll(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Created != 0 || sum.Changed != 3 || sum.Errors != 0 {
		t.Fatalf("summary: %+v", sum)
	}
	if n := len(entitiesOf(srv, "compute_offer")); n != 3 {
		t.Fatalf("records: %d", n)
	}
	if n := len(entitiesOf(srv, "provider")); n != 4 {
		t.Fatalf("providers: %d", n)
	}
}

func TestRunner_IngestConcurrencyBounded(t *testing.T) {
	env := newRun(t)
	env.srv.IngestDelay = 20 * time.Millisecond
	sum := env.poll(t, &fakeSource{name: "vast", results: []source.Result{{Offers: offers(20), Complete: true}}})
	if sum.IngestRequests != 20 {
		t.Fatalf("summary: %+v", sum)
	}
	if m := env.srv.MaxIngestInFlight(); m > 4 || m < 2 {
		t.Fatalf("max concurrent ingests: %d, want 2..4", m)
	}
}

func TestRunner_DryRunWritesNothing(t *testing.T) {
	srv, c, opts := project(t)
	r := poll.NewRunner(c, poll.NewState(), slog.New(slog.DiscardHandler), poll.RunnerOptions{
		IngestConcurrency: 4, LastSeenRefresh: refresh, ListOptions: opts, DryRun: true, Now: func() time.Time { return now },
	})
	if err := r.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	sum, err := r.Poll(context.Background(), &fakeSource{name: "vast", results: []source.Result{{Offers: offers(5), Complete: true}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range srv.Requests() {
		if req.Method != "GET" {
			t.Fatalf("dry run sent a write: %s %s", req.Method, req.Path)
		}
	}
	if sum.Created != 5 || sum.IngestRequests != 5 || sum.Offers != 5 {
		t.Fatalf("summary: %+v", sum)
	}
}

func TestRunner_FetchErrorCounted(t *testing.T) {
	env := newRun(t)
	sum, err := env.r.Poll(context.Background(), errSource{})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 1 || sum.Offers != 0 {
		t.Fatalf("summary: %+v", sum)
	}
}

type errSource struct{}

func (errSource) Name() string { return "vast" }
func (errSource) Fetch(context.Context) (source.Result, error) {
	return source.Result{}, fmt.Errorf("boom")
}

type slowSource struct{ fakeSource }

func (s *slowSource) Fetch(ctx context.Context) (source.Result, error) {
	time.Sleep(20 * time.Millisecond)
	return s.fakeSource.Fetch(ctx)
}

func TestRunner_SummaryHasDuration(t *testing.T) {
	env := newRun(t)
	sum := env.poll(t, &slowSource{fakeSource{name: "vast", results: []source.Result{{Offers: offers(1), Complete: true}}}})
	if sum.Duration < 20*time.Millisecond {
		t.Fatalf("duration: %v", sum.Duration)
	}
}

func TestRunner_RestartDelistsOfferGoneWhileDown(t *testing.T) {
	env := newRun(t)
	a, b := vastOffer("vast:A:1", 0.5), vastOffer("vast:B:1", 0.5)
	env.poll(t, &fakeSource{name: "vast", results: []source.Result{{Offers: []offer.Offer{a, b}, Complete: true}}})
	aws := vastOffer("aws:p4d.24xlarge:us-east-1", 2)
	aws.Provider, aws.Region = "aws", "us-east-1"
	env.poll(t, &fakeSource{name: "aws", results: []source.Result{{Offers: []offer.Offer{aws}, Complete: true}}})

	// A new runner, as after a restart. The state comes from the project.
	c2, err := omni.New(omni.Settings{BaseURL: env.srv.URL, Token: omnitest.Token, ProjectID: omnitest.ProjectID, Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	st := poll.NewState()
	n, err := poll.Seed(context.Background(), c2, st)
	if err != nil || n != 3 {
		t.Fatalf("seed: %d, %v", n, err)
	}
	r2 := poll.NewRunner(c2, st, slog.New(slog.DiscardHandler), poll.RunnerOptions{
		IngestConcurrency: 4, LastSeenRefresh: refresh, ListOptions: env.opts, Now: func() time.Time { return now.Add(time.Hour) },
	})
	sum, err := r2.Poll(context.Background(), &fakeSource{name: "vast", results: []source.Result{{Offers: []offer.Offer{b}, Complete: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Created != 0 || sum.Changed != 1 || sum.Delisted != 1 || sum.Errors != 0 {
		t.Fatalf("summary: %+v", sum)
	}
	recs := entitiesOf(env.srv, "compute_offer")
	delist := opAttrs(t, env.srv, "vast:A:1")
	for _, slug := range requiredLinks {
		if delist[slug] != recs["vast:A:1"].Values[slug] {
			t.Fatalf("delist of a seeded record: %s = %v, want %v", slug, delist[slug], recs["vast:A:1"].Values[slug])
		}
	}
	if recs["vast:A:1"].Values["is_listed"] != false {
		t.Fatalf("A is_listed: %v", recs["vast:A:1"].Values["is_listed"])
	}
	if recs[aws.Key].Values["is_listed"] != true {
		t.Fatal("a vast poll must not delist an aws record")
	}
	// The first write of a seeded key sends all values, because the
	// values in the project are unknown.
	batches := requestsTo(env.srv, "POST", "/entities/batch")
	last := batches[len(batches)-1].Body
	if !strings.Contains(last, `"vast:B:1"`) || !strings.Contains(last, `"gpu_count"`) || !strings.Contains(last, `"provider"`) {
		t.Fatalf("B write after restart: %s", last)
	}
}

func TestRunner_DelistIngestFailureLogsOfferKey(t *testing.T) {
	env := newRun(t)
	a, b := vastOffer("vast:A:1", 0.5), vastOffer("vast:B:1", 0.5)
	src := &fakeSource{name: "vast", results: []source.Result{
		{Offers: []offer.Offer{a, b}, Complete: true},
		{Offers: []offer.Offer{b}, Complete: true},
	}}
	env.poll(t, src)
	id := entitiesOf(env.srv, "compute_offer")["vast:A:1"].ID
	env.srv.FailNext(omnitest.Fault{Method: "POST", PathPrefix: "/entities/" + id + "/metrics", Status: 422,
		Body: `{"title":"Unprocessable","status":422}`})
	env.clock = env.clock.Add(15 * time.Minute)
	env.poll(t, src)
	if !strings.Contains(env.logs.String(), `key=vast:A:1`) {
		t.Fatalf("the failed delist ingest must log the offer key:\n%s", env.logs.String())
	}
}
