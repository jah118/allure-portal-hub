# Deployment and maintenance

For local setup, start with the [README](../README.md#start-locally).
Run one portal replica on one host, with fresh portal and Storage volumes. Importing existing Storage is unsupported.
Reports and metadata are public; publish only trusted test content.

## Deploy with HTTPS

1. Set separate hostnames in `.env`, before creating project tokens:

   ```dotenv
   BASE_URL=https://hub.example.com
   REPORT_BASE_URL=https://reports.example.com
   ```

2. Configure HTTPS at your reverse proxy or ingress:

   | Hostname              | Upstream         |
   | --------------------- | ---------------- |
   | `hub.example.com`     | `127.0.0.1:8080` |
   | `reports.example.com` | `127.0.0.1:8081` |

   A containerized proxy should join the Compose network and use `portal:8080` and `portal:8081`.
   Keep Storage private. Production requires different portal and report hostnames, without URL path prefixes.

3. Run `docker compose up --build -d`. Check `docker compose ps`, `docker compose logs portal storage`, and `/healthz` on the portal.

On Linux ARM64, enable amd64 emulation for Storage if it is not already installed:
`docker run --privileged --rm tonistiigi/binfmt --install amd64`.
The portal and publisher support amd64 and arm64 natively.

## Use released images

Choose an existing version from the repository's Releases page. The GHCR packages are private; sign in with a GitHub
personal access token (classic) that has `read:packages` and access to the packages:

```sh
# Bash / Git Bash; set GHCR_TOKEN first.
echo "$GHCR_TOKEN" | docker login ghcr.io -u YOUR_GITHUB_USER --password-stdin
```

Set `PORTAL_IMAGE=ghcr.io/jah118/allure-portal-hub:VERSION` in `.env`, replacing `VERSION` with your chosen tag.
Run `docker compose pull` followed by `docker compose up -d --no-build`.
The publisher image is `ghcr.io/jah118/allure-portal-hub-ci:VERSION`; CI runners also need registry credentials.
Pin versions and back up both volumes before upgrading.

## Settings

Edit [`.env.example`](../.env.example) values in your own `.env`. Apply changes with `docker compose up -d`;
`docker compose restart` does not reload environment variables. Keep `.env` out of Git.

| Setting                                       | Default / purpose                                                                         |
| --------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `ADMIN_USER`, `ADMIN_PASSWORD`                | `admin`; password of at least 15 characters for the first administrator                   |
| `STORAGE_BOOTSTRAP_TOKEN`                     | Required secret of at least 32 bytes; shared with Storage as `ACCESS_TOKEN`               |
| `STORAGE_SIGNING_SECRET`                      | Separate required random secret of at least 32 characters; Storage uses it to sign tokens |
| `BASE_URL`, `REPORT_BASE_URL`                 | `http://localhost:8080`, `http://localhost:8081`                                          |
| `MAX_UPLOAD_BYTES`                            | `262144000` (250 MiB per file)                                                            |
| `LOG_LEVEL`, `LOG_FORMAT`                     | `info`, `json`; levels: `debug`, `info`, `warn`, `error`; formats: `json`, `text`         |
| `RECONCILE_INTERVAL`                          | `1m` between background repair passes                                                     |
| `RECONCILE_TIMEOUT`, `RECONCILE_ITEM_TIMEOUT` | `50s` per pass, `5s` per item                                                             |
| `DRAFT_TTL`                                   | `24h` before an inactive unfinished report is cleaned up                                  |
| `SHUTDOWN_TIMEOUT`                            | `20s` for HTTP shutdown                                                                   |
| `SESSION_TTL`                                 | `12h`; applies to new sign-ins                                                            |
| `REPORT_RETENTION_MAX_REPORTS_PER_BRANCH`     | `100` completed reports per branch; independent of the 10-point history default           |

Durations must be positive, with `RECONCILE_ITEM_TIMEOUT <= RECONCILE_TIMEOUT < RECONCILE_INTERVAL`.
`SESSION_TTL` must use whole seconds. Blank optional portal values use application defaults.

When running the binary directly, `DATA_DIR` defaults to `data`, `STORAGE_URL` to `http://localhost:3000`,
and `LISTEN` / `REPORT_LISTEN` to `:8080` / `:8081`. Compose fixes these to its volume and service mappings.

## Accounts and tokens

The bootstrap password only creates the first administrator. Change existing users through the People page.
Password, role or enabled-status changes end that user's sessions. The last enabled administrator must remain enabled.
Project tokens remain valid until separately revoked; administrators can transfer project ownership.

Keep both Storage secrets stable. Changing `STORAGE_SIGNING_SECRET` invalidates Storage access tokens:
replace affected project tokens and CI secrets. Changing `REPORT_BASE_URL` also requires new project tokens.
The hub renews its internal management token automatically after Storage rejects it.

## Backup and restore

1. Stop writes: `docker compose stop portal storage`.
2. Snapshot or copy **both** named volumes, `portal-data` and `report-data` (Compose prefixes their names).
   Include all SQLite/WAL files, reports and assets. Back up `.env` and secrets securely too.
3. Restart: `docker compose start storage portal`.

To restore, stop both services and restore the matching volume pair and secrets, then start Storage and the portal.
Keep the original public origins so existing links and tokens work.

## Troubleshooting and limits

| Problem                                                 | What to check                                                                                                                                                                              |
| ------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Bootstrap token too short                               | Generate it using the README command, replace `.env`, then run `docker compose up -d`. Shell variables override `.env`.                                                                    |
| Changed bootstrap password has no effect                | Edit the existing account on the People page.                                                                                                                                              |
| CI cannot reach reports                                 | `REPORT_BASE_URL` must be reachable from the runner; replace tokens after changing it.                                                                                                     |
| Failed publication                                      | Check CI logs and the portal's publication message. Accepted drafts can recover automatically; failures before draft creation appear only in CI.                                           |
| Reports expired after mounting the wrong Storage volume | Restore the correct volume, stop the portal, and run `UPDATE reports SET state='ready' WHERE state='expired'` on `portal.sqlite` with a SQLite client. Truly missing reports expire again. |

Completed content is immutable; expired/deleted report IDs cannot be reused. Project deletion revokes tokens immediately
and removes reports in the background. Retention keeps the newest completed reports per branch.

Monitor both volumes: shared assets, token rows, inert project settings and failed file deletions can leave data behind.
Retention is not a total disk quota or secure erasure. Concurrent uploads also need temporary disk space.
Report requests have a three-minute limit, including time waiting for publishing operations.

Login allows 60 attempts per minute globally, five per username, and four simultaneous password checks.
For busy public deployments, add per-client limits at a trusted reverse proxy.

The pinned Allure browser bundle embeds DOMPurify 3.4.16 even though npm overrides use 3.4.17.
Keep test content trusted and report origins separate; npm audit does not inspect embedded browser bundles.
