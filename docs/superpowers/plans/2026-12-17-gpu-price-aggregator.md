# gpu-price-aggregator Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a Go service that polls Vast.ai, RunPod, AWS spot and Vultr and writes GPU offers, prices and availability into an Omnismith project.

**Architecture:** One binary with `schema` and `run` commands. Sources fetch and parse offers. A poll cycle normalizes the offers, diffs dimensions against in-memory state, upserts changed records in batches and ingests metrics for every listed offer. Generic Omnismith code (SDK wrapper, retries, async-write helper, schema reconciler) is copied from omnistat and keeps its package boundaries.

**Tech Stack:** Go 1.26, `github.com/omnismith-sdk/go` (latest), standard library, `net/http/httptest` for tests, golangci-lint v2, systemd.

**Spec:** `docs/superpowers/specs/2026-12-17-gpu-price-aggregator-design.md`

**Reference code:** `/home/evgenii/dev/omnismith/apps/omnistat` (read `docs/reference/omnismith-api-notes.md` there before Task 2).

## Global Constraints

- Module path: `github.com/omnismith-apps/gpu-price-aggregator`. Binary: `gpu-price-aggregator`.
- Go 1.26. Standard library first. A new dependency needs a reason in its commit message.
- Omnismith access only through `github.com/omnismith-sdk/go`. No hand-written HTTP calls to the Omnismith API.
- No destructive API calls: no `delete`, no `replace`, no schema removal or retyping.
- Secrets only from the environment. `.env` is git-ignored. Never log a token, a key or a full request body.
- Environment: `OMNISMITH_ACCESS_TOKEN`, `OMNISMITH_PROJECT_ID`, `OMNISMITH_BASE_URL` (default `https://api.omnismith.io/v1`), `VAST_API_KEY`.
- Template slugs: `provider`, `gpu_model`, `compute_offer`. Attribute slugs and list options exactly as in the spec, section "Schema".
- Batch writes: at most 100 operations per request, `atomic` false.
- `updated_at` values: RFC 3339 UTC, truncated to microseconds. Metric values are strings.
- Default poll interval: 15 minutes per source. Default ingest concurrency: 4.
- Logging: `log/slog`. Errors wrapped with `%w`. `context.Context` is the first argument of every I/O function.
- Tests never call a real API. Tests cover the critical code listed in each task, nothing more.
- Commits: Conventional Commits, STE subject line, lint with `~/.claude/skills/asd-ste100/scripts/ste-lint.py`.

## Review Focus

1. **A source answers 200 with an empty or changed body** (AWS changes `spot.js`, Vast returns `{"offers": []}`). Expected: the poll is incomplete, nothing is delisted. Test: Task 9 `TestPlan_EmptyCompleteResultDelistsNothing`, Task 7 `TestParse_MalformedFeed`.
2. **An offer with `gpu_count` 0 or a missing price.** Expected: the offer is skipped with a warning, no division by zero, no write. Test: Task 4 `TestValidate_RejectsBadOffers`.
3. **Omnismith fails during a poll** (persistent 5xx or 429 on batch or ingest). Expected: the daemon keeps running, the summary counts the errors, and failed dimension writes are retried on the next poll. Test: Task 10 `TestRunner_FailedUpsertRetriedNextPoll`.
4. **Restart with records already in the project.** Expected: upsert by key updates them, no duplicates. Test: Task 10 `TestRunner_RestartUpdatesExistingRecords`.
5. **An unknown GPU name with spaces, punctuation or non-ASCII characters.** Expected: a valid, stable `gpu_model` key, and the offer is kept. Test: Task 4 `TestUnknownModel_Slug`.

---

## File Structure

```
cmd/gpu-price-aggregator/main.go     entry point only
internal/omni/                       copied from omnistat: SDK wrapper, transport, errors; new: batch.go
internal/omni/omnitest/              copied fake Omnismith API for tests; extended for batch
internal/settle/                     copied unchanged
internal/manifest/                   reduced copy: Kind, Desired, DesiredTemplate, DesiredAttribute
internal/schema/                     copied reconciler: Diff, Apply, Plan rendering
internal/catalog/                    this app's schema (Desired), GPU catalog, jurisdiction mapping
internal/offer/                      Offer type and validation
internal/source/                     Source interface and Result
internal/source/vast/                Vast.ai source + testdata/
internal/source/runpod/              RunPod source + testdata/
internal/source/awsspot/             AWS spot source, instance-type table + testdata/
internal/source/vultr/               Vultr source + testdata/
internal/poll/                       state, diff (pure), runner (writes), daemon loop
internal/config/                     environment and flags
internal/cli/                        commands: version, schema plan|apply, run
deploy/gpu-price-aggregator.service  systemd unit
```

