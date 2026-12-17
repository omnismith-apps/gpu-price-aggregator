# gpu-price-aggregator: design

> Date: 2026-12-17
> Status: draft, waiting for approval

## Intent

`gpu-price-aggregator` polls public cloud GPU price sources and writes the offers and their prices into the Omnismith project "Cloud & GPU Compute Aggregator".

It has two purposes:

1. **Primary: a load test of Omnismith.** The aggregator runs 24/7 for at least 7 days and produces a sustained, realistic write load. The success criteria are in `omnismith/monorepo`, file `plans-and-notes/technical/gpu-aggregator-load-test.md`.
2. **Secondary: a dataset for a later public GPU price catalog.** Price and availability history is the valuable part.

The aggregator is a third-party application. It uses only the public Omnismith API through the official Go SDK. It changes nothing in `omnismith/infra`, in the production cluster or in the Omnismith monorepo.

## Goals

- Poll 4 sources: Vast.ai, RunPod, AWS spot and Vultr.
- Keep one `compute_offer` record per offer, with its hardware, region, jurisdiction and billing type.
- Write prices and availability as metric time series on every poll.
- Mark offers that leave a source as not listed. Keep their records and history.
- Own the project schema in code, like omnistat: `schema plan` and `schema apply`, additive only.
- Run as a systemd service on the user's mini PC, 24/7, with a poll interval per source.
- Let the operator raise the poll rate in steps: 15 minutes, then 5 minutes, then 1 minute.

## Non-goals

- Lambda Cloud. Its API key needs a credit card on the account.
- A public UI, landing page or API. The Omnismith app with read-only access is enough for now.
- Omnismith dashboards, automations or alerts.
- Backfill of past prices.
- Spec-driven process, ADRs and release packaging (goreleaser). The project is a test project.
- Full test coverage. Tests cover the critical code only (see Testing).

## Anti-goals

- **Load that does not look like a real client.** Example: a write of every dimension on every poll. That load tests the outbox and the change history, not the metric pipeline, and it does not match how a real customer would use the platform.
- **Gaps in the data that come from the aggregator, not from the platform.** During the 7-day test, an aggregator failure must be visible in its log and must not look like a platform failure.
- **Wrong delisting.** An offer must not get `is_listed = false` because one poll failed or returned a partial list.
- **Destructive API calls.** No `delete`, no `replace`, no schema removal or retyping.

## Constraints

- **Language and SDK:** Go 1.26, `github.com/omnismith-sdk/go`, latest version (1.0.20 on 2026-12-17). omnistat pins 1.0.18.
- **Host:** the user's mini PC, Linux with systemd, always on.
- **Secrets:** a git-ignored `.env` in the repository root. The repository has `.env.example` without values. Variables: `OMNISMITH_ACCESS_TOKEN`, `OMNISMITH_PROJECT_ID`, `OMNISMITH_BASE_URL`, `VAST_API_KEY`. The Vast key moves from `~/.config/gpu-aggregator/env` into `.env`. After the move, that folder is deleted.
- **Platform facts (from omnistat `docs/reference/omnismith-api-notes.md`):**
  - Every write is processed asynchronously. Search and reads lag behind a write by about 100–300 ms. Never create a record again because a read did not show it.
  - Lookup by `external_key` does not lag.
  - `updated_at` accepts at most microsecond precision.
  - Metric values are sent as strings.
  - SDK 1.0.18 fails to decode an empty `attribute_values` object. Check whether 1.0.20 fixed it.
- **Production node limits:** Postgres has `max_connections = 100`, and the node has about 5 GB of free memory. The aggregator limits its own concurrency (see Write path).

## Approaches considered

### Write path

1. **Hybrid (chosen).** Dimensions go through `POST /entities/batch` with `op: upsert`, only when a value changes. Metrics go through `POST /entities/{id}/metrics` on every poll.
   - It loads both paths the way a real client would. The outbox and the change history grow only with real changes.
   - It costs one ingest request per offer per poll.
2. **Batch only.** Every poll upserts every offer with its metrics, 100 offers per request.
   - Few requests and simpler code.
   - Every record changes on every poll. At a 1-minute poll that is about 1 million outbox and history rows per day. Rejected: see the first anti-goal.

### Where it runs

1. **The user's mini PC, always on (chosen).** Free, and the user controls it.
2. A separate VPS. Rejected: costs money, no advantage over an always-on mini PC.
3. GitHub Actions schedule. Rejected: the minimum interval is 5 minutes, and runs start late.

