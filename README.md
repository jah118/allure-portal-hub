# Allure Portal Hub

A Go portal for multiple projects, backed by the official **Allure Report 3** generator and **Allure Report Storage**.
CI generates reports; the server hosts them, protects publishing, and provides a public project dashboard and
administration UI.

Project history pages include a searchable project switcher. Opening a report from the portal shows a compact viewer
toolbar with links back to its project and branch, to all projects, and to the native report. Existing direct report
URLs and CI publication links continue to serve unchanged Allure content.

Inspired by [fescobar/allure-docker-service](https://github.com/fescobar/allure-docker-service) and its multi-project
report hosting. This implementation uses Allure 3 generation in CI and official Report Storage, with a Go project and
administration UI. See the [feature comparison and next steps](docs/feature-comparison.md).

```text
Java / C# / Playwright / other Allure reporters
                 ↓ allure-results
  Gitea / Forgejo / GitHub / GitLab / Woodpecker
                 ↓ official Allure 3 publisher
       Go portal and project token gateway
                 ↓ private HTTP connection
        official Allure Report Storage
```

## API reference

Open `/docs` on the portal origin for the **Scalar** API reference, or download `/openapi.json` for the **OpenAPI 3.1**
contract. The portal navigation includes an API link. The contract covers management, session login/CSRF, supported CI
publishing routes, and public report access, with the two configured origins filled in automatically.

The reference provides copyable request examples; use the official publisher or a command-line client for authenticated
calls and report uploads. It does not enable cross-origin browser requests or proxy credentials. Scalar **1.76.0** loads
from jsDelivr with a pinned integrity hash; the viewer needs internet access, while the spec is embedded in the Go
binary and is available offline. Management pages retain their existing script policy.
See [HTTP interfaces](docs/api.md) for the sign-in workflow.

## Branch links

Report history provides separate **View branch ↗** and **Filter reports** links. PR links use the URL supplied with
the run's PR metadata. Local publishing does not discover a PR automatically.

Branch links are automatic for repository URLs on github.com, gitea.com, codeberg.org and gitlab.com. For self-hosted
or other forges, set **Branch URL template** in project settings: copy a branch URL from your forge and replace the
branch name with `{branch}`. For example:

| Forge | Example template |
| --- | --- |
| GitHub Enterprise | `https://git.example/team/repo/tree/{branch}` |
| Gitea / Forgejo | `https://git.example/forge/team/repo/src/branch/{branch}` |
| GitLab | `https://git.example/group/repo/-/tree/{branch}` |
| Forge using a query parameter | `https://git.example/repo/browse?at={branch}` |

The portal escapes branch names for the path or query, preserving installation prefixes and nested repository paths.
For unknown hosts without a template, it shows the branch name and report filter without guessing an external link.
The branch must exist on the forge; publishing a local report does not push your Git branch.

## Start locally

Requires Docker Compose and the Linux engine. The portal and publisher run natively on linux/amd64 and linux/arm64. The
pinned upstream Storage image is linux/amd64 only, so ARM64 hosts need amd64 emulation (QEMU/binfmt, included in
Docker Desktop; on Linux run `docker run --privileged --rm tonistiigi/binfmt --install amd64`).

1. Copy `.env.example` to `.env`. Set `ADMIN_PASSWORD` to at least 15 characters (checked only when the first
   administrator is created). Generate **two separate secrets**:

   ```sh
   node -e "console.log('STORAGE_BOOTSTRAP_TOKEN='+require('crypto').randomBytes(32).toString('hex'))"
   node -e "console.log('STORAGE_SIGNING_SECRET='+require('crypto').randomBytes(32).toString('hex'))"
   ```

   Each command prints a complete `NAME=value` line with a 64-character random value. Copy both output lines into
   `.env`, replacing the matching entries. Both settings are required; setting only `STORAGE_SIGNING_SECRET` does
   not set `STORAGE_BOOTSTRAP_TOKEN`.
2. Run `docker compose up --build -d`.
3. Open [the portal](http://localhost:8080), sign in as `admin`, create a project, and create a CI token in its
   settings. Reports use [the separate report origin](http://localhost:8081).
4. Store the displayed token in CI as `ALLURE_TOKEN`. It is shown once. Configure an official reporter to write
   `allure-results` and add the publication step below.

`STORAGE_BOOTSTRAP_TOKEN` authenticates requests to create storage tokens. Compose passes the same value to the portal
and to Allure Report Storage as `ACCESS_TOKEN`. `STORAGE_SIGNING_SECRET` is passed only to Storage as `SECRET`, which
signs and verifies storage access tokens to detect tampering or forgery. Each command in step 1 generates 32 random
bytes encoded as 64 hexadecimal characters. An illustrative `.env` example (generate your own; do not reuse these
values):

```dotenv
STORAGE_BOOTSTRAP_TOKEN=7b84e92f10c63a5d9e028f4176b3ac80d5f962ea1c7b4038a62df095eb3146c2
STORAGE_SIGNING_SECRET=8e4c12a79f03b6d5c28a410ef7b962d0a1c583ef649bd20735a8ce109d72f46b
```

If startup reports `STORAGE_BOOTSTRAP_TOKEN must contain at least 32 bytes`, the portal received a missing or too-short
bootstrap token. Run the first command again and replace the `STORAGE_BOOTSTRAP_TOKEN` line in `.env`. Apply the change
to both services with `docker compose up -d`; `docker compose restart` does not reload environment variables. A shell
environment variable with the same name overrides `.env`, so remove or update it if the error persists.

Keep both secrets private and stable across restarts. Changing `STORAGE_SIGNING_SECRET` invalidates existing storage
access tokens; replace the affected project tokens and update their CI secrets afterward.
The hub renews its internal management token automatically when Storage rejects it; failed renewal is retried safely.

The first startup creates the administrator. Changing the bootstrap password later does not reset existing accounts; use
the People page. Disabling a user ends their sessions. Project tokens belong to the project and remain valid until
separately revoked. Administrators can transfer project ownership. The last enabled administrator cannot be removed or
disabled.

### Run released images

Tagged releases publish `ghcr.io/jah118/allure-portal-hub` (portal) and `ghcr.io/jah118/allure-portal-hub-ci`
(publisher) for linux/amd64 and linux/arm64. The packages are private: sign in with a GitHub personal access token
(classic) that has `read:packages` before pulling.

```sh
echo "$GHCR_TOKEN" | docker login ghcr.io -u YOUR_GITHUB_USER --password-stdin
```

Set `PORTAL_IMAGE=ghcr.io/jah118/allure-portal-hub:v0.1.0` in `.env` and start with `docker compose up -d --no-build`.
Without `PORTAL_IMAGE`, Compose builds the portal locally as before. Pin a version tag rather than `latest` and
upgrade both volumes' backup first.

## Publish from CI

The test framework only needs its normal Allure reporter: JUnit/TestNG/Cucumber, NUnit/xUnit, Playwright, and other
supported integrations produce the same result format. Java is not needed on this server. Tests run in their existing
language toolchains; the publication step requires Node 22+ (examples use Node 24).

| Platform        | CI detection | PR summary comment            | Example                                                  |
|-----------------|--------------|-------------------------------|----------------------------------------------------------|
| Gitea Actions   | Helper       | Helper, through the Gitea API | [gitea-actions.yaml](docs/examples/gitea-actions.yaml)   |
| Forgejo Actions | Helper       | Helper, through the Gitea API | [gitea-actions.yaml](docs/examples/gitea-actions.yaml)   |
| GitHub Actions  | Allure       | Official `allure-action`      | [github-actions.yaml](docs/examples/github-actions.yaml) |
| GitLab CI       | Allure       | Allure's merge request note   | [gitlab-ci.yaml](docs/examples/gitlab-ci.yaml)           |
| Woodpecker      | Helper       | Gitea and Forgejo forges only | [woodpecker.yaml](docs/examples/woodpecker.yaml)         |

The container suite publishes real reports using each platform's documented variables except GitHub Actions, and posts
real comments to Gitea. It does not run on actual Woodpecker, Forgejo or GitLab servers, and the GitLab merge request
note is only tested against a fake API.

Allure has no detector or generic CI type for Gitea, Forgejo or Woodpecker. For those, the helper passes branch and PR
details through Allure's Drone detector, so their reports show a Drone icon even though no Drone service is involved.
The icon is cosmetic: branch, PR history and links are unaffected.

### Gitea and Forgejo Actions

Use this repository's composite `action.yml`, pinned to a commit, after the test step with `if: always()`. It installs
the exact CLI dependencies, generates/publishes the report, and updates one PR summary comment. Set `ALLURE_TOKEN`
through the `token` input and a Gitea or Forgejo credential with PR comment permission through `comment-token`.

Copy and adapt [the complete workflow example](docs/examples/gitea-actions.yaml). Replace the publisher URL and commit.
Keep the same-repository PR guard; publishing untrusted fork contributions is outside this version's scope. Prefer a
dedicated bot credential with `read:user` and `write:issue` scopes for comments. Concurrent reruns of the same PR
should be serialized by the runner to avoid simultaneous first-comment creation.

### Woodpecker

Use the released publisher image `ghcr.io/jah118/allure-portal-hub-ci:VERSION` (or build `Dockerfile.ci` into your own
registry). While the package is private, give the Woodpecker agent registry credentials for `ghcr.io` with
`read:packages`. Use that image in a publication step after tests. It runs `ci/publish.mjs` as its entry point and reads
the shared workspace's `allure-results` directory.

Copy and adapt [the Woodpecker example](docs/examples/woodpecker.yaml). Create both referenced project secrets,
`allure_token` and `allure_comment_token`, and enable their `push` and `pull_request` events. Require approval for pull
requests and approve only trusted contributor pipelines before exposing secrets. If you do not need PR comments, remove
the `ALLURE_COMMENT_TOKEN` mapping; if PR publishing is not trusted, restrict the publication step to `event: [push]`.

Woodpecker resolves `from_secret` before launching the image. Missing or event-restricted secrets fail the workflow at
that stage; the helper cannot skip them. The example runs after either test outcome, and a failed test step still fails
the pipeline. All Playwright examples install browsers and their operating-system dependencies before running tests.

Woodpecker's `CI_FORGE_TYPE` selects the right PR link for GitHub and GitLab forges. PR comments are only sent on Gitea
and Forgejo forges; on others the step logs that it skipped them and still succeeds.

### GitLab CI

Use the released publisher image in a job after your tests. GitLab runs job scripts through a shell, so clear the image's
entry point and call the publisher directly, as [the GitLab example](docs/examples/gitlab-ci.yaml) does. Allure detects
GitLab natively, including subgroups, so no adapter is involved.

Set `ALLURE_TOKEN` as a masked CI/CD variable. For merge request comments, also set `ALLURE_COMMENT_TOKEN` to a project
access token with the `api` scope; the CI job token cannot be used for this.

### Run the helper directly

Inside a checkout of this repository run `npm ci --ignore-scripts`, then
`node /path/to/allure-portal-hub/ci/publish.mjs /path/to/allure-results`. Its current directory is the consumer
workspace. Allure detects GitHub Actions and GitLab CI. The helper reads Woodpecker and Gitea/Forgejo variables itself,
and for those missing repository, source branch, or PR target information is an error.

The helper produces `allure-report/summary.md`, publishes unchanged Awesome report assets, and optionally updates a
marked PR comment on Gitea, Forgejo or GitLab. Comment failure is reported as a failed publication step even if the report itself has already
been published. Native generation/quality-gate exit status is preserved; an empty result set is allowed by Allure, so
enforce required result artifacts in the test job when needed.

The publisher prints the live report URL before metadata/comment updates. A post-publication failure does not mean that
the report is missing. The portal shows safe publication diagnostics and last activity for interrupted
uploads/completion; successful retries clear the diagnostic. Failures before a draft reaches the hub remain visible in
CI only.

| Variable                    | Default / behavior                                                                                                               |
|-----------------------------|----------------------------------------------------------------------------------------------------------------------------------|
| `ALLURE_TOKEN`              | Required project publishing credential                                                                                           |
| `ALLURE_COMMENT_TOKEN`      | Optional credential for PR comments on Gitea, Forgejo and GitLab                                                                 |
| `ALLURE_CONFIG`             | Optional custom Allure 3 configuration; default `ci/allurerc.mjs`                                                                |
| `ALLURE_OUTPUT`             | `allure-report` in the consumer workspace; cleaned before generation                                                             |
| `ALLURE_REPORT_NAME`        | `Allure Report`                                                                                                                  |
| `ALLURE_SKIP_WITHOUT_TOKEN` | Set to `true` to skip when the running helper has no publishing secret; cannot bypass Woodpecker `from_secret` resolution errors |

For a custom configuration, keep `allureService: { accessToken: process.env.ALLURE_TOKEN }` and
`plugins: { awesome: { options: { publish: true } } }`. Add native Allure environments, grouping, categories, flaky
detection, or quality gates there. Publication uses remote history; do not copy Allure 2 history directories. PR reports
are stored under the **source branch**, with comparisons against the **target branch**. Ordinary branches use upstream main-branch fallback. PR numbers and build links are also
recorded in the portal.

### GitHub Actions

[The GitHub example](docs/examples/github-actions.yaml) uses the official `allure-framework/allure-action` after native
CLI publication. That action renders comments and quality-gate checks; it does not generate or host reports. The Gitea
helper reuses its upstream summary-rendering packages because the official action calls GitHub-specific APIs.

### Publish from a local machine

`ci/local.mjs` runs the same helper outside CI. It takes the repository from the checkout's `origin` remote (https,
`git@host:owner/repo` or `ssh://` forms) and the branch and commit from `HEAD`, so any local repository can publish
without CI variables. Java and other test runtimes are only needed to produce `allure-results`; generation uses the
pinned Allure CLI from this checkout.

1. In this repository run `npm ci --ignore-scripts` once.
2. Create a project and token in the portal. A local hub token publishes to `http://localhost:8081`. Local runs share
   branch history and retention with CI, so consider a separate project for experiments.
3. Run the tests in the other repository, then publish from that repository's directory:

```sh
# bash / Git Bash
export ALLURE_TOKEN=ars1....
mvn test                                   # or ./gradlew test, dotnet test, pytest --alluredir=allure-results
node ~/allure-portal-hub/ci/local.mjs target/allure-results
```

```powershell
# PowerShell
$hub = "C:\path\to\allure-portal-hub"
$env:ALLURE_TOKEN = "ars1...."
.\mvnw.cmd clean test
node "$hub\ci\local.mjs" target\allure-results
```

Use a fresh results directory for each test run. Allure adapters can leave files from earlier runs behind; publishing
that directory again can mix old results into the new report. Maven's `clean test` clears `target` first. To preserve
other build output, give the adapter a new results directory for each run instead.

| Test stack                                   | Default results directory                        |
|----------------------------------------------|--------------------------------------------------|
| Maven with `allure-junit5` / `allure-testng` | `target/allure-results`                          |
| Gradle with the `io.qameta.allure` plugin    | `build/allure-results`                           |
| .NET with `Allure.NUnit` / `Allure.Xunit`    | `bin/<Configuration>/<framework>/allure-results` |
| Python with `allure-pytest`                  | the `--alluredir` value                          |
| Playwright with `allure-playwright`          | `allure-results`                                 |

Several result directories can be passed together, for example a multi-module Maven build. The helper's variables
apply, and these optional overrides fill the values git cannot provide:

| Variable                              | Use                                                                                  |
|---------------------------------------|--------------------------------------------------------------------------------------|
| `GITHUB_SERVER_URL`                   | Forge web origin; preserves HTTP(S) remote origins, defaults to HTTPS for SSH remotes |
| `GITHUB_REPOSITORY`                   | `owner/repo` when the remote path differs from the forge repository                  |
| `GITHUB_REF_NAME`                     | Branch name; required on a detached `HEAD`                                           |
| `GITEA_PR_NUMBER` + `GITHUB_BASE_REF` | Publish as a PR report against the target branch; add `ALLURE_COMMENT_TOKEN` to comment |

[The shell example](docs/examples/local-publish.sh) wraps these steps for reuse in other repositories.

Ordinary local publications use Allure's native local Git detection. Local publications with a branch override or PR
metadata use the same Drone detector mapping as Gitea, so they can also show a Drone icon. Previously generated reports
keep their original CI metadata; generate and publish a new report to pick up detection changes.

### Portable CI artifacts

For offline sharing, run a second generation step
with [the single-file configuration](docs/examples/offline-allurerc.mjs):

```sh
npx --no-install allure generate allure-results --config /path/to/allure-portal-hub/docs/examples/offline-allurerc.mjs --output allure-offline --clean
```

Archive `allure-offline/index.html` using your CI's artifact step. This separate generation embeds report data and
attachments without changing native publication or remote history. Large attachments make the HTML large. Upstream
Awesome 3.22.1 includes an optional Google Analytics script even in single-file output; rendering can work without it,
but the artifact may attempt that external request when online.

## Production deployment

Use separate hostnames, such as `hub.example.com` and `reports.example.com`. Set `BASE_URL` and `REPORT_BASE_URL` in
`.env` before creating tokens. Configure your reverse proxy or ingress to provide HTTPS and route the portal hostname
to `127.0.0.1:8080` and the reports hostname to `127.0.0.1:8081`. If your proxy is containerized, attach it to the
Compose network and use `portal:8080` / `portal:8081` instead of loopback. Never expose the Storage container directly.

The Go application exposes management routes only on its portal listener. Report responses cannot set portal cookies;
writes require a valid project token, and management mutations require a session and CSRF token. Production
configuration rejects identical portal/report hostnames. Reports and report metadata are intentionally public. CI tokens
and test content must come from trusted contributors.

Run **one portal replica** on one host. The portal owns `/data/portal.sqlite`; Storage owns its own `/data` volume.
Neither reads the other's database. The gateway registers projects with Storage through its HTTP API and indexes reports
as they are published. Importing an existing Storage instance is unsupported because upstream has no structured
report-listing API. Use fresh volumes.

Login CPU protection allows 60 attempts per minute across the whole instance and 5 per minute per username. This suits a
small trusted audience; busy public deployments need per-client limits at a trusted reverse proxy.

Storage keeps **100 completed reports per branch by default**, preserving the newest. History retrieval defaults to 10
points and is separate from retention. By default, portal reconciliation runs every minute, retries project/report
deletion, notices native expiry, and removes drafts after 24 hours of inactivity. Expired/deleted report IDs cannot be reused. Completed report
contents cannot be changed. Project deletion immediately disables publishing and revokes credentials, then removes
indexed reports in the background.

Read-only ready-report probes do not hold the publishing lock. Completion/deletion mutations still drain uploads and
recheck catalog state before writing. Background work uses a five-second timeout per item and resumes after interrupted
passes, so slow requests cannot repeatedly exclude later cleanup. Project deletion skips report availability probes.
The health-check command follows `LISTEN`; wildcard addresses are probed through
the matching loopback address.

Known upstream limits: shared assets and signed-token registry rows are not garbage-collected; project deletion leaves
an inert main-branch settings record. Upstream deletes report metadata before deleting files, so a disk/storage error
during deletion can leave orphan files. Deletion does not promise secure erasure or a strict total disk quota. Monitor
volume usage.

### Configuration

| Variable                       | Default / requirement                                                                                                              |
|--------------------------------|------------------------------------------------------------------------------------------------------------------------------------|
| `ADMIN_USER`, `ADMIN_PASSWORD` | `admin`; password required for initial bootstrap                                                                                   |
| `DATA_DIR`                     | `data` locally, `/data` in the container                                                                                           |
| `LISTEN`, `REPORT_LISTEN`      | `:8080`, `:8081`                                                                                                                   |
| `BASE_URL`, `REPORT_BASE_URL`  | Separate public origins, without paths                                                                                             |
| `STORAGE_URL`                  | Private upstream origin, `http://storage:3000` in Compose                                                                          |
| `STORAGE_BOOTSTRAP_TOKEN`      | Required, at least 32 bytes; shared with upstream `ACCESS_TOKEN`                                                                   |
| `STORAGE_SIGNING_SECRET`       | Required in Compose; independent random secret of at least 32 characters, passed as upstream `SECRET` to sign/verify access tokens |
| `MAX_UPLOAD_BYTES`             | 262144000 bytes per file; temporary disk space is needed for concurrent uploads                                                    |
| `LOG_LEVEL`                    | `info` (default), `debug`, `warn` or `error`; `debug` adds successful reads to the request log                                     |
| `LOG_FORMAT`                   | `json` (default) or `text`                                                                                                         |

Requests on the report origin have a fixed three-minute limit, which includes time spent waiting for the publishing
lock. A 250 MiB file therefore needs roughly 12 Mbit/s or faster, for uploads and for downloading large attachments.

| Lifecycle setting                         | Default | Behavior                                            |
|-------------------------------------------|---------|-----------------------------------------------------|
| `RECONCILE_INTERVAL`                      | `1m`    | Time between background repair passes               |
| `RECONCILE_TIMEOUT`                       | `50s`   | Maximum duration of one pass                        |
| `RECONCILE_ITEM_TIMEOUT`                  | `5s`    | Maximum duration of one repair item                 |
| `DRAFT_TTL`                               | `24h`   | Inactive unfinished-report lifetime before cleanup  |
| `SHUTDOWN_TIMEOUT`                        | `20s`   | Grace period for HTTP shutdown                      |
| `SESSION_TTL`                             | `12h`   | Lifetime of newly created sign-in sessions          |
| `REPORT_RETENTION_MAX_REPORTS_PER_BRANCH` | `100`   | Storage-owned completed-report retention in Compose |

Duration settings accept Go durations such as `30s`, `10m`, or `24h`. All must be positive;
`SESSION_TTL` must be a whole number of seconds, and
`RECONCILE_ITEM_TIMEOUT <= RECONCILE_TIMEOUT < RECONCILE_INTERVAL`.
Settings are read at startup. Session changes apply to new sign-ins; existing sessions keep their expiration.
Optional blank or omitted portal values use the defaults in `internal/config.Defaults()`.
Compose forwards logging, upload-size, and lifecycle overrides from `.env`; container listeners and data paths
remain tied to its port and volume mappings. Apply changes with `docker compose up -d`.
For example:

```dotenv
LOG_LEVEL=debug
DRAFT_TTL=48h
SESSION_TTL=8h
REPORT_RETENTION_MAX_REPORTS_PER_BRANCH=50
```

History length is independent: the bundled CI Allure configuration requests ten points. Change `historyLimit`
in a custom `ALLURE_CONFIG` to override it; the gateway's ten-point limit is a fallback for requests without a limit.

Changing `REPORT_BASE_URL` requires replacing project tokens because the native token embeds its public origin. Keep all
secrets out of Git. Health is available at `/healthz`; container logs report startup and reconciliation failures.

## Backup and restore

1. Stop both services: `docker compose stop portal storage`.
2. Snapshot or copy **both named volumes**, including SQLite WAL files, report files, and shared assets. Keep `.env` and
   secrets in your protected backup system. Do not back up only the SQLite main files while either service is writing.
3. Restart with `docker compose start storage portal`.
4. To restore, stop both services, restore the matching pair of volume snapshots and their secrets, then start Storage
   followed by the portal. Keep the original public origins to preserve tokens and report links.

The integration test performs an offline pair backup, changes the portal state, restores both stores, and checks report
access and token revocation.

If Storage runs with the wrong or an empty volume, the portal marks every report it cannot find as expired, and expired
reports are not checked again. After fixing the volume, stop the portal and run
`UPDATE reports SET state='ready' WHERE state='expired'` on `portal.sqlite` with any SQLite client. Reports that really
are gone expire again on the next reconciliation pass.

## Development and verification

[The CI workflow](.github/workflows/ci.yaml) runs on pushes to `main`, on pull requests, on demand from the Actions
tab, and from [the release workflow](.github/workflows/release.yaml). A new push to a pull request cancels its older
run. It checks formatting, generated OpenAPI code, `go vet`, Staticcheck, Go race tests, JavaScript tests,
`npm audit --audit-level=high` and `govulncheck`, then runs the container integration natively on `ubuntu-24.04` and
`ubuntu-24.04-arm` (Storage under amd64 emulation on ARM64). The aggregate `CI` check fails when any job fails or is
skipped; require it in the `main` branch rule. Actions are commit-pinned and the workflow token is read-only.

### Releases

Push a `vX.Y.Z` or `vX.Y.Z-rc.N` tag from `main`; the workflow builds the images and creates the GitHub release. See
[Releasing](docs/releasing.md) for the full process and how to recover from a failed release.

Requires Go 1.27+, Node 22+ and GNU Make. `make help` lists every task. Common ones:

```sh
make deps          # install the pinned Node publisher and tooling
make fast          # formatting check, go vet + staticcheck, Go and JS unit tests
make storage       # start Report Storage from compose.yaml on localhost:3000
make run           # run the hub with settings from .env (copy .env.example first)
make storage-stop
make openapi       # regenerate Go API code after editing internal/api/openapi.yaml
```

`make run` keeps its data in `.local/data`; override `DATA_DIR` or `STORAGE_URL` on the command line if needed.

For a real upstream integration check without Docker:

```sh
git clone --depth 1 --branch v1.1.2 https://github.com/allure-framework/allure-report-storage.git .local/report-storage
npm --prefix .local/report-storage install --omit=dev --ignore-scripts
npm --prefix .local/tooling install --ignore-scripts typescript@5.9.3 @types/node@22
node .local/tooling/node_modules/typescript/bin/tsc --project .local/report-storage/tsconfig.json --typeRoots .local/tooling/node_modules/@types
go build -o .local/allure-portal-hub ./cmd/allure-portal-hub
npm run test:integration
```

On Windows, use `.local/allure-portal-hub.exe` as the build output. `STORAGE_SOURCE_DIR` can point to another built
upstream checkout. The test uses free loopback ports and temporary directories below `.local`, then stops its processes and
removes its generated data. `KEEP_INTEGRATION=true` preserves test data for inspection.

Fixtures represent Java/JUnit, C#/NUnit, and JavaScript/Playwright result files; this check runs the official generator
and storage protocol, not those language runtimes. It also checks native retention at 101 publications, PR metadata,
branch fallback, revocation, restart, and backup/restore.

To verify the actual Linux images and Compose deployment, run `npm run test:containers` with Docker available. This
builds both images, starts isolated services on free loopback ports, and exercises the publisher container with
Woodpecker and Gitea environments. It also starts disposable official Gitea and Caddy containers to verify real PR
comment creation/update behind `/forge`, checks developer ownership and session disabling, and verifies
restart/revocation. Test containers and volumes are removed afterward. This checks the publishing integration, not a
hosted Woodpecker/Gitea Actions runner.

For an isolated multi-project publishing and HTTP concurrency check, run `npm run test:concurrency` with Go and Docker
available. See [the measured workload and capacity limits](docs/concurrency-testing.md). The test leaves results under
`.local/concurrency-*` and removes its disposable Storage container afterward.

## Follow upstream

Current pins: Allure **3.22.1**, Storage **1.1.2** (immutable container digest), official GitHub action **0.11.3**
(commit SHA). No Allure report HTML or upstream Storage source is patched.

[Renovate](renovate.json) opens dependency PRs on Monday mornings (Europe/Copenhagen), at most five at a time, and
lists everything on its Dependency Dashboard issue. It covers Go modules and inline Go tools, npm (including
overrides), Dockerfiles, Compose, workflows, the composite action, the examples and the integration-test images,
keeping action SHAs and image digests pinned. Non-major updates are grouped per ecosystem; `allure` and
`@allurereport/ci` move together; majors and Storage arrive as separate PRs. Security fixes skip the schedule. Every
merge is manual and needs a green `CI` check.

Two upgrades need manual work:

- **oapi-codegen**: run `make openapi` on the Renovate branch and commit `internal/api/api.gen.go`; CI rejects stale
  generated code.
- **Scalar**: not managed by Renovate. Change the version in `internal/portal/web/docs.html` and the
  `script-src` policy in `internal/portal/docs.go`, and replace the `integrity` hash, in one commit.

The npm dependency tree overrides DOMPurify to **3.4.17** for the published security fix. **Allure 3.22.1 also ships
prebuilt browser assets containing DOMPurify 3.4.16; npm overrides do not rebuild those assets.** Keep report content
trusted and the report origin separate, and adopt an upstream release with rebuilt assets when available. `npm audit`
covers the installed dependency tree, not embedded browser bundles.

See [the architecture decision](docs/adr/0001-report-lifecycle.md), [domain glossary](CONTEXT.md),
and [HTTP interfaces](docs/api.md).

The [updated delivery plan](docs/plan.md) tracks the accepted requirements, completed follow-ups and intentionally
deferred work.

The completed review, fixes, and test evidence are recorded in [verification](docs/verification.md).