---

### Task 1: Repository skeleton

**Files:**
- Create: `go.mod`, `Makefile`, `.golangci.yml`, `.gitignore`, `.env.example`, `README.md`, `cmd/gpu-price-aggregator/main.go`

**Interfaces:**
- Produces: `make all` (fmt, vet, lint, test, build), `make run ARGS="…"` (sources `./.env` if present), `./bin/gpu-price-aggregator version`.

- [ ] **Step 1:** `go mod init github.com/omnismith-apps/gpu-price-aggregator`, set `go 1.26`.
- [ ] **Step 2:** Copy `Makefile` targets `all`, `build`, `test`, `test-race`, `fmt`, `vet`, `lint`, `tidy`, `run`, `clean`, `help` from omnistat. Drop Windows, release, specs and sandbox targets. Build with `CGO_ENABLED=0` into `./bin/gpu-price-aggregator`, version from `git describe --always --dirty` through `-ldflags -X main.version`.
- [ ] **Step 3:** Copy `.golangci.yml` from omnistat. Set the `goimports` local prefix to the new module path.
- [ ] **Step 4:** `.gitignore`: `.env`, `bin/`, `coverage.out`. `.env.example`: the 4 variables from Global Constraints with placeholder values (`omni_live_...`, `00000000-0000-0000-0000-000000000000`).
- [ ] **Step 5:** `main.go` prints `version` for `gpu-price-aggregator version` and exits 0. Everything else comes in Task 11.
- [ ] **Step 6:** Create `.env` from the old key file without printing it: `cp ~/.config/gpu-aggregator/env .env && chmod 600 .env`. Append the 3 `OMNISMITH_*` lines from `.env.example` with empty values. Check `git status` does not list `.env`. Then `rm -r ~/.config/gpu-aggregator`.
- [ ] **Step 7:** Run `make all`. Expected: green, `./bin/gpu-price-aggregator version` prints a version.
- [ ] **Step 8:** Commit: `chore: add repository skeleton and build targets`.

**User action (not for the agent):** create an Omnismith access token for project "Cloud & GPU Compute Aggregator" and put it and the project id into `.env`. The agent never reads or prints these values.

### Task 2: Omnismith client (copied) with batch upsert

**Files:**
- Copy and adapt: `internal/settle/*`, `internal/omni/{client,transport,errors,entities,publish}.go` and their tests, `internal/omni/omnitest/*`
- Create: `internal/omni/batch.go`, `internal/omni/batch_test.go`

**Interfaces:**
- Produces:
  - `omni.New(s omni.Settings) (*omni.Client, error)` (copied `Settings`).
  - `(*Client).UpsertByKey(ctx, templateSlug, key string, attrs map[string]any) (id string, created bool, err error)`
  - `(*Client).EntityByKey(ctx, templateSlug, key string) (id string, found bool, err error)`
  - `(*Client).IngestMetrics(ctx, entityID string, obs []omni.Metric) error`
  - `(*Client).BatchUpsert(ctx context.Context, ops []omni.Upsert) ([]omni.UpsertResult, error)`
  - `type Metric struct { Slug, Value string; At time.Time }` (moved from omnistat `publish`)
  - `type Backfill struct { Value any; At time.Time }` (moved from omnistat `publish`)
  - `type Upsert struct { Template, Key string; Attrs map[string]any }`
  - `type UpsertResult struct { Key, ID string; Created bool; Err error }`, one per input, in input order
  - `omni.ErrKeyTaken` (moved from omnistat `identity`)
  - `(*Client).ReadSchema`, `CreateTemplate`, `CreateAttribute`, `AddListOption`, `BindAttribute`: copied unchanged, used by Task 3.

