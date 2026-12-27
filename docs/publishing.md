# Publish reports

Create a project in the portal, create a token in its settings, and save it as `ALLURE_TOKEN`.
The settings also show how to publish from GitHub, GitLab, Gitea / Forgejo, and Woodpecker, with the step ready to copy.
The token embeds the report origin from `REPORT_BASE_URL`. The publisher must reach that origin.
The dashboard uses `BASE_URL`. In hosted CI, `localhost` is the runner.
Set your deployed `REPORT_BASE_URL` before creating tokens; changing it requires replacement tokens.

## Publish locally

You need Node 24+, Git, and an Allure reporter configured in your test project.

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

The hub's publisher is [ci/publish.mjs](../ci/publish.mjs). It generates and uploads the report,
records CI metadata in the portal, and optionally updates a PR comment. Run it through this repository's
composite action, the `allure-portal-hub-ci` container image, or Node directly. For GitHub, start with the action in project settings.

1. Copy an example below into your test repository's CI configuration.
2. Replace any `VERSION` in it with a [release](https://github.com/jah118/allure-portal-hub/releases).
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

For another CI system, use the [custom CI example](#other-ci-systems) below.

### Platform setup

- **Gitea / Forgejo:** use the composite action from a release. If your runners cannot reach GitHub, mirror this
  repository and use the mirror's address. Keep the same-repository PR guard.
  For comments, pass a bot token with `read:user` and `write:issue` scopes as `comment-token`.
  Serialize concurrent runs for the same PR to avoid duplicate first comments.
- **GitHub:** copy the hub action from project settings for commit, build, PR link, PR number, and target branch
  metadata. It accepts one results directory. To combine several directories, run the Node helper with each path.
  For optional PR comments and checks, the [CLI example](examples/github-actions.yaml) uses the official
  `allure-action` with `GITHUB_TOKEN`. Pin `allure` in your lockfile and copy [ci/allurerc.mjs](../ci/allurerc.mjs)
  to your test project. The CLI records the PR link but omits the PR number and target branch in the portal.
  Both paths skip publishing on fork and Dependabot runs.
- **GitLab:** keep the empty image entry point and the test job's result artifacts.
  GitLab protects new variables by default, so only protected branches can publish. To publish from other branches
  or comment on merge requests, turn off **Protect variable**. Everyone who can push can then read the tokens, and
  so can the pipeline of a fork that you run in the parent project.
  For merge request notes, set `ALLURE_COMMENT_TOKEN` to a project access token with `api` scope.
  A CI job token is insufficient.
- **Woodpecker:** allow secrets for push and trusted PR events; require approval before exposing them to PRs.
  Remove `ALLURE_COMMENT_TOKEN` and its `from_secret` mapping if comments are unused.
  Missing or event-restricted secrets prevent the container from starting. Comments work on Gitea/Forgejo forges only.

Comments are optional. Omit `comment-token` or `ALLURE_COMMENT_TOKEN` if unused; on GitHub, remove the PR summary step.
Older setups should replace `GITEA_TOKEN` / `ALLURE_GITEA_TOKEN` with `ALLURE_COMMENT_TOKEN`,
`gitea-token` with `comment-token`, and `allure_gitea_token` with `allure_comment_token`.

### Use the publisher image or Node helper

To build your own publisher image, run these commands from the hub checkout:

```sh
docker build -f Dockerfile.ci -t YOUR_REGISTRY/allure-portal-hub-ci:YOUR_TAG .
docker push YOUR_REGISTRY/allure-portal-hub-ci:YOUR_TAG
```

Replace the image reference in the GitLab or Woodpecker example with your image.
The image starts `ci/publish.mjs` automatically, uses `/workspace` as its working directory, and accepts
results directories as arguments. GitLab clears this entry point and invokes the helper explicitly.
It runs as the non-root user `10001` and writes `allure-report/` (or `ALLURE_OUTPUT`) into the working directory,
so that directory must be writable by it. Woodpecker and GitLab workspaces are; elsewhere, pass `--user`.

To run without Docker, check out a pinned hub version and install its dependencies there:

```sh
# In the hub checkout
npm ci --ignore-scripts --omit=dev

# In your test repository, after tests have written fresh results
node /path/to/allure-portal-hub/ci/publish.mjs allure-results
```

Use Node 24+ and provide `ALLURE_TOKEN` through your CI secret store. The helper reads the current runner's
environment for the supported platforms above. Use `ci/local.mjs` for a developer checkout; it fills in
repository metadata from Git.

Gitea, Forgejo, and Woodpecker use a compatibility adapter and show a cosmetic Drone icon in Allure.
Local runs use Git detection unless repository/branch overrides, PR metadata, or a username or password in the
`origin` URL require the adapter.

### Other CI systems

For a runner without a platform example, map its metadata to the publisher's existing Woodpecker-compatible
variables. These names are inputs to the helper; a Woodpecker server is not required.
Run the following Bash example from your test repository after generating `allure-results`.
Replace the example values with the current job's values and choose an available, pinned image tag.
`ALLURE_TOKEN` must already be supplied as a CI secret.

```sh
export CI_FORGE_TYPE='gitea' # gitea, forgejo, github, or gitlab
export CI_REPO='team/app'   # Include all subgroups on GitLab
export CI_REPO_URL='https://git.example/team/app'
export CI_COMMIT_BRANCH='main'
export CI_COMMIT_SHA="$(git rev-parse HEAD)"
export CI_PIPELINE_NUMBER='42'
export CI_PIPELINE_URL='https://ci.example/team/app/builds/42'

docker run --rm \
  --user "$(id -u):$(id -g)" \
  -v "$PWD:/workspace" \
  -e ALLURE_TOKEN \
  -e CI_FORGE_TYPE -e CI_REPO -e CI_REPO_URL \
  -e CI_COMMIT_BRANCH -e CI_COMMIT_SHA \
  -e CI_PIPELINE_NUMBER -e CI_PIPELINE_URL \
  ghcr.io/jah118/allure-portal-hub-ci:YOUR_PINNED_TAG allure-results
```

For a pull request, also set and pass `CI_COMMIT_PULL_REQUEST` (the PR number),
`CI_COMMIT_SOURCE_BRANCH` (the branch under test), and `CI_COMMIT_TARGET_BRANCH` (the comparison branch).
On GitLab, use the merge request IID shown in its URL. Clear these variables for ordinary branch builds.
Optional PR comments work for Gitea/Forgejo: supply `ALLURE_COMMENT_TOKEN` as a secret and pass
`-e ALLURE_COMMENT_TOKEN`. GitHub/GitLab comments from a custom runner are not supported by this adapter.

For Node instead of Docker, keep the same exported variables and run the helper command above.
Schedule publishing after failed tests too, and preserve the test command's failure status.
The adapter shows a cosmetic Drone icon in Allure; it does not require a Drone server.

## Open instances

By default every project is created by a signed-in user. Two settings, both off by default, remove that step
on a **trusted network**. Set them in `.env` and apply with `docker compose up -d`.

| Setting                     | What it allows                                                                    |
| --------------------------- | --------------------------------------------------------------------------------- |
| `ANONYMOUS_PROJECTS=true`   | Anyone can create a project from the portal home page and gets one token          |
| `AUTO_CREATE_PROJECTS=true` | A shared token publishes to any project and creates a project for a new repository |

Projects created either way belong to the first administrator. Editing, more or replacement tokens, and deletion
still need an administrator or an assigned owner.

**Anonymous creation.** The token is shown once after the project is created. The whole instance accepts five
new open projects per minute. Anyone who can reach the portal can claim a slug, so do not enable this on the
public internet.

**Shared token.** An administrator creates, replaces, or revokes it under **Administration → Shared CI token**.
Use it as `ALLURE_TOKEN` like a project token. The project slug is the `repo` value the publisher sends, in lower
case with other characters replaced by hyphens, cut to 63 characters. The Allure publisher sends the repository name
without its owner or group, so CI for `team/app` publishes to `app`, created on first use with `main` as its main
branch; a client that sends `team/app` itself gets `team-app`. `ci/local.mjs` sends the checkout folder's name, or
the repository name like CI when `GITHUB_REF_NAME`, `GITHUB_REPOSITORY` or `GITHUB_SERVER_URL` overrides the checkout,
a PR number is set, or the `origin` URL contains a username or password.
The shared token can publish to **every** enabled project, including ones created by hand, so give it only to
pipelines you trust. Repositories with the same name under different owners, or names that differ only in
punctuation, share one project.

**Unclaimed projects.** A project created either way is marked unclaimed: its page says it was created without an
account and that details such as the repository URL may be missing. It publishes normally, including with the
shared token. An administrator claims it with **Adopt** on the Administration page or in its settings, which
makes them the owner; saving the settings also clears the mark.

With both modes on, a visitor can create the project a repository maps to and keep its token, so trusted CI
later publishes next to them. Check the CI credentials when adopting, and revoke any you do not recognise.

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
On Gitea and Forgejo, give each project its own report name, or their PR comments replace each other.
Set `ALLURE_REPORT_NAME` (for the action, under `env` on its step) or `name` in a custom config.
Keep the name the same in every run: a new name adds a new comment.

## Publisher options

| Variable                    | Default / purpose                                                                   |
| --------------------------- | ----------------------------------------------------------------------------------- |
| `ALLURE_TOKEN`              | Required project publishing token                                                   |
| `ALLURE_COMMENT_TOKEN`      | Optional Gitea, Forgejo, or GitLab comment credential                               |
| `ALLURE_CONFIG`             | Defaults to `ci/allurerc.mjs` in the hub checkout                                   |
| `ALLURE_OUTPUT`             | `allure-report`; **cleaned before generation**                                      |
| `ALLURE_REPORT_NAME`        | `Allure Report`; a custom config sets `name` instead                                |
| `ALLURE_SKIP_WITHOUT_TOKEN` | `true` skips when the helper has no token; cannot bypass missing Woodpecker secrets |

Custom configs must keep `allureService: { accessToken: process.env.ALLURE_TOKEN }` and
`plugins: { awesome: { options: { publish: true } } }`. Use native Allure settings for grouping, quality gates,
and `historyLimit` (default 10). History comes from the server, so `historyPath` and `historyBaseUrl` are ignored; do not
copy Allure 2 history directories. `allureService.private` applies only to Allure TestOps and has no effect here.
PR reports use the source branch and compare against the target branch; other branches fall back to main-branch history.

The helper prints the live URL, then updates metadata and writes a linked `summary.md` in the output directory.
Disabling comments leaves these links in place. Review CI logs and artifacts before sharing them.
The hub's [own CI](development.md#test-reports) uses an extra destination check and hides publisher output.
Ordinary projects need only the project token.
A later metadata/comment failure can leave a published report while failing the step. Generation and quality-gate
failures also return a failing exit status. Empty results are allowed; enforce required test artifacts in the test job.

## Performance metrics

Allure 3 [performance metrics](https://allurereport.org/docs/performance-metrics/) work without hub setup.
Put `*-perf.json` or `performance.json` files in the results directory, and the report adds a **Metrics** section.
Delta and trend use the same server history as tests, so PR reports compare against the target branch.
For titles, units, groups, and metric quality gates, add `performance` and `qualityGate` to a custom config.

## Portable reports

Run this from the hub checkout, after installing dependencies. Allure copies the checkout's `origin` URL into the
report, so first check that `git remote get-url origin` shows no password or token.

```sh
npx --no-install allure generate /path/to/allure-results --config docs/examples/offline-allurerc.mjs --output allure-offline --clean
```

Share `allure-offline/index.html`. Data and attachments are embedded, so large attachments make a large file.
The upstream plugin includes a Google Analytics loader that may attempt a network request when opened.
