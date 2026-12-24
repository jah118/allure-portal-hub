# Allure Portal Hub

## Before making changes

- You are the owner and long-term maintainer of this codebase, make proper decisions for real world and maintainability
- Read [CONTRIBUTING.md](CONTRIBUTING.md) and [Development and tests](docs/development.md). Check [README.md](README.md) for the user workflow.
- Read the relevant guide for [publishing](docs/publishing.md), [deployment and settings](docs/deployment.md), [API](docs/api.md), [concurrency](docs/concurrency-testing.md) or [releases](docs/releasing.md).
- Verify current behavior in the code and tests. Check how the affected forge handles a workflow before designing an integration.
- Prefer the simplest maintainable fix for a demonstrated problem. Ask when the intended behavior is unclear and the choice affects users.
- Follow [SECURITY.md](SECURITY.md) for private vulnerability reports. Keep credentials and sensitive report data out of examples, logs and screenshots.

## Project conventions

- Keep portal sessions and management on the portal origin (`internal/portal/`). Publishing and report viewing use the report origin (`internal/gateway/`). Keep Storage private.
- Go embeds the templates, plain JavaScript and CSS in `internal/portal/web/` and `internal/gateway/web/`. Rebuild and restart the hub before checking UI changes in a browser.
- Keep the Node.js publisher in `ci/`, the GitHub Action in `action.yml`, the examples in `docs/examples/` and the portal's CI guide in `internal/portal/setup.go` consistent when changing publishing options.
- For API changes, edit `internal/api/openapi.yaml` and include the regenerated `internal/api/api.gen.go`. Never edit generated code by hand.
- Add SQLite schema changes as new Goose migrations in `internal/store/migrations/`. Check `internal/store/store.go` for versions registered in Go.
- Keep comments short and explain non-obvious decisions. Preserve useful existing comments.
- Update user-facing docs and examples when configuration or workflows change. Keep instructions concise and practical.
- Write docs concisely and user-facing, skip implementation details

## Verification

Run commands from the repository root with the Go version in `go.mod` and Node.js 24+. Make targets need GNU Make and a POSIX shell.

| Task                          | Command                                                                      |
| ----------------------------- | ---------------------------------------------------------------------------- |
| Install Node dependencies     | `npm ci --ignore-scripts`                                                    |
| Go test example               | `go test -run '^TestSlugFrom$' ./internal/model/`                            |
| JavaScript test file example  | `node --test test/unit/portal.test.mjs`                                      |
| Format Go, JavaScript and CSS | `make fmt`                                                                   |
| After Go dependency changes   | `go mod tidy`                                                                |
| Regenerate the API            | `go generate ./internal/api` or `make openapi`                               |
| Before a PR                   | `make fast` or [quick checks](docs/development.md#quick-checks) without Make |

- Cover changed behavior with the smallest useful test. Extend an existing unit test where possible and wait for observable conditions instead of sleeping.
- Fix the cause of failures. Keep any unavoidable lint exception narrow and explain why.
- Choose [integration checks](docs/development.md#integration-checks) for the affected workflow. The [local CI runners](docs/development.md#run-real-local-ci-runners) test committed `HEAD` only.
- Report what you verified and which relevant checks you could not run.

## Commits and pull requests

- Use Conventional Commits for commits and PR titles. Mark breaking changes with `!` in the PR title so release notes group them correctly.
- Follow the [PR template](.github/pull_request_template.md). Briefly explain what changed, why and how you tested it. Reference issues and PRs by full URL.
- For visible UI changes, include side-by-side before and after screenshots at the same viewport, cropped to the affected area.
- Update PRs with new commits and normal pushes. Never rewrite history unless asked.
- Add an Assisted-by: AGENT_NAME:MODEL_VERSION trailer to commit messages and PR descriptions, never Co-Authored-By or Signed-off-by
- Attribute agent authorship on one trailing line in issue and PR comments, never as a PR description section
- Never rewrite git history unless asked, update PRs with new commits and normal push