- [ ] **Step 1:** Copy `settle` unchanged. Copy the `omni` files and `omnitest`. Remove `FindEntities`, `SetEntityKey`, `EntityChart`, `EntityValues` and the `identity`/`publish`/`collect` imports. Move `Metric`, `Backfill` and `ErrKeyTaken` into `omni`.
- [ ] **Step 2:** `go get github.com/omnismith-sdk/go@latest` and fix compile errors from SDK changes. Record the version in the commit message.
- [ ] **Step 3:** Check whether the SDK still fails to decode an empty `attribute_values` object (omnistat `idDespiteDecodeError`). Keep the workaround and its test only if the copied test still needs it.
- [ ] **Step 4:** Run `go test ./internal/settle/... ./internal/omni/...`. Expected: the copied tests pass.
- [ ] **Step 5: Write the failing tests** in `batch_test.go` against `omnitest` (extend the fake with `POST /entities/batch`, `op: upsert` only):
  - `TestBatchUpsert_CreatesAndUpdates`: 2 ops, one key new and one existing → results `Created` true and false, both with an `ID`.
  - `TestBatchUpsert_PerOpFailure`: the fake fails op 1 with 422 → `results[1].Err` matches `*omni.APIError` with the field, `results[0].Err == nil`, the call itself returns nil.
  - `TestBatchUpsert_RejectsOver100`: 101 ops → error before any request.
- [ ] **Step 6:** Run them. Expected: FAIL, `BatchUpsert` undefined.
- [ ] **Step 7:** Implement `BatchUpsert` in `batch.go` with the SDK's `EntityAPI.BatchWriteEntities`, `atomic` false. Values pass through the same encoding as `UpsertByKey`.
- [ ] **Step 8:** Run `make all`. Expected: green.
- [ ] **Step 9:** Commit: `feat(omni): copy omnistat client and add batch upsert`.

### Task 3: Schema in code

**Files:**
- Copy and reduce: `internal/manifest/{manifest,resolve}.go` → `internal/manifest/desired.go`; `internal/schema/{api,apply,diff,render,schema}.go` and tests
- Create: `internal/catalog/schema.go`, `internal/catalog/schema_test.go`

**Interfaces:**
- Consumes: `omni.Client` schema methods (Task 2).
- Produces:
  - `manifest.Kind` and constants `KindText`, `KindNumber`, `KindBoolean`, `KindDatetime`, `KindList`, `KindMetric`, `KindReference`.
  - `manifest.Desired{Templates []DesiredTemplate; Attributes []DesiredAttribute}`. Keep only the fields `schema` reads: template `Slug, Name, Description`; attribute `Slug, Name, Description, Kind, Options, Templates, Target, Display`.
  - `schema.Diff(manifest.Desired, schema.Current) schema.Plan`, `schema.Apply(ctx, schema.API, manifest.Desired, schema.Current, *slog.Logger) (schema.Result, error)`, `Plan.Text()`, `Plan.JSON()`, `*schema.ConflictError`: copied.
  - `catalog.Desired() manifest.Desired`: the 3 templates of the spec.

- [ ] **Step 1:** Copy and reduce `manifest`. Drop modules, platforms, overrides, host and entity-template fields. Copy `schema` and its tests. Adapt tests that used dropped fields, and delete tests of dropped features only.
- [ ] **Step 2: Write the failing tests** in `catalog/schema_test.go`:
  - `TestDesired_MatchesSpec`: the template slugs are exactly `provider`, `gpu_model`, `compute_offer`. `compute_offer` has exactly the 20 attribute slugs of the spec. `jurisdiction` options are `US, EU, UK, Other`, `billing_type` options are `On-demand, Spot, Interruptible`, `auth_mode` options are `None, Free key`, `vendor` options are `NVIDIA, AMD, Intel, Other`. `provider` and `gpu_model` on `compute_offer` are references with display `name`.
  - `TestDesired_NoChangesAgainstExistingProject`: build a `schema.Current` by hand that mirrors the project as created on 2026-12-17 (same slugs, kinds, options, bindings, references). `schema.Diff(catalog.Desired(), cur)` has no pending actions and no conflicts.
- [ ] **Step 3:** Run them. Expected: FAIL.
- [ ] **Step 4:** Implement `catalog.Desired()`. The `name` attribute is shared by all 3 templates and is their display attribute.
- [ ] **Step 5:** Run `make all`. Expected: green.
- [ ] **Step 6:** Commit: `feat(schema): declare the provider, gpu_model and compute_offer schema`.

### Task 4: Offer type, GPU catalog and jurisdiction

**Files:**
- Create: `internal/offer/offer.go`, `internal/offer/offer_test.go`, `internal/catalog/gpu.go`, `internal/catalog/jurisdiction.go`, `internal/catalog/gpu_test.go`, `internal/catalog/jurisdiction_test.go`

