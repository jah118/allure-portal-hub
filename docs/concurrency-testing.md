# Multi-project and concurrency checks

Run `npm run test:concurrency` after `npm ci --ignore-scripts`, with Go and the Linux Docker engine available.
The test builds the current Go portal, starts the immutable Storage image from `compose.yaml` in a disposable
container, and uses random loopback ports and a separate database. It never uses the deployment's `.env` or volumes.
The container and child processes stop afterward; generated reports, logs and `results.json` remain in
`.local/concurrency-*` for inspection. This is an opt-in local test, not part of the regular unit suite.

## Observed on 31 October 2026

Windows host, native Go portal, Docker Desktop Linux Storage, local Node publisher and HTTP load generator.
Storage: `v1.1.2@sha256:4ac7c5b771fc5c3773871d10b0a354cda63e137097bd05c43dee796a543a1b8b`.

- Three projects, each with its own publishing token; main and feature branches.
- Twelve real Allure CLI reports, four publishers at once, 100 passing tests and a 1 MiB attachment per report.
  All published successfully in 23.04 seconds while readers remained active throughout.
- Twenty-five distinct users signed in sequentially before the workload. Reader requests alternate between those
  sessions and anonymous access. Client concurrency describes simultaneous HTTP requests, not distinct browsers.
- Another 120 minimal native publications, twelve publishers at once, completed in 22.41 seconds under sustained reads.
  These exercise draft/upload/completion, not full Allure generation.
- Branch filtering, latest redirects, project search, cross-project upload rejection, ready state, and pagination
  across 124 reports passed without missing or duplicate report IDs.

| Reader workload | Concurrent clients | Requests | HTTP errors | p95 response |
| --- | ---: | ---: | ---: | ---: |
| Throughout full CLI publishing | 25 | 41,046 | 0 | 35.4 ms |
| Short mixed browsing burst | 25 | 2,000 | 0 | 18.3 ms |
| Short mixed browsing burst | 50 | 2,000 | 0 | 37.2 ms |
| Short mixed browsing burst | 100 | 2,000 | 0 | 74.3 ms |
| Throughout native publication burst | 50 | 46,259 | 0 | 56.5 ms |

Mixed browsing includes project pages, authenticated management pages, report HTML and report-list JSON.
Response bodies are consumed. This is 93,305 successful reader requests; it is not a benchmark of 100 browsers
executing JavaScript and loading every report asset. The 100-client phase lasted only 0.68 seconds.

A separate browser check followed project → feature-branch filter → latest report and confirmed that Allure
rendered its 100-test report. Project cards, search, branch filtering and latest links make the small-project flow
straightforward. The navigation follow-up adds a searchable switcher to project history pages and opens portal-linked
reports in a viewer toolbar with project/branch return navigation. Direct native report URLs remain unchanged and
have no injected toolbar. The measurements above describe the earlier build, before these navigation additions.

## Navigation follow-up: 1 November 2026

The updated workload also reads viewer HTML, verifies its native iframe URL, and resolves latest links to viewers.
With the same publishing fixtures and 25 signed-in accounts, 82,815 reader requests completed without HTTP errors.
Full CLI publishing took 18.52 seconds; the native publication burst took 17.18 seconds. The 100-client browsing
burst had a 71.4 ms p95 response time and lasted 0.61 seconds. These short local measurements are not a production
capacity guarantee.

Browser checks cover project switching, case-insensitive slug search, no-match feedback, Escape dismissal,
branch-preserving return navigation, native test details/attachments, and viewer layout at a 390 px viewport.

## Capacity limits visible in the code

- `internal/publication/publication.go` uses a process-wide read/write lock. Uploads may overlap, while history,
  draft creation, completion, metadata and management changes take the exclusive lock. A slow upload or Storage
  operation can delay publishing in unrelated projects. Multiple portal replicas sharing a database are unsupported.
- `internal/store/store.go` limits SQLite to one connection. Both reads and writes queue through it.
- `internal/portal/pages.go` loads all projects and queries the latest report separately for every matching card.
  The project directory has no pagination; this run covers three projects, not hundreds or thousands.
- `internal/gateway/upload.go` stages files on disk, with a 250 MiB default per-file limit. There is no aggregate
  upload concurrency or temporary-disk budget, so many large uploads can exhaust disk space.
- `internal/portal/login_limits.go` intentionally permits only four simultaneous password checks and 60 sign-in
  attempts per minute globally, with five per account. An arrival burst can be throttled even when browsing is fast.
- Generation happens in CI; the browser renders the report. Portal capacity alone does not establish CI worker
  capacity or browser responsiveness with huge reports.

These results establish a successful bounded local workload. Production ingress/TLS, network latency, slow disks,
near-limit files, very large reports, many projects and long-running saturation were not measured. Use the same
workload on deployment-equivalent hardware before setting a production capacity target.
