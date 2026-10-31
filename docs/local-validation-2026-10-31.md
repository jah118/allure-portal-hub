# Local publishing validation - 2026-10-31

Tested the current Allure Portal Hub checkout with real Java/JUnit results from
`C:\Users\jonas\Documents\GitHub\Holiday-API-wrapper`, branch `test/play-with-allure`,
commit `2d3a229c9ef56db0842f6b00e2c619e6c243303d`.

The local Compose services remain running. View the reports at
[Holiday API wrapper local runs](http://localhost:8080/p/holiday-api-wrapper-local?branch=test%2Fplay-with-allure).

## Results

| Execution | Tests | Publication | Native history points |
| --- | --- | --- | --- |
| Fresh Java run 1 | 467 passed, no failures/errors/skips | Ready | 1 |
| Fresh Java run 2 | 467 passed, no failures/errors/skips | Ready | 2 |
| Fresh Java run 3 | 467 passed, no failures/errors/skips | Ready | 3 |
| Republish run 3 into its existing report output directory | Same 467 results | New ready report | 4 |

Each fresh Java execution used its own results directory, preventing accumulation of old adapter output.
The republish reused run 3's inputs intentionally; it was not a fourth Java test execution.

Checked catalog status/counts/commit metadata, slash-branch filtering, Latest API/redirect, native entrypoints,
and history after each publication. Browser checks also opened test steps, per-test history, and an older result
through its history link. Restarting both Compose services preserved all four reports and Latest.

The temporary validation credential was revoked; authenticated history requests then returned 401 while public
reports remained readable. Generated output, sanitized evidence, and logs are under ignored `.local/holiday-validation*`.

## Bugs fixed

- Local git remote parsing discarded HTTP schemes and HTTPS ports and retained `.git` when followed by a slash.
  HTTP(S) web origins now retain their scheme/port; SSH remotes still infer HTTPS without the SSH transport port.
- A generation/configuration failure could reuse the previous published summary, announce the old URL, and write
  the new run's metadata onto it. The helper now accepts only a newly published URL. The regression failed before
  the fix and passes afterward. A real invalid-config run also returned failure without changing the catalog/metadata.

Updated the PowerShell publishing example and documented fresh results directories. Normalized files that failed
the formatting gates; regeneration of the OpenAPI code produced no substantive changes.

## Checks passed

- `go test ./... -count=1 -timeout 120s` and `go vet ./...` on Windows with loopback access.
- `go test -race ./... -count=1 -timeout 120s` in the pinned Linux Go build image, source mounted read-only.
- Pinned Staticcheck `v0.8.2`, Go formatting, OpenAPI regeneration, and `git diff --check`.
- `npm test`: 16 tests, including both new publishing regressions; `npm run format:check`.
- `npm run test:integration`: real Storage/Allure generation, mixed adapter fixtures, native branch history,
  PR metadata, empty attachments, 100-report retention, restart, revocation, and paired backup/restore.
- `npm run test:containers`, rerun with the final publisher fix: actual images, permissions, disabled sessions,
  Woodpecker/Gitea publication, scoped Gitea PR comments without duplication, restart, and revocation.

## Repeat a fresh local run

Create a new project publishing token in the local portal, then run this in PowerShell. Each invocation uses fresh
result/report directories and preserves existing build output and source files.

```powershell
$hub = 'C:\Users\jonas\Documents\GitHub\allure-portal-hub'
Set-Location 'C:\Users\jonas\Documents\GitHub\Holiday-API-wrapper'
$env:JAVA_HOME = 'C:\Users\jonas\.jdks\liberica-full-25.0.4.1'
$env:Path = "$env:JAVA_HOME\bin;$env:Path"
$env:ALLURE_TOKEN = 'ars1.REPLACE_WITH_PROJECT_TOKEN'
$run = Join-Path $hub ('.local\holiday-validation\manual-' + [guid]::NewGuid())
$results = Join-Path $run 'allure-results'
$env:ALLURE_OUTPUT = Join-Path $run 'allure-report'
.\mvnw.cmd test -B --no-transfer-progress '-Dfmt.skip=true' "-Dallure.results.directory=$results"
$testExit = $LASTEXITCODE
node "$hub\ci\local.mjs" "$results"
$publishExit = $LASTEXITCODE
"Test exit: $testExit; publish exit: $publishExit"
Remove-Item Env:ALLURE_TOKEN, Env:ALLURE_OUTPUT
```

The Java test runs covered Maven's `test` phase, not the Holiday project's full `verify` lifecycle or PostgreSQL
integration tests. Hosted CI, production deployment, and a new dependency vulnerability scan were not tested.
