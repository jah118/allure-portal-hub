# Development and tests

Use Go 1.27+, Node 22+ (Node 24 recommended), and Docker with Linux containers for container tests.
Run commands from the repository root. GNU Make is optional; `make help` lists shortcuts.

## Quick checks

```sh
npm ci --ignore-scripts
go test ./... -count=1
go vet ./...
npm test
npm run format:check
```

With GNU Make and a POSIX shell, `make fast` also checks Go formatting, generated OpenAPI code and Staticcheck.

## Run the portal during development

Copy `.env.example` to `.env` and fill the required secrets as described in the [README](../README.md#start-locally).
Then, with GNU Make and a POSIX shell:

```sh
make storage
make run
```

Storage listens on `localhost:3000`; the portal keeps its database in `.local/data`.
Stop the portal with Ctrl+C and Storage with `make storage-stop`.
For the complete container stack instead, run `docker compose up --build -d`.

## Integration checks

| Command                    | What it checks                                                                                                               |
| -------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `npm run test:containers`  | Builds both images; tests isolated Compose services, publishing, Gitea comments, ownership, sessions, restart and revocation |
| `npm run test:concurrency` | Multi-project publishing with concurrent readers; see [results and limits](concurrency-testing.md)                           |
| `npm run test:integration` | Real CLI and a local Storage checkout, including history, retention, portable output and paired backup/restore               |

Container tests use disposable services and volumes. Concurrency tests retain logs under `.local/concurrency-*`.
These checks do not use the deployment's data or run the actual Java/.NET test runtimes.
The container suite exercises Woodpecker, Gitea, Forgejo and GitLab variables and real Gitea comments.
It does not run hosted CI runners; GitLab notes use a fake API, and GitHub Actions is not exercised by that suite.

To prepare the Storage checkout for `test:integration` without Docker:

```sh
git clone --depth 1 --branch v1.1.2 https://github.com/allure-framework/allure-report-storage.git .local/report-storage
npm --prefix .local/report-storage install --omit=dev --ignore-scripts
npm --prefix .local/tooling install --ignore-scripts typescript@5.9.3 @types/node@22
node .local/tooling/node_modules/typescript/bin/tsc --project .local/report-storage/tsconfig.json --typeRoots .local/tooling/node_modules/@types
go build -o .local/allure-portal-hub ./cmd/allure-portal-hub
npm run test:integration
```

On Windows, use `.local/allure-portal-hub.exe` as the build output.
Use `STORAGE_SOURCE_DIR` for another built Storage checkout, or `KEEP_INTEGRATION=true` to retain test data.

## API changes and dependencies

Edit `internal/api/openapi.yaml`, then run `go generate ./internal/api` (or `make openapi`). Commit the generated code too.
Go tests validate the contract and routes. The browser reference at `/docs` needs jsDelivr; `/openapi.json` works offline.

The [CI workflow](../.github/workflows/ci.yaml) adds race tests, Staticcheck, dependency vulnerability checks and
amd64/arm64 container integration. Require its aggregate `CI` check before merging.

Renovate opens dependency PRs for manual review. Keep Allure CLI and `@allurereport/ci` versions aligned.
After oapi-codegen upgrades, regenerate the API. Scalar upgrades require matching changes to the version and integrity
hash in `internal/portal/web/docs.html` and the script policy in `internal/portal/docs.go`.
Keep action SHAs and Storage image digests pinned. See [releasing](releasing.md) to publish images.
