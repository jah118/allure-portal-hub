# Development and tests

Use Go 1.27+ and Node 24+.
Run commands from the repository root. Docker tests need the Linux engine.
GNU Make with a POSIX shell is optional; `make help` lists shortcuts.

## Quick checks

```sh
npm ci --ignore-scripts
go test ./... -count=1
go vet ./...
npm test
npm run format:check
```

`make fast` also checks Go formatting, generated OpenAPI code, and Staticcheck.
`make cover` prints Go statement coverage across packages.
`make fuzz` runs each Go fuzz target for 30 seconds (`make fuzz FUZZTIME=5m` for longer); plain `go test` replays their seed inputs.
To replay a failure, unpack the `fuzz-inputs` artifact at the repository root and run `go test ./...`.
Commit the failing input under `testdata/fuzz/` with the fix.

## Run during development

Fill `.env` using the [setup guide](../README.md#start-locally), then run with Make and a POSIX shell:

```sh
make storage
make run
```

Storage listens on `localhost:3000`; the portal database is in `.local/data`.
Stop the portal with Ctrl+C and Storage with `make storage-stop`.
For the complete container stack, use `docker compose up --build -d` instead.

## Integration checks

| Command                    | Checks                                                                                               |
| -------------------------- | ---------------------------------------------------------------------------------------------------- |
| `npm run test:browser`     | Main workflows, dialogs, forms and page layout in Chromium                                           |
| `npm run test:containers`  | Image builds, Compose health, publishing, Gitea comments, permissions, sessions, restart, revocation |
| `npm run test:concurrency` | Concurrent readers and publishers; [measurements and limits](concurrency-testing.md)                 |
| `npm run test:integration` | Native Storage, report history, retention, portable output, paired backup/restore                    |

These suites use disposable data. Concurrency logs remain in `.local/concurrency-*`.
They generate reports from test fixtures; they do not run Java/.NET test runtimes.
The container suite uses real Gitea comments, simulated CI variables, and a fake GitLab note API.
It does not run hosted CI runners or GitHub Actions.

### Browser tests

Install Chromium once, and again after Playwright updates:

```sh
npx playwright install chromium
npm run test:browser
```

On Linux, add `--with-deps` to also install the system libraries Chromium needs.

The suite builds the hub and starts Storage in Docker on free ports. To debug a failure, open its trace
with the `npx playwright show-trace` command printed below it, or read the hub's log in
`.local/browser-results/hub.log`. In CI, both are in the `browser-results` artifact for 7 days.

To read the last run as an Allure report, generate it and open `.local/allure-report/index.html`:

```sh
npx allure awesome --single-file --output .local/allure-report .local/allure-results/browser
```

### Prepare native Storage

For `test:integration` without Docker:

```sh
git clone --depth 1 --branch v1.3.0 https://github.com/allure-framework/allure-report-storage.git .local/report-storage
npm --prefix .local/report-storage install --omit=dev --ignore-scripts
npm --prefix .local/tooling install --ignore-scripts typescript@5.9.3 @types/node@22
node .local/tooling/node_modules/typescript/bin/tsc --project .local/report-storage/tsconfig.json --typeRoots .local/tooling/node_modules/@types
go build -o .local/allure-portal-hub ./cmd/allure-portal-hub
npm run test:integration
```

On Windows, build to `.local/allure-portal-hub.exe`.
If Storage is already built, skip its setup. `STORAGE_SOURCE_DIR` selects another built checkout;
`KEEP_INTEGRATION=true` retains test data.

### Run real local CI runners

The optional platform suite runs the example workflows on local Forgejo, Gitea, Woodpecker, and GitLab servers.
It also tests the local shell publisher; GitHub Actions is not included.
It publishes **committed HEAD**, so commit changes you want to test first.

```sh
node test/platforms/run.mjs forgejo
```

Choose `forgejo`, `gitea`, `woodpecker` (Forgejo forge), `woodpecker-gitlab`, `gitlab`, or `local`; omit names to run all.
Run only one instance: it uses fixed `allure-platforms` services and ports and removes them afterward.
GitLab needs about 6 GB of memory and several minutes to start. `--keep` leaves the stack for inspection.

## API changes

Edit [internal/api/openapi.yaml](../internal/api/openapi.yaml), then run `go generate ./internal/api`
(or `make openapi`). Commit the generated code too. Go tests check the contract and routes.
The browser reference at `/docs` needs jsDelivr; `/openapi.json` works offline.

## Dependencies and CI

[CI](../.github/workflows/ci.yaml) adds race tests, Staticcheck, fuzzing, vulnerability checks, and amd64/arm64 container tests.
It also scans the portal image with Docker Scout when the `DOCKERHUB_USER` and `DOCKERHUB_PAT` secrets exist;
forks and fork PRs skip the scan. Require its aggregate `CI` check before merging.

CI fuzzes each target for 30 seconds, and [Fuzz](../.github/workflows/fuzz.yaml) runs nightly for 5 minutes per target.
Both reuse inputs from successful runs on `main` when available. Start **Fuzz** manually to choose a duration
in seconds or minutes. A failure uploads only newly discovered inputs for 7 days.

Other workflows run on their own: [CodeQL](../.github/workflows/codeql.yaml) on PRs, `main` and weekly;
[OpenSSF Scorecard](../.github/workflows/scorecard.yaml) on `main` and weekly; and [stale](../.github/workflows/stale.yaml)
daily, which closes issues after 90 + 14 inactive days and PRs after 45 + 14.

Dependabot opens weekly update PRs for npm, Go modules,
and live GitHub Actions workflows. Renovate covers images, the Go toolchain, inline Go tools,
CI examples, and the Node version, which is held at 24. Both use manual review.

- Keep `allure` and `@allurereport/ci` versions aligned, action SHAs pinned, and Storage image digests pinned.
- After oapi-codegen upgrades, regenerate the API.
- For Scalar upgrades, update the version/integrity hash in `internal/portal/web/docs.html` and the script policy
  in `internal/portal/docs.go` together.

See [releasing](releasing.md) to publish images.

### Test reports

The main CI workflow combines Go unit tests, Node.js tests, Playwright, each Go fuzz target,
and container checks on amd64 and arm64. Open the standalone HTML report from the Actions summary
within 30 days. The report shows which attempt supplied each result. A rerun of one job uses the
earlier results for jobs that did not rerun. Missing results fail the check. Browser logs, traces,
and failing fuzz inputs stay in their diagnostic artifacts. Only approved screenshots enter the report.

### Publishing this repository's tests

Before enabling the workflow, configure these repository secrets under **Settings → Secrets and variables → Actions**.

- `ALLURE_TOKEN` is the project's publishing token.
- `ALLURE_REPORT_URL` is the HTTPS origin configured as `REPORT_BASE_URL` in the deployment.
  The token must contain this same origin. Use the report server address without a path.

CI publishes one report per test attempt on trusted branch pushes, same-repository PRs, manual runs
on main, and validated releases. Push and PR runs have separate labels. Fork and Dependabot runs
keep the downloadable report and skip the upload. Only the publishing step receives the secrets.
It prints a status without a portal link. Reports and metadata are public by default.

Failed tests still publish available results. A missing secret, address mismatch, upload error, or
failed metadata update fails CI and blocks releases. Check the portal for the run and attempt before
retrying an uncertain upload. If the report is already in branch history, rerun the report job to
retry metadata. Rerun all jobs if earlier artifacts have expired.

### GitHub Pages

[Allure Pages](../.github/workflows/allure-pages.yaml) publishes one report after a successful
push CI run whose commit still matches the tip of `main`. Before enabling the site, check that
the repository supports Pages and review a successful run's report, including its test names and
attachments, for public exposure. Select **GitHub Actions** as the Pages source and set the
repository Actions variable `ALLURE_REPORT_PAGES` to `true`. The deployment environment shows the
site URL once a deployment succeeds. The site also serves `coverage.json`, the Go coverage
behind the README badge.