**Interfaces:**
- Produces:
  - `type offer.Billing string` with `OnDemand = "On-demand"`, `Spot = "Spot"`, `Interruptible = "Interruptible"`.
  - `type offer.Jurisdiction string` with `US`, `EU`, `UK`, `Other`.
  - `type offer.Offer struct { Provider, Key, SourceGPUName, Region string; GPUCount int; VRAMPerGPUGB, VCPU, RAMGB, DiskGB, PricePerHourUSD float64; Jurisdiction Jurisdiction; Billing Billing; Available bool; AvailableUnits int; HasUnits bool }`. Zero `VCPU`, `RAMGB`, `DiskGB`, `VRAMPerGPUGB` mean "unknown" and are not written.
  - `(Offer) PricePerGPUHour() float64`
  - `(Offer) Validate() error`: error when `Key` is empty, `GPUCount < 1`, `PricePerHourUSD <= 0` or `Billing` is empty.
  - `type catalog.GPUModel struct { Slug, Name, Vendor string; VRAMGB float64; Aliases []string }`
  - `catalog.LookupGPU(sourceName string) (GPUModel, bool)`: case- and space-insensitive match on `Name` or any alias.
  - `catalog.UnknownGPU(sourceName string) GPUModel`: `Slug` from the name, `Vendor` "Other".
  - `catalog.JurisdictionFromCountry(code string) offer.Jurisdiction`, `catalog.JurisdictionFromAWSRegion(region string) offer.Jurisdiction`

- [ ] **Step 1: Write the failing tests:**
  - `TestValidate_RejectsBadOffers`: `GPUCount` 0, price 0, price negative, empty key, empty billing → each returns an error. A valid offer → nil.
  - `TestPricePerGPUHour`: 8 GPUs at 16.0 → 2.0.
  - `TestLookupGPU`: `"H100 SXM"`, `"NVIDIA H100 80GB HBM3"`, `"h100  sxm"` → slug `h100-sxm`. `"RTX 4090"` → `rtx-4090`. `"A100 SXM4"` → found.
  - `TestUnknownModel_Slug`: `"RTX PRO 6000 S"` → `rtx-pro-6000-s`. `"Tesla V100-SXM2-16GB"` → `tesla-v100-sxm2-16gb`. `"Ünknown GPU!"` → only `[a-z0-9-]`, no leading, trailing or double `-`. `""` → `unknown`. The same input always gives the same slug. Vendor is "Other".
  - `TestJurisdictionFromCountry`: `US` → US, `DE` → EU, `GB` → UK, `CH` → Other, `""` → Other.
  - `TestJurisdictionFromAWSRegion`: `us-east-1` → US, `eu-central-1` → EU, `eu-west-2` → UK, `ap-south-1` → Other.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement. The catalog holds the 8 seeded models of the spec (same slugs, names, VRAM and aliases as in the project) plus the common models that the probes saw: RTX 3090, RTX 4090, RTX 5090, RTX PRO 6000 (WS, S, Max-Q), A100 PCIe/SXM4 40 GB and 80 GB, L40S, L4, A10G, T4, MI300X, MI325X, MI350X. The EU list is the 27 member states as ISO codes.
- [ ] **Step 4:** Run `make all`. Expected: green.
- [ ] **Step 5:** Commit: `feat(catalog): add offer type, GPU catalog and jurisdiction mapping`.

### Task 5: Source interface and Vast.ai source

**Files:**
- Create: `internal/source/source.go`, `internal/source/vast/vast.go`, `internal/source/vast/vast_test.go`, `internal/source/vast/testdata/bundles.json`, `internal/source/vast/testdata/bundles_512.json`

**Interfaces:**
- Consumes: `offer.Offer`, `catalog.JurisdictionFromCountry`.
- Produces:
  - `type source.Result struct { Offers []offer.Offer; Complete bool }`
  - `type source.Source interface { Name() string; Fetch(ctx context.Context) (source.Result, error) }`. `Name()` is the provider key (`vast`, `runpod`, `aws`, `vultr`). On error, `Complete` is false.
  - `vast.New(apiKey string, httpClient *http.Client, baseURL string) *vast.Source`

