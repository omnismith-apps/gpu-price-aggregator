package poll

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/omnismith-apps/go-kit/omni"

	"github.com/omnismith-apps/gpu-price-aggregator/internal/catalog"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/offer"
	"github.com/omnismith-apps/gpu-price-aggregator/internal/source"
)

// Writer is the part of the Omnismith client that a poll uses.
// *omni.Client satisfies it.
type Writer interface {
	UpsertByKey(ctx context.Context, templateSlug, key string, attrs map[string]any) (id string, created bool, err error)
	BatchUpsert(ctx context.Context, ops []omni.Upsert) ([]omni.UpsertResult, error)
	IngestMetrics(ctx context.Context, entityID string, obs []omni.Metric) error
}

var _ Writer = (*omni.Client)(nil)

// Summary counts what one poll of one source did. In a dry run it counts
// what the poll would do.
type Summary struct {
	Source                                                     string
	Offers, Created, Changed, Delisted, IngestRequests, Errors int
	Complete                                                   bool
	Duration                                                   time.Duration
}

// RunnerOptions configure a Runner.
type RunnerOptions struct {
	// IngestConcurrency is the most metric ingest requests at the same time.
	IngestConcurrency int
	// LastSeenRefresh is the age after which last_seen_at is written again
	// without another change.
	LastSeenRefresh time.Duration
	// DryRun makes the runner fetch and plan, but write nothing.
	DryRun bool
	// Now returns the poll time. Nil means time.Now.
	Now func() time.Time
	// ListOptions maps a list attribute slug and an option value to the
	// list item id, which is the value that a list attribute takes.
	ListOptions map[string]map[string]string
	// Providers are the provider keys that Bootstrap upserts. Nil means all.
	Providers []string
}

// maxErrorLogs limits the ingest errors that one poll logs one by one.
const maxErrorLogs = 5

// Runner writes the polls of all sources into one project.
type Runner struct {
	w    Writer
	st   *State
	log  *slog.Logger
	opts RunnerOptions

	mu          sync.Mutex
	providerIDs map[string]string
	modelIDs    map[string]string
	models      map[string]catalog.GPUModel
	warned      map[string]bool
}

