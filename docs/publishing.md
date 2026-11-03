# Publish reports

Create a project in the portal, create a token in its settings, and save it as `ALLURE_TOKEN`.
The token's report address must be reachable from the publisher. In hosted CI, `localhost` is the runner.
Set your deployed `REPORT_BASE_URL` before creating tokens; changing it requires replacement tokens.

## Publish locally

You need Node 22+, Git, and an Allure reporter configured in your test project.

1. In the **hub checkout**, install the publisher once:

   ```sh
   npm ci --ignore-scripts
   ```

2. In **your test repository**, run tests and publish. Replace the hub path and token:

   ```sh
   # Bash / Git Bash; Maven example
   export ALLURE_TOKEN='ars1.REPLACE_WITH_YOUR_TOKEN'
   mvn clean test
   node /path/to/allure-portal-hub/ci/local.mjs target/allure-results
   ```

   ```powershell
   # PowerShell; Maven wrapper example
   $hub = 'C:\path\to\allure-portal-hub'
   $env:ALLURE_TOKEN = 'ars1.REPLACE_WITH_YOUR_TOKEN'
   .\mvnw.cmd clean test
   node "$hub\ci\local.mjs" target\allure-results
   ```

Use your reporter's configured results path. Common examples:

| Test setup                                   | Results path                                     |
| -------------------------------------------- | ------------------------------------------------ |
| Maven with `allure-junit5` / `allure-testng` | `target/allure-results`                          |
| Gradle with `io.qameta.allure`               | `build/allure-results`                           |
| .NET with `Allure.NUnit` / `Allure.Xunit`    | `bin/<Configuration>/<framework>/allure-results` |
| Python with `allure-pytest`                  | Your `--alluredir` value                         |
| Playwright with `allure-playwright`          | `allure-results`                                 |

Publish even when tests fail. Start each test run with fresh results so old files are not included.
Pass several results directories to combine them into one report.
Local runs share history and retention with CI; use a separate project for experiments.
The [shell wrapper](examples/local-publish.sh) is an optional shortcut.

Repository, branch, and commit come from `origin` and `HEAD`. Override only when needed:

| Variable                              | Purpose                                               |
| ------------------------------------- | ----------------------------------------------------- |
| `GITHUB_REF_NAME`                     | Branch name for a detached HEAD or branch override    |
| `GITHUB_SERVER_URL`                   | Forge web origin when it differs from the remote      |
| `GITHUB_REPOSITORY`                   | Override the repository path, including nested groups |
| `GITEA_PR_NUMBER` + `GITHUB_BASE_REF` | PR number and target branch                           |

Local publishing does not discover PRs or push branches. For Gitea/Forgejo PR comments, also set `ALLURE_COMMENT_TOKEN`.

## Publish from CI