- [ ] **Step 1:** Save fixtures. Take a real response, keep 20 offers, and keep only the fields the parser reads: `id, machine_id, num_gpus, gpu_name, gpu_ram, cpu_cores_effective, cpu_ram, disk_space, dph_total, geolocation, rentable, rented`. Include 2 asks with the same `machine_id` and `num_gpus` and different prices. Remove `public_ipaddr`, `hostname` and every other host-identifying field. `bundles_512.json`: 512 synthetic offers, all `gpu_name` "RTX 4090".
- [ ] **Step 2: Write the failing tests** with `httptest`:
  - `TestParse_GroupsAsksPerMachineAndCount`: the 2 asks become 1 offer with the lower price, `AvailableUnits` 2, `HasUnits` true, key `vast:<machine_id>:<num_gpus>`.
  - `TestParse_Fields`: `gpu_ram` 32607 MB → `VRAMPerGPUGB` 31.8 (MiB/1024, 1 decimal). `geolocation` "California, US" → `Region` "California, US", `Jurisdiction` US. `Billing` On-demand. `Available` true.
  - `TestFetch_SplitsWhenTruncated`: the server returns 512 offers for the unfiltered query and fewer for per-GPU queries → the source sends per-GPU-name queries and `Complete` is true.
  - `TestFetch_StillAt512IsIncomplete`: a per-GPU query also returns 512 → `Complete` false, offers kept.
  - `TestFetch_HTTPErrorIsIncomplete`: 500 → error, `Complete` false.
  - `TestFetch_SendsBearerKey`: the request has `Authorization: Bearer <key>`.
- [ ] **Step 3:** Run them. Expected: FAIL.
- [ ] **Step 4:** Implement. Query `{"rentable":{"eq":true},"rented":{"eq":false},"limit":10000}` with GET and the `q` parameter. Split on exactly 512 results with `"gpu_name":{"eq":<name>}` for each name seen in the first response. Merge and deduplicate by `id` before grouping.
- [ ] **Step 5:** Run `make all`. Expected: green.
- [ ] **Step 6:** Commit: `feat(source): add Vast.ai source`.

### Task 6: RunPod source

**Files:**
- Create: `internal/source/runpod/runpod.go`, `runpod_test.go`, `testdata/gpu_types.json`

**Interfaces:**
- Consumes: `source.Source`, `source.Result`, `offer.Offer`.
- Produces: `runpod.New(httpClient *http.Client, baseURL string) *runpod.Source`

- [ ] **Step 1:** Save a fixture of the `gpuTypes` query with `lowestPrice(input: {gpuCount: 1, secureCloud: <bool>})`. Keep 6 GPU types, including one with all prices null.
- [ ] **Step 2: Write the failing tests:**
  - `TestParse_OneOfferPerCloudAndBilling`: a type with `uninterruptablePrice` and `minimumBidPrice` in secure cloud → 2 offers, keys `runpod:<id>:secure:on-demand` and `runpod:<id>:secure:spot`, billing On-demand and Spot.
  - `TestParse_NullPriceMeansNoOffer`: null prices → no offer for that billing type.
  - `TestParse_StockStatus`: `stockStatus` null → `Available` false. Any other value → true. `HasUnits` false. `Region` "global", `Jurisdiction` Other, `GPUCount` 1, `VRAMPerGPUGB` from `memoryInGb`.
  - `TestFetch_GraphQLErrorIsIncomplete`: a 200 response with an `errors` array → error, `Complete` false.
- [ ] **Step 3:** Run them. Expected: FAIL.
- [ ] **Step 4:** Implement. One request per cloud (`secureCloud` true and false), so 2 requests per poll. `Complete` only when both succeed.
- [ ] **Step 5:** Run `make all`. Expected: green.
- [ ] **Step 6:** Commit: `feat(source): add RunPod source`.

### Task 7: AWS spot source

**Files:**
- Create: `internal/source/awsspot/awsspot.go`, `instances.go`, `awsspot_test.go`, `testdata/spot.js`

**Interfaces:**
- Consumes: `source.Source`, `offer.Offer`, `catalog.JurisdictionFromAWSRegion`.
- Produces: `awsspot.New(httpClient *http.Client, url string) *awsspot.Source`. Default URL `https://website.spot.ec2.aws.a2z.com/spot.js`.

- [ ] **Step 1:** Save a reduced fixture: the real `callback({...})` wrapper, 2 regions, a few GPU sizes and one non-GPU size, one price `"N/A*"`.
- [ ] **Step 2: Write the failing tests:**
  - `TestParse_GPUInstancesOnly`: `g4dn.xlarge` in `us-east-1` → key `aws:g4dn.xlarge:us-east-1`, GPU name "T4", count 1, Linux price, billing Spot, `Available` true, `Jurisdiction` US. A non-GPU size (`m5.large`) → no offer.
  - `TestParse_NonNumericPriceSkipped`: `"N/A*"` → no offer, no error.
  - `TestParse_RegionCodes`: the feed's region names (for example `eu-ireland` or `eu-west-1`, whatever the real feed uses) map to standard region codes. Unknown names → kept as is, `Jurisdiction` Other.
  - `TestParse_MalformedFeed`: a body without `callback(` or with invalid JSON → error, `Complete` false.
  - `TestParse_UnknownGPUSizeIgnored`: a `p6`-family size that is not in the table → no offer, logged once.