// NewRunner makes a runner.
func NewRunner(w Writer, st *State, log *slog.Logger, opts RunnerOptions) *Runner {
	if opts.IngestConcurrency < 1 {
		opts.IngestConcurrency = 1
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Runner{
		w: w, st: st, log: log, opts: opts,
		providerIDs: map[string]string{}, modelIDs: map[string]string{},
		models: map[string]catalog.GPUModel{}, warned: map[string]bool{},
	}
}

// Bootstrap upserts the provider records of the enabled sources and keeps
// their ids. In a dry run it writes nothing.
func (r *Runner) Bootstrap(ctx context.Context) error {
	if r.opts.DryRun {
		return nil
	}
	for _, p := range catalog.Providers {
		if r.opts.Providers != nil && !slices.Contains(r.opts.Providers, p.Key) {
			continue
		}
		if _, err := r.providerID(ctx, p.Key); err != nil {
			return err
		}
	}
	return nil
}

// providerID returns the id of a provider record, and upserts the record
// the first time.
func (r *Runner) providerID(ctx context.Context, key string) (string, error) {
	r.mu.Lock()
	id, ok := r.providerIDs[key]
	r.mu.Unlock()
	if ok {
		return id, nil
	}
	var p *catalog.Provider
	for i := range catalog.Providers {
		if catalog.Providers[i].Key == key {
			p = &catalog.Providers[i]
		}
	}
	if p == nil {
		return "", fmt.Errorf("provider %q is not in the catalog", key)
	}
	id, _, err := r.w.UpsertByKey(ctx, catalog.TemplateProvider, p.Key, map[string]any{
		"name": p.Name, "website": p.Website, "auth_mode": r.option("auth_mode", p.AuthMode),
	})
	if err != nil {
		return "", fmt.Errorf("upsert provider %s: %w", key, err)
	}
	r.mu.Lock()
	r.providerIDs[key] = id
	r.mu.Unlock()
	return id, nil
}

// gpuModel returns the model of an offer. It logs a GPU name that the
// catalog does not know, once per name.
func (r *Runner) gpuModel(o offer.Offer) catalog.GPUModel {
	m, ok := catalog.LookupGPU(o.SourceGPUName)
	if !ok {
		m = catalog.UnknownGPU(o.SourceGPUName)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, seen := r.models[m.Slug]; !seen {
		r.models[m.Slug] = m
	}
	if !ok && !r.warned[o.SourceGPUName] {
		r.warned[o.SourceGPUName] = true
		// The gpu_model record is created or updated by its key. The catalog
		// in code gives the vendor, VRAM and aliases, so add the name there.
		r.log.Warn("GPU name not in the code catalog: gpu_model record uses vendor Other and no VRAM",
			"source", o.Provider, "source_gpu_name", o.SourceGPUName, "gpu_model", m.Slug)
	}
	return m
}

// modelID returns the id of a gpu_model record, and upserts the record the
// first time that a poll uses its slug.
func (r *Runner) modelID(ctx context.Context, slug string) (string, error) {
	r.mu.Lock()
	id, ok := r.modelIDs[slug]
	m, known := r.models[slug]
	r.mu.Unlock()
	if ok {
		return id, nil
	}
	if !known {
		return "", fmt.Errorf("gpu model %q was not planned", slug)
	}
	attrs := map[string]any{"name": m.Name, "vendor": r.option("vendor", m.Vendor)}
	if m.VRAMGB > 0 {
		attrs["vram_gb"] = m.VRAMGB
	}
	if len(m.Aliases) > 0 {
		attrs["aliases"] = strings.Join(m.Aliases, ", ")
	}
	id, _, err := r.w.UpsertByKey(ctx, catalog.TemplateGPUModel, slug, attrs)
	if err != nil {
		return "", fmt.Errorf("upsert gpu model %s: %w", slug, err)
	}
	r.mu.Lock()
	r.modelIDs[slug] = id
	r.mu.Unlock()
	return id, nil
}

// option returns the list item id of a list value. Without a known id it
// returns the value itself.
func (r *Runner) option(attr, value string) string {
	if id, ok := r.opts.ListOptions[attr][value]; ok {
		return id
	}
	return value
}

// write is one operation of a batch and what to do when it succeeds.
type write struct {
	op      omni.Upsert
	dims    Dims
	links   map[string]string
	delist  bool
	setSeen bool
}

// Poll fetches one source, writes the changed records and ingests the metrics.
// An error of the fetch or of a write is logged and counted in the summary.
// The poll goes on with what it can do.
func (r *Runner) Poll(ctx context.Context, src source.Source) (sum Summary, err error) {
	started := time.Now()
	now := r.opts.Now().UTC()
	name := src.Name()
	sum = Summary{Source: name}
	defer func() {
		sum.Duration = time.Since(started)
		r.log.Info("poll", "source", sum.Source, "offers", sum.Offers, "complete", sum.Complete,
			"created", sum.Created, "changed", sum.Changed, "delisted", sum.Delisted,
			"ingest_requests", sum.IngestRequests, "errors", sum.Errors,
			"duration", sum.Duration.Round(time.Millisecond).String(), "dry_run", r.opts.DryRun)
	}()

	res, fetchErr := src.Fetch(ctx)
	if fetchErr != nil {
		sum.Errors++
		res.Complete = false
		r.log.Warn("fetch failed: offers kept, no delisting", "source", name, "offers", len(res.Offers), "error", fetchErr)
	}
	sum.Complete = res.Complete
	ch := Plan(r.st, name, res, r.gpuModel, now, r.opts.LastSeenRefresh)
	sum.Offers = len(ch.Metrics)
	for _, e := range ch.Skipped {
		r.log.Warn("offer skipped", "source", name, "reason", e.Error())
	}

	if r.opts.DryRun {
		for _, u := range ch.Upserts {
			if _, ok := r.st.Get(u.Key); ok {
				sum.Changed++
			} else {
				sum.Created++
			}
		}
		sum.Delisted = len(ch.Delist)
		sum.IngestRequests = len(ch.Metrics) + len(ch.Delist)
		return sum, nil
	}

	writes := r.writes(ctx, name, ch, now, &sum)
	delisted := r.applyWrites(ctx, writes, now, &sum)

	r.ingest(ctx, name, ch.Metrics, delisted, now, &sum)
	return sum, nil
}

// writes builds the batch operations of the upserts and the delistings.
func (r *Runner) writes(ctx context.Context, name string, ch Changes, now time.Time, sum *Summary) []write {
	var out []write
	if len(ch.Upserts) > 0 {
		providerID, err := r.providerID(ctx, name)
		if err != nil {
			sum.Errors += len(ch.Upserts)
			r.log.Error("no provider record: the changed offers are not written", "source", name, "offers", len(ch.Upserts), "error", err)
		} else {
			for _, u := range ch.Upserts {
				modelID, err := r.modelID(ctx, u.Dims.GPUModel)
				if err != nil {
					sum.Errors++
					r.log.Error("no gpu_model record: the offer is not written", "source", name, "key", u.Key, "error", err)
					continue
				}
				var prev *Dims
				if rec, ok := r.st.Get(u.Key); ok && !rec.Seeded {
					prev = &rec.Dims
				}
				attrs := r.offerAttrs(u.Dims, prev)
				links := map[string]string{
					"provider": providerID, "gpu_model": modelID,
					"billing_type": r.option("billing_type", string(u.Dims.Billing)),
				}
				for slug, id := range links {
					attrs[slug] = id
				}
				if u.WriteLastSeen {
					attrs["last_seen_at"] = stamp(now)
				}
				out = append(out, write{
					op:   omni.Upsert{Template: catalog.TemplateOffer, Key: u.Key, Attrs: attrs},
					dims: u.Dims, links: links, setSeen: u.WriteLastSeen,
				})
			}
		}
	}
	for _, key := range ch.Delist {
		rec, _ := r.st.Get(key)
		dims := rec.Dims
		dims.Listed = false
		attrs := map[string]any{"is_listed": false}
		for slug, id := range rec.Links {
			if id != "" {
				attrs[slug] = id
			}
		}
		out = append(out, write{
			op:   omni.Upsert{Template: catalog.TemplateOffer, Key: key, Attrs: attrs},
			dims: dims, delist: true,
		})
	}
	return out
}

// keyedID is the offer key and the entity id of one record.
type keyedID struct{ key, id string }

// applyWrites sends the writes in batches and updates the state for each
// write that succeeded. It returns the delisted records.
func (r *Runner) applyWrites(ctx context.Context, writes []write, now time.Time, sum *Summary) []keyedID {
	var delisted []keyedID
	for start := 0; start < len(writes); start += omni.MaxBatch {
		chunk := writes[start:min(start+omni.MaxBatch, len(writes))]
		ops := make([]omni.Upsert, len(chunk))
		for i, w := range chunk {
			ops[i] = w.op
		}
		results, err := r.w.BatchUpsert(ctx, ops)
		if err != nil {
			sum.Errors += len(chunk)
			r.log.Error("batch write failed: the operations are sent again next poll", "operations", len(chunk), "error", err)
			continue
		}
		for i, w := range chunk {
			res := results[i]
			if res.Err != nil {
				sum.Errors++
				r.logWriteError(w.op.Key, res.Err)
				continue
			}
			rec, had := r.st.Get(w.op.Key)
			rec.EntityID = res.ID
			rec.Dims = w.dims
			if !w.delist {
				rec.Seeded = false // a full write: the dims are now known
				rec.Links = w.links
			}
			if w.setSeen || !had {
				rec.LastSeenWritten = now
			}
			r.st.Put(w.op.Key, rec)
			switch {
			case w.delist:
				sum.Delisted++
				delisted = append(delisted, keyedID{key: w.op.Key, id: res.ID})
			case res.Created:
				sum.Created++
			default:
				sum.Changed++
			}
		}
	}
	return delisted
}

// logWriteError logs a refused operation with its key, status and fields.
func (r *Runner) logWriteError(key string, err error) {
	var ae *omni.APIError
	if errors.As(err, &ae) {
		fields := make([]string, 0, len(ae.Fields))
		for f, msgs := range ae.Fields {
			fields = append(fields, f+": "+strings.Join(msgs, ", "))
		}
		r.log.Error("write refused: sent again next poll", "key", key, "status", ae.Status, "fields", strings.Join(fields, "; "), "error", err)
		return
	}
	r.log.Error("write failed: sent again next poll", "key", key, "error", err)
}

// offerAttrs returns the attribute values of a compute_offer record, except
// RequiredLinks: the caller adds them to every write. With a previous state
// it returns only the values that changed. A zero hardware value is unknown
// and is not written.
func (r *Runner) offerAttrs(d Dims, prev *Dims) map[string]any {
	attrs := map[string]any{}
	changed := func(f func(Dims) any) bool { return prev == nil || f(*prev) != f(d) }
	if changed(func(x Dims) any { return x.Name }) {
		attrs["name"] = d.Name
	}
	if changed(func(x Dims) any { return x.GPUCount }) {
		attrs["gpu_count"] = d.GPUCount
	}
	for _, n := range []struct {
		slug string
		get  func(Dims) float64
	}{
		{"vram_per_gpu_gb", func(x Dims) float64 { return x.VRAMPerGPUGB }},
		{"total_vram_gb", func(x Dims) float64 { return x.TotalVRAMGB }},
		{"vcpu", func(x Dims) float64 { return x.VCPU }},
		{"ram_gb", func(x Dims) float64 { return x.RAMGB }},
		{"disk_gb", func(x Dims) float64 { return x.DiskGB }},
		{"price_per_gpu_hour_current", func(x Dims) float64 { return x.PricePerGPUHourCurrent }},
	} {
		v := n.get(d)
		if v > 0 && (prev == nil || n.get(*prev) != v) {
			attrs[n.slug] = v
		}
	}
	if changed(func(x Dims) any { return x.Region }) {
		attrs["region"] = d.Region
	}
	if changed(func(x Dims) any { return x.SourceGPUName }) {
		attrs["source_gpu_name"] = d.SourceGPUName
	}
	if changed(func(x Dims) any { return x.Jurisdiction }) {
		attrs["jurisdiction"] = r.option("jurisdiction", string(d.Jurisdiction))
	}
	if changed(func(x Dims) any { return x.Listed }) {
		attrs["is_listed"] = d.Listed
	}
	return attrs
}

// ingest sends the metric observations: one request per listed offer, and
// one "available 0" request per record delisted in this poll.
func (r *Runner) ingest(ctx context.Context, name string, offers []offer.Offer, delisted []keyedID, now time.Time, sum *Summary) {
	type job struct {
		key, id string
		obs     []omni.Metric
	}
	var jobs []job
	for _, o := range offers {
		rec, ok := r.st.Get(o.Key)
		if !ok || rec.EntityID == "" {
			continue // the record write failed: counted there
		}
		jobs = append(jobs, job{key: o.Key, id: rec.EntityID, obs: observations(o, now)})
	}
	for _, d := range delisted {
		jobs = append(jobs, job{key: d.key, id: d.id, obs: []omni.Metric{{Slug: "available", Value: "0", At: now}}})
	}
	var requests, failures atomic.Int64
	sem := make(chan struct{}, r.opts.IngestConcurrency)
	var wg sync.WaitGroup
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			requests.Add(1)
			if err := r.w.IngestMetrics(ctx, j.id, j.obs); err != nil {
				if failures.Add(1) <= maxErrorLogs {
					r.log.Error("metric ingest failed", "source", name, "key", j.key, "error", err)
				}
			}
		}()
	}
	wg.Wait()
	sum.IngestRequests += int(requests.Load())
	sum.Errors += int(failures.Load())
	if n := failures.Load(); n > maxErrorLogs {
		r.log.Error("more metric ingests failed", "source", name, "not_logged", n-maxErrorLogs)
	}
}

// observations are the metric values of one offer at one time.
func observations(o offer.Offer, at time.Time) []omni.Metric {
	available := "0"
	if o.Available {
		available = "1"
	}
	obs := []omni.Metric{
		{Slug: "price_per_hour_usd", Value: decimal(o.PricePerHourUSD), At: at},
		{Slug: "price_per_gpu_hour_usd", Value: decimal(o.PricePerGPUHour()), At: at},
		{Slug: "available", Value: available, At: at},
	}
	if o.HasUnits {
		obs = append(obs, omni.Metric{Slug: "available_units", Value: strconv.Itoa(o.AvailableUnits), At: at})
	}
	return obs
}

// decimal renders a metric value with at most 6 decimal places.
func decimal(v float64) string {
	return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
}

// stamp renders a datetime value: RFC 3339, UTC, at most microseconds.
func stamp(t time.Time) string {
	return t.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
}