1. Copy an example below into your test repository's CI configuration.
2. Replace the publisher URL and `PINNED_COMMIT`, or the image tag, with a version you can access.
   See [released images](deployment.md#use-released-images) for registry login.
3. Add the project token as a secret and configure your reporter to write `allure-results`.

The examples use Playwright with `allure-playwright` configured and a committed lockfile.
Replace the test command and results path for your framework.
Run publication after either test outcome, keeping test failures visible. Expose secrets only to trusted pipelines.

| Platform                | Example                                  | Publishing token                         |
| ----------------------- | ---------------------------------------- | ---------------------------------------- |
| Gitea / Forgejo Actions | [Workflow](examples/gitea-actions.yaml)  | `ALLURE_TOKEN` secret, passed as `token` |
| GitHub Actions          | [Workflow](examples/github-actions.yaml) | `ALLURE_TOKEN` secret                    |
| GitLab CI               | [Pipeline](examples/gitlab-ci.yaml)      | Masked `ALLURE_TOKEN` CI/CD variable     |
| Woodpecker              | [Pipeline](examples/woodpecker.yaml)     | `allure_token` secret                    |

### Platform setup

- **Gitea / Forgejo:** use the composite action from a pinned commit. Keep the same-repository PR guard.
  For comments, pass a bot token with `read:user` and `write:issue` scopes as `comment-token`.
  Serialize concurrent runs for the same PR to avoid duplicate first comments.
- **GitHub:** add the pinned `allure` CLI to your test project's lockfile and copy
  [ci/allurerc.mjs](../ci/allurerc.mjs) to `allurerc.mjs`. The example publishes with the CLI, then uses
  the official `allure-action` for comments and checks with `GITHUB_TOKEN`.
- **GitLab:** keep the empty image entry point and the test job's result artifacts.
  For merge request notes, set `ALLURE_COMMENT_TOKEN` to a project access token with `api` scope.
  A CI job token is insufficient.
- **Woodpecker:** allow secrets for push and trusted PR events; require approval before exposing them to PRs.
  Remove `ALLURE_COMMENT_TOKEN` and its `from_secret` mapping if comments are unused.
  Missing or event-restricted secrets prevent the container from starting. Comments work on Gitea/Forgejo forges only.

Comments are optional. Omit `comment-token` or `ALLURE_COMMENT_TOKEN` if unused; on GitHub, remove the PR summary step.
Older setups should replace `GITEA_TOKEN` / `ALLURE_GITEA_TOKEN` with `ALLURE_COMMENT_TOKEN`,
`gitea-token` with `comment-token`, and `allure_gitea_token` with `allure_comment_token`.

To build a publisher image from this checkout instead of using a release:

```sh
docker build -f Dockerfile.ci -t YOUR_REGISTRY/allure-portal-hub-ci:YOUR_TAG .
docker push YOUR_REGISTRY/allure-portal-hub-ci:YOUR_TAG
```

Use that image in GitLab or Woodpecker. To run the helper without an image, install its dependencies in the hub
checkout, then run `node /path/to/allure-portal-hub/ci/publish.mjs /path/to/allure-results` from the test workspace.

Gitea, Forgejo, and Woodpecker use a compatibility adapter and show a cosmetic Drone icon in Allure.
Local runs use Git detection unless branch overrides or PR metadata require the adapter.

## Branch links

**View branch ↗** opens the branch on your forge; **Filter reports** shows its reports in the portal.
Links are automatic for github.com, gitea.com, codeberg.org, and gitlab.com.
For other hosts, set **Branch URL template** in project settings. Replace the branch name in a real URL with `{branch}`:

| Forge             | Template                                            |
| ----------------- | --------------------------------------------------- |
| GitHub Enterprise | `https://git.example/team/repo/tree/{branch}`       |
| Gitea / Forgejo   | `https://git.example/team/repo/src/branch/{branch}` |
| GitLab            | `https://git.example/group/repo/-/tree/{branch}`    |
| Query-based URL   | `https://git.example/repo/browse?at={branch}`       |

Branch names are escaped automatically. Without a template, unknown hosts show only the report filter.
PR links use the run's published metadata. Branches must already exist on the forge.

## Monorepos

Create a project and token per subproject; all can use the same repository URL.
Use separate working directories or `ALLURE_OUTPUT` paths for parallel publications: generation cleans its output directory.
Passing several results directories with one token combines them into one report.

## Publisher options

| Variable                    | Default / purpose                                                                   |
| --------------------------- | ----------------------------------------------------------------------------------- |
| `ALLURE_TOKEN`              | Required project publishing token                                                   |
| `ALLURE_COMMENT_TOKEN`      | Optional Gitea, Forgejo, or GitLab comment credential                               |
| `ALLURE_CONFIG`             | Defaults to `ci/allurerc.mjs` in the hub checkout                                   |
| `ALLURE_OUTPUT`             | `allure-report`; **cleaned before generation**                                      |
| `ALLURE_REPORT_NAME`        | `Allure Report`                                                                     |
| `ALLURE_SKIP_WITHOUT_TOKEN` | `true` skips when the helper has no token; cannot bypass missing Woodpecker secrets |

Custom configs must keep `allureService: { accessToken: process.env.ALLURE_TOKEN }` and
`plugins: { awesome: { options: { publish: true } } }`. Use native Allure settings for grouping, quality gates,
and `historyLimit` (default 10). History comes from the server; do not copy Allure 2 history directories.
PR reports use the source branch and compare against the target branch; other branches fall back to main-branch history.

The helper prints the live URL, then updates metadata and writes `summary.md` in the output directory.
A later metadata/comment failure can leave a published report while failing the step. Generation and quality-gate
failures also return a failing exit status. Empty results are allowed; enforce required test artifacts in the test job.

## Portable reports

From the hub checkout, after installing dependencies:

```sh
npx --no-install allure generate /path/to/allure-results --config docs/examples/offline-allurerc.mjs --output allure-offline --clean
```

Share `allure-offline/index.html`. Data and attachments are embedded, so large attachments make a large file.
The upstream plugin includes a Google Analytics loader that may attempt a network request when opened.
