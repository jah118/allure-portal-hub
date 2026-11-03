# Publish reports

Create a project and publishing token in the portal first. Save the token as `ALLURE_TOKEN`.
The token contains the report server address: **that address must be reachable from the publishing machine**.
In hosted CI, `localhost` refers to the runner. Use your deployed report hostname instead.
Changing `REPORT_BASE_URL` requires new project tokens.

## Publish locally

You need Node 22+, Git, and your test framework's Allure reporter.

1. In the **hub checkout**, install the publisher:

   ```sh
   npm ci --ignore-scripts
   ```

2. In **your test repository**, run tests and publish the results. Replace the hub path and token:

   ```sh
   # Bash / Git Bash
   export ALLURE_TOKEN='ars1.REPLACE_WITH_YOUR_TOKEN'
   mvn clean test
   node /path/to/allure-portal-hub/ci/local.mjs target/allure-results
   ```

   ```powershell
   # PowerShell
   $hub = 'C:\path\to\allure-portal-hub'
   $env:ALLURE_TOKEN = 'ars1.REPLACE_WITH_YOUR_TOKEN'
   .\mvnw.cmd clean test
   node "$hub\ci\local.mjs" target\allure-results
   ```

   These examples assume Maven with an Allure reporter already configured. Other frameworks use the same publisher:

   | Test setup                               | Results directory                                |
   | ---------------------------------------- | ------------------------------------------------ |
   | Maven: `allure-junit5` / `allure-testng` | `target/allure-results`                          |
   | Gradle: `io.qameta.allure`               | `build/allure-results`                           |
   | .NET: `Allure.NUnit` / `Allure.Xunit`    | `bin/<Configuration>/<framework>/allure-results` |
   | Python: `allure-pytest`                  | The `--alluredir` value                          |
   | Playwright: `allure-playwright`          | `allure-results`                                 |

Start each test run with fresh results; old files can mix previous tests into the report.
You can pass several results directories to `local.mjs` for multi-module builds.
Local publications share branch history and retention with CI; use a separate project for experiments.

Repository, branch and commit come from `origin` and `HEAD`. For unusual checkouts, set:

| Variable                                | When needed                                           |
| --------------------------------------- | ----------------------------------------------------- |
| `GITHUB_REF_NAME`                       | Detached HEAD                                         |
| `GITHUB_SERVER_URL`                     | Forge web address differs from the git remote         |
| `GITHUB_REPOSITORY`                     | Override `owner/repo`, for example with nested groups |
| `GITEA_PR_NUMBER` and `GITHUB_BASE_REF` | Publish as a PR against its target branch             |

The [shell wrapper](examples/local-publish.sh) is an optional shortcut.
Local publishing does not discover PRs or push your Git branch. For a Gitea/Forgejo PR comment, also set
`ALLURE_COMMENT_TOKEN`. Generate a new report to pick up changes to CI detection; existing reports keep their metadata.

## Publish from CI

Run publication after tests, including when tests fail. Keep test failures visible in the pipeline.
Use secrets only with trusted contributors; the examples exclude or require approval for untrusted PRs.

All examples use Playwright: install and configure `allure-playwright` in your test project and commit its lockfile.
Replace the test step and results path for other frameworks.

| Platform                | Example                                  | Publishing and comments                                                  |
| ----------------------- | ---------------------------------------- | ------------------------------------------------------------------------ |
| Gitea / Forgejo Actions | [Workflow](examples/gitea-actions.yaml)  | Composite action; optional PR comment with `comment-token`               |
| GitHub Actions          | [Workflow](examples/github-actions.yaml) | Native Allure CLI; official `allure-action` adds PR comments/checks      |
| GitLab CI               | [Pipeline](examples/gitlab-ci.yaml)      | Publisher image; native Allure detection and optional merge request note |
| Woodpecker              | [Pipeline](examples/woodpecker.yaml)     | Publisher image; PR comments on Gitea/Forgejo forges only                |

