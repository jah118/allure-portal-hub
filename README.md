<img src="internal/portal/web/static/logo.svg" alt="" width="72">

# Allure Portal Hub

[![CI](https://github.com/jah118/allure-portal-hub/actions/workflows/ci.yaml/badge.svg)](https://github.com/jah118/allure-portal-hub/actions/workflows/ci.yaml)
[![CodeQL](https://github.com/jah118/allure-portal-hub/actions/workflows/codeql.yaml/badge.svg)](https://github.com/jah118/allure-portal-hub/actions/workflows/codeql.yaml)
[![Coverage](https://img.shields.io/endpoint?url=https://jah118.github.io/allure-portal-hub/coverage.json)](https://jah118.github.io/allure-portal-hub/)
[![Allure report on GitHub Pages](https://img.shields.io/badge/Allure-GitHub%20Pages-orange)](https://jah118.github.io/allure-portal-hub/)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/jah118/allure-portal-hub/badge)](https://scorecard.dev/viewer/?uri=github.com/jah118/allure-portal-hub)
[![Go version](https://img.shields.io/github/go-mod/go-version/jah118/allure-portal-hub)](go.mod)
[![Release](https://img.shields.io/github/v/release/jah118/allure-portal-hub)](https://github.com/jah118/allure-portal-hub/releases/latest)
[![License](https://img.shields.io/github/license/jah118/allure-portal-hub)](LICENSE)

Inspired by [fescobar/allure-docker-service](https://github.com/fescobar/allure-docker-service) and its multi-project report hosting.

This project was developed with **heavy use of AI coding tools**, including its code and documentation.

Self-hosted Allure 3 reports for multiple projects. Tests generate `allure-results`; the official Allure CLI
publishes reports through a Go portal to official [Allure Report Storage](https://github.com/allure-framework/allure-report-storage).

- Public project pages, branch history, and latest-report links.
- Searchable project switcher and report viewer with links back to the project and branch.
- Sign-in for project management, users, and project-scoped publishing tokens.
- Optional [Prometheus metrics and health probes](docs/deployment.md#monitoring).
- Local publishing and examples for GitHub, GitLab, Gitea, Forgejo, and Woodpecker.
- Optional [open modes](docs/publishing.md#open-instances): project creation without an account, and projects created on first publish.

![The projects page with the latest test results of each project](docs/images/home-page.jpg)

![A project page with report history, branch and PR links, and test totals](docs/images/project-page.jpg)

![A published Allure report in the portal's viewer, with links back to the project and branch](docs/images/report-viewer.jpg)

## Start locally

You need Docker Compose with Linux containers. The secret-generation commands also need Node.
Run commands from this checkout. ARM64 hosts need amd64 emulation for Storage; Docker Desktop includes it.
For Linux ARM64, see [deployment prerequisites](docs/deployment.md#deploy-with-https).

1. Copy [`.env.example`](.env.example) to `.env`:

   ```sh
   cp .env.example .env
   ```

   Set `ADMIN_PASSWORD` in `.env` to at least 15 characters.

2. Generate two separate secrets:

   ```sh
   node -e "console.log('STORAGE_BOOTSTRAP_TOKEN='+require('crypto').randomBytes(32).toString('hex'))"
   node -e "console.log('STORAGE_SIGNING_SECRET='+require('crypto').randomBytes(32).toString('hex'))"
   ```

   Each command prints a complete `NAME=value` line. Replace the matching lines in `.env` with the output.

   | Secret                    | Purpose                                                  |
   | ------------------------- | -------------------------------------------------------- |
   | `STORAGE_BOOTSTRAP_TOKEN` | Shared by the portal and Storage to create access tokens |
   | `STORAGE_SIGNING_SECRET`  | Used only by Storage to sign and verify tokens           |

   Both are required. Keep them private and stable across restarts.

3. Start the services and check their status:

   ```sh
   docker compose up --build -d
   docker compose ps
   ```

4. Open [the portal](http://localhost:8080), sign in as `admin` with your password, and create a project.
5. In project settings, create a publishing token. Save it as `ALLURE_TOKEN`; it is shown only once.

| Local address                           | Purpose                                             |
| --------------------------------------- | --------------------------------------------------- |
| [localhost:8080](http://localhost:8080) | Project pages, sign-in, settings, and API reference |
| [localhost:8081](http://localhost:8081) | Report hosting and publishing                       |

Reports and metadata are public. Publish only trusted test content.
`ADMIN_PASSWORD` creates only the first administrator; edit existing accounts on the People page.

If startup fails, run `docker compose logs portal storage` and check [troubleshooting](docs/deployment.md#troubleshooting).
After editing `.env`, run `docker compose up -d`; restarting containers does not reload their environment.

### Run released images

Choose a [release](https://github.com/jah118/allure-portal-hub/releases) and set `PORTAL_IMAGE=ghcr.io/jah118/allure-portal-hub:VERSION` in `.env`.

```sh
docker compose pull
docker compose up -d --no-build
```

Without `PORTAL_IMAGE`, use the local build command above. Back up both volumes before upgrading.

## Publish from a local machine

Use Node 24+, Git, and your test framework's Allure reporter.
First, install the publisher dependencies in the **hub checkout**:

```sh
npm ci --ignore-scripts
```

Then generate fresh `allure-results` in **your test repository** and publish from that directory.
Replace the token and hub path:

```sh
# Bash / Git Bash
export ALLURE_TOKEN='ars1.REPLACE_WITH_YOUR_TOKEN'
node /path/to/allure-portal-hub/ci/local.mjs allure-results
```

```powershell
# PowerShell
$env:ALLURE_TOKEN = 'ars1.REPLACE_WITH_YOUR_TOKEN'
node 'C:\path\to\allure-portal-hub\ci\local.mjs' allure-results
```

Repository, branch, and commit come from `origin` and `HEAD`. Replace `allure-results` with your reporter's output
(for example, `target/allure-results` for a configured Maven project).
See [local publishing](docs/publishing.md#publish-locally) for test commands, results paths, and branch/PR overrides.
For a shareable single-file report, see [portable reports](docs/publishing.md#portable-reports).

## Publish from CI

Tests use their normal Allure reporter and language toolchain. Publishing uses Node 24+.
Java is not needed on the server.

The project's settings show the steps for your CI, with the publishing step ready to copy. For a complete pipeline:

1. Configure the reporter to write `allure-results`, or adjust the example's results path.
2. Copy an example below and replace any `VERSION` in it with a [release](https://github.com/jah118/allure-portal-hub/releases).
3. Save the project token as the CI secret shown below. Publish after either test outcome, keeping test failures visible.

| Platform                | Publishing                                         | Token secret   | Example                                       |
| ----------------------- | -------------------------------------------------- | -------------- | --------------------------------------------- |
| Gitea / Forgejo Actions | Composite action from this repository              | `ALLURE_TOKEN` | [Workflow](docs/examples/gitea-actions.yaml)  |
| GitHub Actions          | Hub action for PR metadata, CLI for optional comments | `ALLURE_TOKEN` | [Workflow](docs/examples/github-actions.yaml) |
| GitLab CI               | Publisher container                                | `ALLURE_TOKEN` | [Pipeline](docs/examples/gitlab-ci.yaml)      |
| Woodpecker              | Publisher container                                | `allure_token` | [Pipeline](docs/examples/woodpecker.yaml)     |

**GitHub Actions.** Start with the hub action in project settings. It records the PR number and target branch
alongside the commit, CI run, and PR link. The [CLI example](docs/examples/github-actions.yaml) records the
PR link and uses the official Allure action for optional comments and checks. It requires a pinned
`allure` dependency and a copy of [ci/allurerc.mjs](ci/allurerc.mjs) in your test project.
Both paths skip fork and Dependabot runs. The [Action workflow](.github/workflows/action.yaml) tests both
against a disposable portal.

The publisher prints the report URL and saves a linked summary even when comments are disabled.
Review logs and artifacts before sharing them. The README badge points to this repository's
[optional GitHub Pages report](docs/development.md#test-reports).

GitHub limits:

- The CLI example and the composite action publish tags as GitHub builds. They put the tag in `GITHUB_HEAD_REF`
  so Allure uses it as the branch, and clear `GITHUB_REF_NAME` to avoid false PR links for tags such as `123/merge`.
  The CLI example sets these variables in the command because GitHub's runner controls them at step level.
  If Allure still names no branch, the composite action uses the Drone adapter.
- The composite action cannot comment on GitHub. It logs a skip when `comment-token` is set; use the official action.

GitLab limits:

- Merge requests from forks run in the fork without your CI/CD variables, so the `allure` job fails with
  `ALLURE_TOKEN is required` and nothing is published. Set `ALLURE_SKIP_WITHOUT_TOKEN: "true"` on the job to skip instead.

**The token includes the report address** from `REPORT_BASE_URL`. The runner must reach that address.
In hosted CI, `localhost` means the runner. The dashboard uses `BASE_URL`.
Set a deployed `REPORT_BASE_URL` before creating tokens; changing it requires replacement tokens.

PR comments are optional. Gitea/Forgejo and GitLab use an extra comment credential; GitHub uses `GITHUB_TOKEN`.
Woodpecker comments work on Gitea/Forgejo forges. Expose secrets only to trusted pipelines and keep the example's PR guards.
See [platform setup](docs/publishing.md#platform-setup) for credentials, GitHub configuration, and registry access.
For your own runner, see [custom CI publishing](docs/publishing.md#other-ci-systems), including a complete
container command and metadata variables. You can also [build the publisher image or run its Node helper](docs/publishing.md#use-the-publisher-image-or-node-helper).

## Branch links

**View branch ↗** opens the branch on your forge; **Filter reports** shows that branch's reports in the portal.
Branch links work automatically for github.com, gitea.com, codeberg.org, and gitlab.com.

For self-hosted or other forges, set **Branch URL template** in project settings.
Copy a real branch URL and replace the branch name with `{branch}`, for example:

```text
https://git.example/team/repo/src/branch/{branch}
```

Branch names are escaped automatically. Without a template, unknown hosts show only the report filter.
PR links use the run's published metadata; local publishing does not discover PRs or push branches.
See [branch-link templates](docs/publishing.md#branch-links) for GitHub Enterprise, Gitea/Forgejo, GitLab, and query-based URLs.

## API reference

Open [the Scalar API reference](http://localhost:8080/docs) on the portal, or download
[the OpenAPI contract](http://localhost:8080/openapi.json). For a deployed instance, use the same paths on its portal origin.
The reference covers public project/report reads, management, authentication, and publishing routes.

Management requests use the portal origin and a signed-in session; changes also require a CSRF token.
Publishing uses the report origin and a project token. Use the official publisher or an HTTP client for authenticated calls.
The browser reference needs internet access to jsDelivr; the JSON contract works offline.
See [the API guide](docs/api.md) for routes and the sign-in workflow.

## Production deployment

Use **one portal replica** with fresh portal and Storage volumes. Importing existing Storage is unsupported.
Before creating project tokens, set separate HTTPS hostnames in `.env`:

```dotenv
BASE_URL=https://hub.example.com
REPORT_BASE_URL=https://reports.example.com
```

Configure HTTPS at your reverse proxy or ingress:

| Hostname              | Upstream         |
| --------------------- | ---------------- |
| `hub.example.com`     | `127.0.0.1:8080` |
| `reports.example.com` | `127.0.0.1:8081` |

A containerized proxy should use `portal:8080` / `portal:8081` on the Compose network.
Keep Storage private and use hostnames without URL path prefixes. Apply changes with `docker compose up -d`.

Back up **both** volumes and their secrets together. Storage keeps 100 completed reports per branch by default;
Allure's 10-point history setting is separate from retention.
See [deployment and maintenance](docs/deployment.md) for settings, backups, recovery, and limits.

## More documentation

| Guide                                             | Covers                                                                 |
| ------------------------------------------------- | ---------------------------------------------------------------------- |
| [Publishing](docs/publishing.md)                  | Local runs, CI details, monorepos, publisher options, portable reports |
| [Deployment](docs/deployment.md)                  | HTTPS, released images, settings, accounts, backups, troubleshooting   |
| [API](docs/api.md)                                | Public reads, management authentication, publishing routes             |
| [Development](docs/development.md)                | Run locally, tests, dependency updates                                 |
| [Concurrency checks](docs/concurrency-testing.md) | Local measurements and capacity limits                                 |
| [Releasing](docs/releasing.md)                    | Version tags and image publication                                     |

## Contributing and support

- **Bugs, questions, and ideas:** open an [issue](https://github.com/jah118/allure-portal-hub/issues/new/choose); past reports are searchable in [all issues](https://github.com/jah118/allure-portal-hub/issues?q=is%3Aissue).
- **Security vulnerabilities:** report them privately as described in [SECURITY.md](SECURITY.md).
- **Code and docs:** see [CONTRIBUTING.md](CONTRIBUTING.md) for the pull request process and [development](docs/development.md) for the test suites.
- **Releases:** images and release notes are on the [releases page](https://github.com/jah118/allure-portal-hub/releases).

Licensed under the [Apache License 2.0](LICENSE).