- [ ] **Step 3:** Run them. Expected: FAIL.
- [ ] **Step 4:** Implement. `instances.go` holds `map[string]struct{ GPU string; Count int; VRAMGB float64 }` for the GPU sizes of families `p3`, `p4d`, `p4de`, `p5`, `p5e`, `p5en`, `g4dn`, `g5`, `g6`, `g6e`, `gr6`, filled from the AWS instance-type documentation.
- [ ] **Step 5:** Run `make all`. Expected: green.
- [ ] **Step 6:** Commit: `feat(source): add AWS spot source`.

### Task 8: Vultr source

**Files:**
- Create: `internal/source/vultr/vultr.go`, `vultr_test.go`, `testdata/plans.json`

**Interfaces:**
- Produces: `vultr.New(httpClient *http.Client, baseURL string) *vultr.Source`

- [ ] **Step 1:** Save the real `/v2/plans?per_page=500` response, reduced to the 3 GPU plans and 2 non-GPU plans.
- [ ] **Step 2: Write the failing tests:**
  - `TestParse_GPUPlansOnly`: 3 offers. Key `vultr:<plan id>:global`. GPU name from `gpu_type` without the `NVIDIA_` prefix ("L40S"). `GPUCount` from `gpu_count`, `VRAMPerGPUGB = gpu_vram_gb / gpu_count`, `RAMGB = ram/1024`, `VCPU`, `DiskGB` from `disk`. Price `hourly_cost`. Billing On-demand. `Jurisdiction` Other.
  - `TestFetch_FollowsPagination`: when `meta.links.next` is not empty, the source fetches the next page.
- [ ] **Step 3:** Run them. Expected: FAIL.
- [ ] **Step 4:** Implement.
- [ ] **Step 5:** Run `make all`. Expected: green.
- [ ] **Step 6:** Commit: `feat(source): add Vultr source`.

### Task 9: Poll state and diff (pure logic)

**Files:**
- Create: `internal/poll/state.go`, `internal/poll/plan.go`, `internal/poll/plan_test.go`

**Interfaces:**
- Consumes: `source.Result`, `offer.Offer`, `catalog.GPUModel`.
- Produces:
  - `type poll.Dims struct { Name, Provider, GPUModel, Region, SourceGPUName string; Jurisdiction offer.Jurisdiction; Billing offer.Billing; GPUCount int; VRAMPerGPUGB, TotalVRAMGB, VCPU, RAMGB, DiskGB, PricePerGPUHourCurrent float64; Listed bool }`. Comparable with `==`. Prices rounded to 4 decimal places before they enter `Dims`.
  - `type poll.Record struct { EntityID string; Dims Dims; LastSeenWritten time.Time }`
  - `type poll.State struct` with `Get(key string) (Record, bool)`, `Put(key string, r Record)`, `KeysOf(provider string) []string`.
  - `poll.DimsOf(o offer.Offer, m catalog.GPUModel) Dims`. `GPUModel` is `m.Slug`. `Name` is `<provider display name> <m.Name> x<count> <region> <billing>`, for example `Vast.ai RTX 5090 x1 California, US On-demand`. Provider display names: `vast` Vast.ai, `runpod` RunPod, `aws` AWS, `vultr` Vultr.
  - `type poll.Changes struct { Upserts []PendingUpsert; Metrics []offer.Offer; Delist []string }`
  - `type poll.PendingUpsert struct { Key string; Dims Dims; WriteLastSeen bool }`
  - `poll.Plan(st *State, provider string, res source.Result, gpuModel func(offer.Offer) catalog.GPUModel, now time.Time, lastSeenRefresh time.Duration) Changes`

