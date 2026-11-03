# Multi-project and concurrency checks

Run from the repository root with Go, Node, and the Linux Docker engine:

```sh
npm ci --ignore-scripts
npm run test:concurrency
```

The test builds the portal, starts the pinned Storage image on random loopback ports, and uses a separate database.
It does not use the deployment's `.env` or volumes. Processes and the container stop afterward;
reports, logs, and `results.json` remain in `.local/concurrency-*`.

## Local measurements: 31 October 2026

Windows host, native Go portal, Docker Desktop Linux Storage, and a local Node publisher/load generator.
Storage: `v1.1.2@sha256:4ac7c5b771fc5c3773871d10b0a354cda63e137097bd05c43dee796a543a1b8b`.

- Three projects with separate tokens, main/feature branches, and 25 signed-in accounts.
- Twelve real CLI reports: four publishers at once, 100 passing tests and a 1 MiB attachment each; **23.04 s** total.
- Another 120 minimal native publications: twelve publishers at once; **22.41 s** total.
  These test draft/upload/completion, without Allure generation.
- Branch filtering, latest links, search, cross-project upload rejection, ready state, and pagination passed.

| Reader workload          | Concurrent clients | Requests | HTTP errors | p95 response |
| ------------------------ | -----------------: | -------: | ----------: | -----------: |
| During CLI publishing    |                 25 |   41,046 |           0 |      35.4 ms |
| Short browsing burst     |                 25 |    2,000 |           0 |      18.3 ms |
| Short browsing burst     |                 50 |    2,000 |           0 |      37.2 ms |
| Short browsing burst     |                100 |    2,000 |           0 |      74.3 ms |
| During native publishing |                 50 |   46,259 |           0 |      56.5 ms |

Readers consume project/admin pages, report HTML, and report-list JSON using authenticated and anonymous requests.
These **93,305 successful HTTP requests** do not represent full browsers loading assets and running JavaScript.
The 100-client phase lasted only 0.68 s. A separate browser check rendered a 100-test report.

## Navigation follow-up: 1 November 2026

With viewer HTML and latest-to-viewer checks added, **82,815 reader requests** completed without HTTP errors.
CLI publishing took **18.52 s**; the native burst took **17.18 s**.
The 100-client burst had a **71.4 ms p95** and lasted **0.61 s**.

Browser checks covered project switching, slug search, no-match feedback, Escape dismissal,
branch-preserving return links, test details/attachments, and a 390 px viewport.
These are historical local results, not a production capacity guarantee.

## Capacity limits

| Area              | Limit                                                                             |
| ----------------- | --------------------------------------------------------------------------------- |
| Publishing        | One process-wide lock; slow uploads or Storage calls can delay other projects     |
| Database          | SQLite uses one connection; reads and writes queue                                |
| Project directory | Loads all projects with per-project latest-report queries; no pagination          |
| Uploads           | 250 MiB default per file; no aggregate concurrency or temporary-disk budget       |
| Login             | Four simultaneous password checks, 60 attempts/minute globally, five per username |
| Scaling           | Multiple portal replicas sharing a database are unsupported                       |

Generation runs in CI and report rendering runs in the browser; neither capacity is established by portal HTTP results.
TLS/ingress, slow networks/disks, near-limit uploads, huge reports, many projects, and long saturation runs were not measured.
Run the workload on deployment-equivalent hardware before setting a capacity target.
