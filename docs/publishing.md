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

## Publish from CI

Run publication after tests, including when tests fail. Keep test failures visible in the pipeline.
Use secrets only with trusted contributors; the examples exclude or require approval for untrusted PRs.

| Runner         | Setup                                                                                                                                                                                             |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Gitea Actions  | Copy [this workflow](examples/gitea-actions.yaml). Replace the publisher repository and `PINNED_COMMIT`. Add `ALLURE_TOKEN` and `ALLURE_GITEA_TOKEN` secrets.                                     |
| Woodpecker     | Copy [this pipeline](examples/woodpecker.yaml). Choose an existing publisher image tag and configure registry access. Add `allure_token` and `allure_gitea_token` secrets for the allowed events. |
| GitHub Actions | Copy [this workflow](examples/github-actions.yaml). Install a pinned Allure CLI in the consumer project and copy [ci/allurerc.mjs](../ci/allurerc.mjs) to `allurerc.mjs`. Add `ALLURE_TOKEN`.     |

All three examples use Playwright; configure `allure-playwright` as a reporter and commit your dependency lockfile first.
The GitHub action adds comments and checks **after** CLI publication; it does not generate reports.

For Gitea comments, use a bot credential with `read:user` and `write:issue` permissions. Serialize runs for the same PR
to avoid duplicate first comments. Comments are optional: omit `gitea-token` in Gitea or the `GITEA_TOKEN` mapping in
Woodpecker. Woodpecker fails before starting the publisher if a referenced secret is missing or unavailable for the event.

To run the helper directly, install dependencies in the hub checkout, then run
`node /path/to/allure-portal-hub/ci/publish.mjs /path/to/allure-results` from the consumer workspace.
It requires the runner's repository and branch metadata; outside CI use `local.mjs`.

## Publisher options

| Variable                    | Default / purpose                                                                                 |
| --------------------------- | ------------------------------------------------------------------------------------------------- |
| `ALLURE_TOKEN`              | Required project publishing token                                                                 |
| `GITEA_TOKEN`               | Optional PR comment credential                                                                    |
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