### Language and reuse

1. **Go, with code copied from omnistat (chosen).** omnistat already has the SDK wrapper, the async-write helpers, the schema reconciler and the systemd installer.
2. Python with the Python SDK. Rejected: nothing to reuse, and deployment needs a runtime.
3. A shared library extracted from omnistat first. Rejected for now: good idea, but it is a separate project. The copied packages keep their package boundaries, so a later move into a shared library stays easy.

### Schema ownership

1. **Schema in code, like omnistat (chosen).** `schema plan` and `schema apply`. The aggregator can run against any project.
2. Verify only. Rejected by the user.

## Design

### Commands

The binary is `gpu-price-aggregator`, the repository name, as omnistat does. The short name `gpa` is already the binary of GNU Privacy Assistant in common Linux distributions.

```
gpu-price-aggregator schema plan              # what would be created; exit 2 = changes pending
gpu-price-aggregator schema apply             # create what is missing, additive only
gpu-price-aggregator run --once [--dry-run]   # one poll of every source
gpu-price-aggregator run --daemon             # every source on its own interval
gpu-price-aggregator service install          # systemd service, as in omnistat
```

`run` reconciles the schema in verify mode first. When something is missing, it stops with a clear error and tells the operator to run `schema apply`.

### Schema

The manifest in code must match the schema that already exists in the project. Against that project, `schema apply` must be a no-op. A conflict (same slug, different kind or data type) is an error for the operator.

| Template | Attributes |
|---|---|
| `provider` | `name` (text, display attribute), `website` (text), `auth_mode` (list: None, Free key) |
| `gpu_model` | `name` (text, display attribute), `vendor` (list: NVIDIA, AMD, Intel, Other), `vram_gb` (number), `aliases` (text) |
| `compute_offer` | `name` (text, display attribute); `provider` (reference to `provider`); `gpu_model` (reference to `gpu_model`); `gpu_count`, `vram_per_gpu_gb`, `total_vram_gb`, `vcpu`, `ram_gb`, `disk_gb`, `price_per_gpu_hour_current` (number); `region`, `source_gpu_name` (text); `jurisdiction` (list: US, EU, UK, Other); `billing_type` (list: On-demand, Spot, Interruptible); `is_listed` (boolean); `last_seen_at` (datetime); metrics `price_per_hour_usd`, `price_per_gpu_hour_usd`, `available`, `available_units` |

The project also has a rule on `compute_offer`: `provider`, `gpu_model` and `billing_type` are required. The aggregator does not manage rules. Every write must satisfy this rule.

The workspace "GPU Market" and its 4 views exist in the project. The aggregator does not manage workspaces or views.

### Records and keys

- **provider:** keys `vast`, `runpod`, `aws`, `vultr`. They already exist. The aggregator upserts them at startup so that a new project also gets them.
- **gpu_model:** the key is the normalized model slug, for example `h100-sxm` or `rtx-4090`. A catalog in code maps source names to slugs and holds the vendor, VRAM and aliases. An unknown source name creates a new `gpu_model` record with a slug made from the name and vendor `Other`. The aggregator logs it, so the operator can add it to the catalog. An offer is never dropped because its GPU model is unknown.
- **compute_offer:** the key has the form `<provider>:<offer>:<region>`. Per source:

| Source | Endpoint and auth | One record per | Key |
|---|---|---|---|
| Vast.ai | `GET console.vast.ai/api/v0/bundles/`, `Authorization: Bearer $VAST_API_KEY` | machine and GPU count | `vast:<machine_id>:<num_gpus>` |
| RunPod | `POST api.runpod.io/graphql`, query `gpuTypes { lowestPrice }`, no auth | GPU type, cloud (secure or community) and billing type | `runpod:<gpu_type_id>:<cloud>:<billing>` |
| AWS spot | `GET website.spot.ec2.aws.a2z.com/spot.js`, no auth | GPU instance type and region | `aws:<instance_type>:<region>` |
| Vultr | `GET api.vultr.com/v2/plans`, no auth | GPU plan | `vultr:<plan_id>:global` |

Facts from probes on 2026-12-17 that shape this table:

