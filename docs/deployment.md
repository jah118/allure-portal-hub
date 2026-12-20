# Deployment and maintenance

Start with the [local setup](../README.md#start-locally).
Use **one portal replica** with fresh portal and Storage volumes; importing existing Storage is unsupported.
Reports and metadata are public. Publish only trusted test content.

## Deploy with HTTPS

1. Set separate hostnames in `.env` **before creating project tokens**:

   ```dotenv
   BASE_URL=https://hub.example.com
   REPORT_BASE_URL=https://reports.example.com
   ```

2. Configure HTTPS at your reverse proxy or ingress:

   | Hostname              | Upstream         |
   | --------------------- | ---------------- |
   | `hub.example.com`     | `127.0.0.1:8080` |
   | `reports.example.com` | `127.0.0.1:8081` |

   A containerized proxy should join the Compose network and use `portal:8080` / `portal:8081`.
   Keep Storage private. Use different hostnames without URL path prefixes.

3. Run `docker compose up --build -d`. Check `docker compose ps` and `/healthz` on the portal.
   Read startup errors with `docker compose logs portal storage`.

The portal and publisher support amd64 and arm64. Storage needs amd64 emulation on ARM64.
Docker Desktop includes it; on Linux, install it if needed with
`docker run --privileged --rm tonistiigi/binfmt --install amd64`.

## Use released images

Choose an existing tag from [Releases](https://github.com/jah118/allure-portal-hub/releases).
Both images are public on GHCR and need no registry login.

Set `PORTAL_IMAGE=ghcr.io/jah118/allure-portal-hub:VERSION` in `.env`, replacing `VERSION` with your chosen tag.
Run `docker compose pull`, then `docker compose up -d --no-build`.
The publisher image for CI is `ghcr.io/jah118/allure-portal-hub-ci:VERSION`.
Pin versions and back up both volumes before upgrading.

Each release image has a signed [SLSA build provenance](https://slsa.dev/provenance) attestation.
Check that an image was built by this repository's release workflow before you deploy it:

```sh
gh attestation verify oci://ghcr.io/jah118/allure-portal-hub:VERSION --repo jah118/allure-portal-hub
```

The same bundles are attached to each release as `.intoto.jsonl` files, for checks without the GitHub API (`--bundle`).

## Use an external Storage

Run only the portal against Allure Report Storage hosted elsewhere, such as the
[Cloudflare Worker](https://allurereport.org/docs/guides/self-hosted-storage-cloudflare/).
`.env` supplies values, but cannot remove the bundled `storage` service or the portal's wait for it.
[`compose.external-storage.yaml`](../compose.external-storage.yaml) is the same portal without them.

1. Configure that Storage with `ACCESS_TOKEN` equal to your `STORAGE_BOOTSTRAP_TOKEN` and
   `PUBLIC_URL` equal to your `REPORT_BASE_URL`. The portal refuses tokens that embed another origin.
   `STORAGE_SIGNING_SECRET` stays with that Storage; leave it out of this `.env`.
2. Add to `.env`, so plain `docker compose` commands use the portal-only file:

   ```sh
   COMPOSE_FILE=compose.external-storage.yaml
   COMPOSE_PROJECT_NAME=hub-external
   STORAGE_URL=https://storage.example.com
   ```

   `COMPOSE_PROJECT_NAME` gives this setup its own `portal-data` volume. Do not reuse a volume
   from the bundled Storage: its projects point at reports the new Storage does not have.

3. Run `docker compose up -d`. Check that only `portal` is listed by `docker compose config --services`.

Without the `COMPOSE_FILE` line, pass the file each time: `docker compose -f compose.external-storage.yaml up -d`.
Remove both `COMPOSE_` lines to return to the bundled Storage.
Reports and assets on that Storage are public at its own origin as well as through the portal.
Back up `portal-data` here and the Storage's data where it runs.

## Settings

Use [`.env.example`](../.env.example) as the starting point. Keep `.env` out of Git.
Apply changes with `docker compose up -d`; `docker compose restart` does not reload the environment.

| Setting                                       | Default / purpose                                                                 |
| --------------------------------------------- | --------------------------------------------------------------------------------- |
| `ADMIN_USER`, `ADMIN_PASSWORD`                | `admin`; at least 15 password characters for the first administrator              |
| `STORAGE_BOOTSTRAP_TOKEN`                     | Required, at least 32 bytes; shared with Storage as `ACCESS_TOKEN`                |
| `STORAGE_SIGNING_SECRET`                      | Separate random secret, at least 32 characters; signs Storage tokens              |
| `BASE_URL`, `REPORT_BASE_URL`                 | `http://localhost:8080`, `http://localhost:8081`                                  |
| `MAX_UPLOAD_BYTES`                            | `262144000` (250 MiB per file)                                                    |
| `LOG_LEVEL`, `LOG_FORMAT`                     | `info`, `json`; levels: `debug`, `info`, `warn`, `error`; formats: `json`, `text` |
| `RECONCILE_INTERVAL`                          | `1m` between background repair passes                                             |
| `RECONCILE_TIMEOUT`, `RECONCILE_ITEM_TIMEOUT` | `50s` per pass, `5s` per item                                                     |
| `DRAFT_TTL`                                   | `24h` before cleaning up inactive unfinished reports                              |
| `SHUTDOWN_TIMEOUT`                            | `20s` for HTTP shutdown                                                           |
| `SESSION_TTL`                                 | `12h`; applies to new sign-ins                                                    |
| `ANONYMOUS_PROJECTS`                          | `false`; `true` lets anyone create a project and receive one token                |
| `AUTO_CREATE_PROJECTS`                        | `false`; `true` enables a shared token that creates projects on first publish     |
| `REPORT_RETENTION_MAX_REPORTS_PER_BRANCH`     | `100` completed reports per branch; separate from the 10-point history default    |

Durations must be positive; `SESSION_TTL` needs whole seconds.
Require `RECONCILE_ITEM_TIMEOUT <= RECONCILE_TIMEOUT < RECONCILE_INTERVAL`.
Blank optional portal values use application defaults.
The two open modes are for trusted networks; see [open instances](publishing.md#open-instances).

For the binary, `DATA_DIR` defaults to `data`, `STORAGE_URL` to `http://localhost:3000`,
and `LISTEN` / `REPORT_LISTEN` to `:8080` / `:8081`. Compose fixes these to its volume and service mappings;
`STORAGE_URL` defaults to the bundled Storage and can point to [an external one](#use-an-external-storage).

## Monitoring

The portal's `/healthz` and the image's `-healthcheck` check SQLite and Storage.
Set `METRICS_LISTEN` to enable a separate HTTP listener. It defaults to off.
Keep this unauthenticated port private and out of public reverse proxies.

| Path       | Purpose |
| ---------- | ------- |
| `/metrics` | Prometheus scrape endpoint, including Go, process and SQLite connection pool statistics |
| `/livez`   | Returns 200 while the listener responds, even during a Storage outage |
| `/readyz`  | Checks SQLite and Storage, returns 503 on dependency failure or during shutdown |

Use `allure_hub_http_requests_total` by `server`, `method` and `code` for traffic and errors.
`allure_hub_http_request_duration_seconds` and `allure_hub_http_requests_in_flight` track
latency and concurrency by server (`portal` or `reports`). Monitoring requests are excluded.

| Metric | What to look for |
| ------ | ---------------- |
| `allure_hub_storage_requests_total` | HTTP status or transport failure (`timeout`, `canceled`, `error`) in the `code` label. Includes API calls, probes and proxied reads. |
| `allure_hub_storage_request_duration_seconds` | Time to response headers or transport failure, excluding response body transfer. |
| `allure_hub_reconcile_runs_total` | Background repair passes by `result` (`success` or `error`). |
| `allure_hub_reconcile_duration_seconds` | Compare pass duration with `RECONCILE_TIMEOUT`. |
| `allure_hub_reconcile_last_success_timestamp_seconds` | Unix time of the last successful pass, zero until the first success after startup. |
| `allure_hub_build_info` | Running `version` and Git `revision`. Local builds without metadata show `dev` and `unknown`. |

The hub reserves all configured ports before opening the database. On shutdown it stops accepting
new portal and report requests and drains both origins together within `SHUTDOWN_TIMEOUT`.
The monitoring listener stays available while requests drain.

### Publication and upload metrics

| Metric | What it measures |
| ------ | ---------------- |
| `allure_hub_publications_total` | Reports that became ready, including background recovery. Repeating completion for a ready report does not count again. |
| `allure_hub_publication_duration_seconds` | Whole seconds from first reservation to ready, including retries and downtime. |
| `allure_hub_publication_errors_total` | Failed attempts by `stage` (`draft`, `upload`, `complete`). A report can fail several times before succeeding. |
| `allure_hub_uploads_total` | Authenticated upload attempts by `type` (`report` or `asset`) and `result` (`success` or `error`). |
| `allure_hub_uploads_in_flight` | Concurrent uploads by type, including files still arriving. |
| `allure_hub_upload_bytes_total`, `allure_hub_upload_size_bytes` | Total bytes and file size distribution by type for successful uploads. Repeated uploads count toward traffic. |
| `allure_hub_projects` | Registered projects, including disabled projects. |
| `allure_hub_reports` | Active reports by `state` (`draft`, `completing`, `ready`, `failed`, `deleting`). Expired and deleted reports are excluded. |

Project and report counts refresh at the start of each repair pass (every minute by default).
Counters and histograms reset on restart. Metrics cover the whole hub without identifying projects or reports.

### Enable monitoring

- **Compose** — Set `METRICS_LISTEN=:9090` in `.env` and run `docker compose up --build -d` for source builds.
  If you pin `PORTAL_IMAGE`, [use a release](#use-released-images) with monitoring support.
  With either bundled or external Storage, scrape `http://portal:9090/metrics` from
  the same Compose network. No additional host port is published.
- **Docker** — Add `-e METRICS_LISTEN=:9090` before the image in `docker run`.
  For a collector on the host, also add `-p 127.0.0.1:9090:9090`.
- **Standalone** — Set `METRICS_LISTEN=127.0.0.1:9090` in the binary's environment
  and scrape `http://127.0.0.1:9090/metrics`.

## Accounts and tokens

The bootstrap password creates only the first administrator. Edit existing accounts on the People page.
Password, role, or enabled-status changes end that user's sessions. Keep at least one administrator enabled.
Project tokens remain valid until separately revoked; administrators can transfer project ownership.

Keep both Storage secrets stable. Changing `STORAGE_SIGNING_SECRET` invalidates Storage tokens;
replace affected project tokens and CI secrets. Changing `REPORT_BASE_URL` also requires new project tokens.
The hub automatically renews its internal management token when Storage rejects it.

## Backup and restore

1. Stop writes: `docker compose stop portal storage`.
2. Copy or snapshot **both** volumes, `portal-data` and `report-data` (Compose prefixes their names).
   Include SQLite/WAL files, reports, and assets. Back up `.env` and secrets securely.
3. Restart: `docker compose start storage portal`.

To restore, stop both services, restore the matching volume pair and secrets, then start Storage and the portal.
Keep the original public origins to preserve links and tokens.

## Troubleshooting

- **Bootstrap token too short:** replace it using the [setup command](../README.md#start-locally), then run
  `docker compose up -d`. Shell variables override `.env`.
- **Password change has no effect:** edit the account on the People page; `.env` does not reset existing accounts.
- **CI cannot reach reports:** use a `REPORT_BASE_URL` reachable from the runner, then replace project tokens.
- **Publication failed:** check CI logs and the portal's publication message. Interrupted drafts can recover;
  failures before draft creation appear only in CI.
- **Reports expired after using the wrong Storage volume:** restore the correct volume and back up the portal database.
  Stop the portal, then run `UPDATE reports SET state='ready' WHERE state='expired'` on `portal.sqlite` with a SQLite client.
  Start the portal again. Truly missing reports expire on the next repair pass.

## Limits

Completed content cannot be changed, and deleted/expired IDs cannot be reused.
Project deletion revokes tokens immediately and removes reports in the background.
Monitor both volumes and temporary upload space: retention is not a total disk quota or secure erasure.
Shared assets, token rows, project settings, and failed file deletions can leave data behind.
Report requests have a three-minute limit, including time waiting for publishing operations.

Login permits 60 attempts per minute globally, five per username, and four simultaneous password checks.
Busy public deployments need per-client limits at a trusted reverse proxy.

Keep report content trusted and the report origin separate. `npm audit` does not inspect embedded browser bundles.