- [ ] **Step 1: Write the failing tests** (`lastSeenRefresh` = 6 h in all tests):
  - `TestPlan_NewOfferUpsertedWithMetrics`: empty state, 1 offer → 1 upsert with `WriteLastSeen` true, 1 metric entry.
  - `TestPlan_UnchangedOfferOnlyMetrics`: state has the same dims, written 1 h ago → 0 upserts, 1 metric entry.
  - `TestPlan_PriceChangeBelowRoundingIgnored`: price differs by 0.00001 → 0 upserts.
  - `TestPlan_PriceChangeUpserted`: price differs by 0.01 → 1 upsert, `WriteLastSeen` true.
  - `TestPlan_LastSeenRefreshedAfter6h`: same dims, written 7 h ago → 1 upsert with `WriteLastSeen` true.
  - `TestPlan_DelistOnlyWhenComplete`: state has key A, the result lacks A, `Complete` true → `Delist` = [A]. Same with `Complete` false → `Delist` empty.
  - `TestPlan_EmptyCompleteResultDelistsNothing`: state has 3 keys, the result has 0 offers and `Complete` true → `Delist` empty.
  - `TestPlan_DelistedOfferGetsNoMetrics`: state has A with `Listed` false, the result lacks A → no metric, no delist again.
  - `TestPlan_RelistedOfferUpserted`: state has A with `Listed` false, the result has A → 1 upsert with `Listed` true.
  - `TestPlan_OtherProviderUntouched`: state has keys of `aws` and `vast`, the `vast` result lacks the `aws` keys → no delist of `aws` keys.
  - `TestPlan_InvalidOfferSkipped`: an offer that fails `Validate` → no upsert and no metric.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement. `Plan` does not change `State`. The runner updates `State` only after a successful write (Task 10).
- [ ] **Step 4:** Run `make all`. Expected: green.
- [ ] **Step 5:** Commit: `feat(poll): plan dimension writes, metrics and delisting`.

### Task 10: Poll runner (writes)

**Files:**
- Create: `internal/poll/runner.go`, `internal/poll/runner_test.go`

**Interfaces:**
- Consumes: `omni.Client` methods `UpsertByKey`, `BatchUpsert`, `IngestMetrics` (Task 2); `catalog.LookupGPU`, `catalog.UnknownGPU` (Task 4); `poll.Plan` (Task 9).
- Produces:
  - `type poll.Writer interface { UpsertByKey(...); BatchUpsert(...); IngestMetrics(...) }` with the Task 2 signatures. `*omni.Client` satisfies it.
  - `type poll.Summary struct { Source string; Offers, Created, Changed, Delisted, IngestRequests, Errors int; Duration time.Duration }`
  - `poll.NewRunner(w Writer, st *State, log *slog.Logger, opts RunnerOptions) *Runner`, `type RunnerOptions struct { IngestConcurrency int; LastSeenRefresh time.Duration; DryRun bool; Now func() time.Time }`
  - `(*Runner) Bootstrap(ctx) error`: upserts the 4 `provider` records (keys and values from the spec) and caches their ids.
  - `(*Runner) Poll(ctx context.Context, src source.Source) (Summary, error)`

- [ ] **Step 1: Write the failing tests** against `omnitest` (extended in Task 2):
  - `TestRunner_FirstPollCreatesRecords`: a fake source with 3 offers → 3 `compute_offer` records with the right keys, `provider` and `gpu_model` references set, `is_listed` true. Each offer gets one ingest request with `price_per_hour_usd`, `price_per_gpu_hour_usd`, `available` and, when `HasUnits`, `available_units`.
  - `TestRunner_UnknownGPUCreatesModel`: an offer with GPU name "Foo X1" → a `gpu_model` record with key `foo-x1` and vendor "Other". A warning is logged once. The second poll creates nothing new.
  - `TestRunner_BatchesOf100`: 250 new offers → 3 batch requests.
  - `TestRunner_DelistWritesFlagAndZero`: offer A in poll 1, missing in complete poll 2 → `is_listed` false and one `available` "0" observation for A.
  - `TestRunner_FailedUpsertRetriedNextPoll`: the fake rejects one op with 500 in poll 1 → `Summary.Errors` 1, state lacks that key. Poll 2 sends that op again.
  - `TestRunner_RestartUpdatesExistingRecords`: the fake already holds the keys, the state is empty → the batch results say `Created` false, no new records.
  - `TestRunner_IngestConcurrencyBounded`: 20 offers, concurrency 4 → the fake never sees more than 4 ingest requests at the same time.
  - `TestRunner_DryRunWritesNothing`: `DryRun` true → the fake receives no write. The summary has the counts that would be written.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement. Resolve `gpu_model` ids through `UpsertByKey` the first time a slug is used, and cache them. Write `last_seen_at` only when `WriteLastSeen` is true. Delist ops go into the same batches as upserts. Update `State` per successful op only. A `422` or `400` on an op is logged with the key and the field and counted. The poll continues.
- [ ] **Step 4:** Run `make all`. Expected: green.
- [ ] **Step 5:** Commit: `feat(poll): write offers, references and metrics to Omnismith`.

### Task 11: Configuration and commands

**Files:**
- Create: `internal/config/config.go`, `internal/config/config_test.go`, `internal/cli/cli.go`, `internal/cli/schema.go`, `internal/cli/run.go`
- Modify: `cmd/gpu-price-aggregator/main.go`