1. Copy the example into your test repository's CI configuration.
2. Replace `PINNED_COMMIT` or the publisher image version with one containing the features you need.
   Private GHCR images require [registry credentials](deployment.md#use-released-images) on the runner.
3. Add `ALLURE_TOKEN` as a CI secret. For comments, add the optional credential below.

If the publisher changes are not released yet, build this checkout and push to a registry your runner can access.
Replace the image name below, then use it in the GitLab or Woodpecker example:

```sh
docker build -f Dockerfile.ci -t YOUR_REGISTRY/allure-portal-hub-ci:YOUR_TAG .
docker push YOUR_REGISTRY/allure-portal-hub-ci:YOUR_TAG
```

| Platform        | Additional setup                                                                                                                                                                                                  |
| --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Gitea / Forgejo | Set `ALLURE_COMMENT_TOKEN` to a bot credential with `read:user` and `write:issue` permissions. Serialize runs for the same PR to avoid duplicate first comments.                                                  |
| GitHub          | Install a pinned `allure` CLI in the test project's lockfile and copy [ci/allurerc.mjs](../ci/allurerc.mjs) to `allurerc.mjs`. The example uses `GITHUB_TOKEN` for comments.                                      |
| GitLab          | Set masked CI/CD variables. For comments, use a project access token with `api` scope as `ALLURE_COMMENT_TOKEN`; a CI job token is insufficient. Keep the example's empty image entry point and result artifacts. |
| Woodpecker      | Add `allure_token` and, if used, `allure_comment_token` secrets for the allowed events. Require approval for trusted PRs before exposing secrets.                                                                 |

Comments are optional: omit `comment-token` from the action or `ALLURE_COMMENT_TOKEN` from the job.
Remove unused Woodpecker secret mappings; a missing or event-restricted secret prevents the container from starting.
**Upgrading an older setup:** replace `GITEA_TOKEN` / `ALLURE_GITEA_TOKEN` with `ALLURE_COMMENT_TOKEN`,
`gitea-token` with `comment-token`, and Woodpecker's `allure_gitea_token` with `allure_comment_token`.

To run the helper directly, install dependencies in the hub checkout, then run
`node /path/to/allure-portal-hub/ci/publish.mjs /path/to/allure-results` from the consumer workspace.
GitHub and GitLab use native Allure detection. Gitea, Forgejo and Woodpecker use a compatibility adapter;
their reports show a cosmetic Drone icon. Local runs normally use native Git detection; branch overrides and PR metadata use the adapter.
Woodpecker uses `CI_FORGE_TYPE` for forge-specific PR links; comments on unsupported forges are skipped.

## Branch links

**View branch ↗** opens the branch on your forge; **Filter reports** shows that branch's reports in the portal.
Links work automatically for github.com, gitea.com, codeberg.org and gitlab.com.
For self-hosted forges, set **Branch URL template** in project settings: copy a real branch URL and replace its branch name with `{branch}`.

| Forge             | Template example                                          |
| ----------------- | --------------------------------------------------------- |
| GitHub Enterprise | `https://git.example/team/repo/tree/{branch}`             |
| Gitea / Forgejo   | `https://git.example/forge/team/repo/src/branch/{branch}` |
| GitLab            | `https://git.example/group/repo/-/tree/{branch}`          |
| Query-based URL   | `https://git.example/repo/browse?at={branch}`             |

The portal escapes branch names automatically. Unknown hosts without a template show only the report filter.
The branch must exist on the forge. PR links come from the published run's metadata.

## Monorepos

Create one portal project and token per subproject; they can all use the same Git repository URL.
Publish each folder's results with its own token to keep report history separate.
Use separate working directories or `ALLURE_OUTPUT` paths for parallel jobs: generation cleans the output directory.
Passing several result directories in one publication combines them into one report instead.

## Publisher options

| Variable                    | Default / purpose                                                                                 |
| --------------------------- | ------------------------------------------------------------------------------------------------- |
| `ALLURE_TOKEN`              | Required project publishing token                                                                 |
| `ALLURE_COMMENT_TOKEN`      | Optional Gitea, Forgejo or GitLab comment credential                                              |
| `ALLURE_CONFIG`             | Custom config; default is `ci/allurerc.mjs` in the hub checkout                                   |
| `ALLURE_OUTPUT`             | `allure-report`; **this directory is cleaned before generation**                                  |
| `ALLURE_REPORT_NAME`        | `Allure Report`                                                                                   |
| `ALLURE_SKIP_WITHOUT_TOKEN` | `true` skips publication when the helper has no token; does not bypass missing Woodpecker secrets |

A custom config must retain `allureService: { accessToken: process.env.ALLURE_TOKEN }` and
`plugins: { awesome: { options: { publish: true } } }`.
Use native Allure settings for grouping, environments, quality gates and `historyLimit` (default 10).
History is fetched remotely; do not copy Allure 2 history directories.
PRs publish under their source branch and compare against the target branch; other branches fall back to the main branch.

The helper writes `allure-report/summary.md` and prints the live URL before updating metadata or comments.
A failed comment step can therefore leave a successfully published report. Generation and quality-gate failures still
return a failing exit status. Empty results are allowed by Allure; check for required test artifacts in your test job.

## Portable reports

Run this in the hub checkout after installing dependencies; replace the results path:

```sh
npx --no-install allure generate /path/to/allure-results --config docs/examples/offline-allurerc.mjs --output allure-offline --clean
```

Share `allure-offline/index.html` as a CI artifact. It embeds data and attachments; large attachments make a large file.
The pinned upstream plugin includes an optional Google Analytics loader, so opening the file may attempt a network request.
