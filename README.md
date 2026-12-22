# gpu-price-aggregator

A Go service that polls 4 public GPU price sources and writes the offers,
prices and availability into an [Omnismith](https://omnismith.io) project:

| Source | What it reads | One record per |
|---|---|---|
| Vast.ai | `console.vast.ai/api/v0/bundles/` (needs a free API key) | machine and GPU count |
| RunPod | the public GraphQL `gpuTypes` query | GPU type, cloud and billing type |
| AWS spot | the `spot.js` feed of the spot price page | GPU instance type and region |
| Vultr | `api.vultr.com/v2/plans` | GPU plan |

Each offer is one `compute_offer` record with references to its `provider` and
`gpu_model`. Dimensions (hardware, region, jurisdiction, billing type, current
price) are written only when they change. Prices and availability are metric
time series, written on every poll. An offer that leaves a source gets
`is_listed = false`, but only after a poll that fetched the full list.

The main purpose is a sustained, realistic load test of Omnismith. The success
criteria are in the `omnismith/monorepo` repository, file
`plans-and-notes/technical/gpu-aggregator-load-test.md`. The design is in
[docs/superpowers/specs/2026-12-17-gpu-price-aggregator-design.md](docs/superpowers/specs/2026-12-17-gpu-price-aggregator-design.md).

## Setup

1. Copy `.env.example` to `.env` and fill it. `.env` is git-ignored.

   | Variable | Value |
   |---|---|
   | `OMNISMITH_ACCESS_TOKEN` | An Omnismith access token for the project |
   | `OMNISMITH_PROJECT_ID` | The project id |
   | `OMNISMITH_BASE_URL` | Optional. Default `https://api.omnismith.io/v1` |
   | `VAST_API_KEY` | A Vast.ai API key. Needed only when the `vast` source is on |

2. Check the project schema:

   ```bash
   make run ARGS="schema plan"
   ```

   `no changes` (exit 0) means the project is ready. Exit 2 means that
   templates, attributes or list options are missing. To create them
   (additive only, nothing is deleted or retyped):

   ```bash
   make run ARGS="schema apply"
   ```

3. Do one poll without writes:

   ```bash
   make run ARGS="run --once --dry-run"
   ```

## Commands

```
gpu-price-aggregator version
gpu-price-aggregator schema plan            # exit 2 when changes are pending
gpu-price-aggregator schema apply           # create what is missing, additive only
gpu-price-aggregator run --once [--dry-run] # one poll of every source
gpu-price-aggregator run --daemon           # every source on its own interval
```

`run` reads the schema first and stops when it is not complete.

| Environment variable | Flag | Default |
|---|---|---|
| `AGGREGATOR_SOURCES` | `--sources` | `vast,runpod,vultr` |
| `AGGREGATOR_INTERVAL` | `--interval` | `15m` (at least `30s`) |
| `AGGREGATOR_INTERVAL_<SOURCE>` | `--interval-<source>` | the value of `AGGREGATOR_INTERVAL` |
| `AGGREGATOR_INGEST_CONCURRENCY` | `--ingest-concurrency` | `4` |
| `AGGREGATOR_LOG_LEVEL` | `--log-level` | `info` |

The `aws` source is off by default. The last change of the AWS `spot.js` feed
was on 2024-05-13, so its prices are not current.

A flag overrides its environment variable. Each poll logs one summary line:
source, offers, created, changed, delisted, ingest requests, errors and
duration.

## Run as a service

The service is a systemd user unit on the host that runs the aggregator.

```bash
make install-service
```

This builds the binary and copies:

- the binary to `~/.local/bin/gpu-price-aggregator`
- `.env` to `~/.config/gpu-price-aggregator/env` (mode 600)
- the unit to `~/.config/systemd/user/gpu-price-aggregator.service`

It does not enable or start the service. Run this once, so that the service
keeps running without a login session:

```bash
loginctl enable-linger $USER
```

Start the service and read its log:

```bash
systemctl --user enable --now gpu-price-aggregator
```

```bash
journalctl --user -u gpu-price-aggregator -f
```

After a change to `.env`, run `make install-service` again and restart the
service.

## Load ramp

Raise the poll rate in steps through `AGGREGATOR_INTERVAL` in `.env`, then
reinstall and restart:

1. `15m`: the default.
2. `5m`.
3. `1m`.

Move to the next step only when the criteria of the load-test document hold.
With about 3,000 offers, one poll of all sources sends about 3,000 ingest
requests. That is about 3.3 requests per second at `15m` and about 50 per
second at `1m`.

With the default ingest concurrency of 4, the first production poll of Vast
(about 2,600 offers) took about 4 minutes. So the `5m` step is near the limit,
and the `1m` step needs a higher `AGGREGATOR_INGEST_CONCURRENCY`. Keep it well
below 100, because Postgres on the production node has `max_connections = 100`.
The daemon logs a warning when a poll takes longer than its interval. The
ticker then drops ticks, and the real request rate is lower than the step
says.

At start, the service reads the listed offers from the project. The first
complete poll of each provider then delists the offers that went away while
the service did not run. The search index of the project can lag the most
recent writes, so an offer written just before a restart can stay listed
until the next restart.

## Development

```bash
make all        # fmt, vet, lint, test, build
make test-race
```

Tests never call a real API. The Omnismith API is faked with `net/http/httptest`
(`omnitest` from [go-kit](https://github.com/omnismith-apps/go-kit)). The source parsers use saved responses in
`internal/source/*/testdata`.