**Interfaces:**
- Consumes: everything above.
- Produces:
  - `config.Load(args []string, getenv func(string) string) (config.Settings, error)`
  - `type config.Settings struct { BaseURL, Token, ProjectID, VastAPIKey string; Sources []string; Interval map[string]time.Duration; IngestConcurrency int; DryRun, Once, Daemon bool; LogLevel string }`
  - Environment: `AGGREGATOR_SOURCES` (default `vast,runpod,aws,vultr`), `AGGREGATOR_INTERVAL` (default `15m`), `AGGREGATOR_INTERVAL_<SOURCE>` (for example `AGGREGATOR_INTERVAL_VAST=5m`), `AGGREGATOR_INGEST_CONCURRENCY` (default 4), `AGGREGATOR_LOG_LEVEL` (default `info`). Flags with the same names in kebab case override them.
  - Exit codes: 0 success, 1 error, 2 `schema plan` with pending changes.

- [ ] **Step 1: Write the failing tests:**
  - `TestLoad_Defaults`: empty environment plus the 2 required `OMNISMITH_*` values → 4 sources, 15 m each, concurrency 4, base URL default.
  - `TestLoad_PerSourceInterval`: `AGGREGATOR_INTERVAL=5m`, `AGGREGATOR_INTERVAL_VAST=1m` → vast 1 m, others 5 m.
  - `TestLoad_FlagsOverrideEnv`.
  - `TestLoad_Errors`: missing token, unknown source name, interval below 30 s, `vast` enabled without `VAST_API_KEY` → each an error that names the variable.
- [ ] **Step 2:** Run them. Expected: FAIL.
- [ ] **Step 3:** Implement `config`. Implement the commands:
  - `schema plan`: read schema, `schema.Diff(catalog.Desired(), cur)`, print `Plan.Text()`, exit 2 when changes are pending.
  - `schema apply`: `schema.Apply`, print the result.
  - `run`: verify the schema first. When changes are pending, exit 1 with "run `gpu-price-aggregator schema apply`". Then `Bootstrap`. `--once`: one `Poll` per source, print one summary line per source. `--daemon`: one goroutine per source with its own ticker, first poll at start, one summary log line per poll. On SIGTERM or SIGINT, finish the running polls (at most 60 s), then exit 0.
- [ ] **Step 4:** Run `make all`. Expected: green.
- [ ] **Step 5:** Manual check against the real project (the user has filled `.env`):
  - `make run ARGS="schema plan"` → no pending changes, exit 0. If it shows changes, stop and report them to the user. Do not run `schema apply`.
  - `make run ARGS="run --once --dry-run"` → one summary per source, offers > 0 for each source, no writes.
- [ ] **Step 6:** Commit: `feat(cli): add schema and run commands`.

### Task 12: systemd service and README

**Files:**
- Create: `deploy/gpu-price-aggregator.service`
- Modify: `Makefile` (target `install-service`), `README.md`

This task replaces the copied omnistat installer (`service install`, about 1,000 lines with its `service` and `config` dependencies) with a unit file and a Make target. The user must approve this change before the task starts.

- [ ] **Step 1:** Write a systemd user unit: `ExecStart=%h/.local/bin/gpu-price-aggregator run --daemon`, `EnvironmentFile=%h/.config/gpu-price-aggregator/env`, `Restart=on-failure`, `RestartSec=30`, `After=network-online.target`, `NoNewPrivileges=yes`.
- [ ] **Step 2:** `make install-service`: build, copy the binary to `~/.local/bin/`, copy `.env` to `~/.config/gpu-price-aggregator/env` with mode 600, install the unit to `~/.config/systemd/user/`, `systemctl --user daemon-reload`. It does not enable or start the service. The README says to run `loginctl enable-linger $USER` once, so the service keeps running without a login session.
- [ ] **Step 3:** README: what the app does, setup (`.env`, access token, `schema plan`), commands, service install, the ramp (15 m → 5 m → 1 m through `AGGREGATOR_INTERVAL`) with a link to the load-test criteria document in `omnismith/monorepo`.
- [ ] **Step 4:** Run `make install-service` and `systemctl --user cat gpu-price-aggregator`. Expected: the unit is installed and not started.
- [ ] **Step 5:** Commit: `feat(deploy): add systemd user service`.

**Start of the load test is the user's decision.** The first `run` without `--dry-run`, and `systemctl --user enable --now gpu-price-aggregator`, write to production. The agent does not run them without the user's explicit go-ahead.