- **Vast.ai with the key returns at most 512 offers per query.** `limit: 10000` still gave 512, with `truncated: false`. When a query returns 512 offers, the source must split it, for example one query per GPU name, until each query returns fewer than 512.
- **Vast.ai can list several asks for the same machine and GPU count** (3 of 512 on 2026-12-17). They differ in `id` and `gpu_ids`. The record takes the lowest price, and `available_units` is the number of asks.
- The Vast `id` of an offer changes over time, so it is not part of the key.
- RunPod `lowestPrice` gives `uninterruptablePrice` (on-demand), `minimumBidPrice` (spot) and `stockStatus`. A null price means no offer of that billing type.
- `spot.js` gives Linux spot prices per instance size and region. It has no GPU data and no capacity data. A table in code maps GPU instance types (`p4d`, `p5`, `g5`, `g6`, …) to GPU model and count. The feed is not an official API and can change without notice.
- Vultr returns 3 GPU plans and no locations.

### Jurisdiction

- Vast.ai: from the country at the end of `geolocation` ("California, US" → US). EU member states → EU. GB → UK. Anything else → Other.
- AWS: from the region code. `eu-west-2` (London) → UK. Other `eu-*` → EU. `us-*` → US. Anything else → Other.
- RunPod and Vultr: no location in the data → Other.

### Poll cycle (per source)

1. Fetch and parse. The source returns its offers and a flag `complete`. `complete` is true only when every request succeeded, every response parsed, and no query was truncated.
2. Normalize every offer: GPU model slug, jurisdiction, `price_per_gpu_hour_usd = price_per_hour_usd / gpu_count`.
3. Diff the dimensions against the in-memory state. A dimension "changed" when its value differs after rounding (prices to 4 decimal places).
4. Upsert new and changed records through batch, 100 operations per request.
5. Ingest metrics for every listed offer: `price_per_hour_usd`, `price_per_gpu_hour_usd`, `available`, and `available_units` when the source gives it.
6. Only when `complete` is true: every offer of this source that is in the state but not in this poll gets `is_listed = false` and one metric `available = 0`. On the next polls it gets no more metrics until it comes back.
7. Log one summary line per poll: source, offers, created, changed, delisted, ingest requests, errors, duration.

`last_seen_at` changes on every poll. To keep it out of the outbox, the aggregator writes it only together with another dimension change, or when the stored value is older than 6 hours.

### State

The state is in memory only: the last written dimensions per offer key and the entity id from the write response. After a restart, the first poll of each source writes all its dimensions once. That is about 1,100 records, one time. There is no local database.

### Write limits

- Ingest requests run in a bounded worker pool. Default: 4 concurrent requests, configurable.
- Retries copy omnistat: bounded, with jitter. A `429` or `503` waits and retries. A `422` is logged with the field and the offer key, and the aggregator does not retry it. A `400` is a bug: log it, do not retry.
- Expected load with about 1,100 offers: about 1,100 ingest requests per poll. That is about 1.2 requests per second at a 15-minute poll and about 18 per second at a 1-minute poll.

### Configuration

- Precedence as in omnistat: flags, then environment (including `.env`), then a config file.
- Per-source settings: `enabled` and `interval` (default 15 minutes).
- Global: ingest concurrency, Omnismith base URL.

### Reuse from omnistat

Copy these packages and keep their boundaries. They are candidates for a later shared SDK package:

- the SDK wrapper (`internal/omni`), including the empty-`attribute_values` workaround if SDK 1.0.20 still needs it;
- `internal/settle`;
- the schema reconciler (`internal/schema`) and only the manifest types that it needs;
- the systemd installer (`internal/systemd`) and the `service install` command;
- the config and `.env` loading (`internal/config`), reduced to what this app needs;
- the retry and ingest-chunking code from the publisher.

Do not copy the module, provider, host identity and scheduler concepts. They are built around one host and do not fit a set of offers from several sources. Write the sources, the normalization, the diff and the poll cycle fresh for this application.

### Testing

Tests cover only the critical code:

- each source parser, against a saved response file in `testdata/`;
- GPU name normalization and jurisdiction mapping;
- the diff and delisting logic, including "no delisting when `complete` is false";
- the schema manifest: `schema plan` against a fake project that already has the schema gives no changes;
- the copied packages keep the tests that they have in omnistat.

The Omnismith API is faked with `net/http/httptest`. Tests never call the real API.

## Left to the builder

- The exact Vast query split when a query returns 512 offers.
- The instance-type table for AWS GPU instances.
- The content of the GPU name catalog beyond the 8 seeded models.
- The systemd unit details and how `service install` handles `.env` (the secrets must be readable only by the service user).
- The config file format, if one is needed at all.
