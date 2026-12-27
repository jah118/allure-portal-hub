import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { spawn } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";
import { createReportContext } from "@allurereport/ci/report-context";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
// Set both to smoke published release images instead of building this checkout.
const published = { portal: process.env.PORTAL_IMAGE, publisher: process.env.PUBLISHER_IMAGE };
assert.equal(
  !published.portal,
  !published.publisher,
  "Set both PORTAL_IMAGE and PUBLISHER_IMAGE, or neither",
);
const local = join(root, ".local");
await mkdir(local, { recursive: true });
const dir = await mkdtemp(join(local, "containers-"));
const project = `allure-test-${randomUUID().slice(0, 8)}`;
const portalImage = published.portal || `${project}-portal`;
const image = published.publisher || `${project}-publisher`,
  gitea = `${project}-gitea`;
const giteaImage =
  "gitea/gitea:28.5.0@sha256:619803f3608fee9d3689e7747343f09ca341230a0c32122740802609b097fa3d";
const availablePort = () =>
  new Promise((resolve, reject) => {
    const server = createServer();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const port = server.address().port;
      server.close(() => resolve(port));
    });
  });
const [portalPort, reportPort, giteaPort] = await Promise.all([
  availablePort(),
  availablePort(),
  availablePort(),
]);
const portal = `http://127.0.0.1:${portalPort}`,
  reports = `http://127.0.0.1:${reportPort}`;
const publishingOrigin = "http://portal:8081";
const gitHost = `http://${gitea}:3000`,
  gitLocal = `http://127.0.0.1:${giteaPort}`;
const password = randomUUID();
const compose = [
  "compose",
  "-p",
  project,
  "--env-file",
  join(dir, "compose.env"),
  "-f",
  join(root, "compose.yaml"),
  "-f",
  join(dir, "override.yaml"),
];
const output = [];

async function docker(args) {
  return new Promise((resolve, reject) => {
    const child = spawn("docker", args, {
      cwd: root,
      windowsHide: true,
      stdio: ["ignore", "pipe", "pipe"],
    });
    let text = "";
    child.stdout.on("data", (b) => (text += b));
    child.stderr.on("data", (b) => (text += b));
    child.once("error", reject);
    child.once("exit", (code) => {
      output.push(text);
      if (code !== 0) reject(new Error(`Docker ${args[0]} failed:\n${text.slice(-8000)}`));
      else resolve(text.trim());
    });
  });
}

async function ready(url) {
  for (let i = 0; i < 120; i++) {
    try {
      if ((await fetch(url, { signal: AbortSignal.timeout(1000) })).ok) return;
    } catch {}
    await sleep(500);
  }
  throw new Error(`Not ready: ${url}`);
}

async function json(url, options = {}) {
  const res = await fetch(url, { ...options, signal: AbortSignal.timeout(10000) });
  assert.ok(
    res.ok,
    `${options.method || "GET"} ${url}: HTTP ${res.status} ${await res.clone().text()}`,
  );
  return res.json();
}

let cookie, csrf, token, gitToken;
const admin = (method, body) => ({
  method,
  headers: {
    Cookie: cookie,
    Origin: portal,
    "X-CSRF-Token": csrf,
    "Content-Type": "application/json",
  },
  body: body === undefined ? undefined : JSON.stringify(body),
});
const git = (method, body) => ({
  method,
  headers: { Authorization: `token ${gitToken}`, "Content-Type": "application/json" },
  body: body === undefined ? undefined : JSON.stringify(body),
});
const start = Date.now();
const steps = [];
function step(name) {
  const previous = steps.at(-1);
  if (previous) Object.assign(previous, { status: "passed", stop: Date.now() });
  steps.push({ name, start: Date.now() });
}

step("Start Compose and verify health");
try {
  await writeFile(
    join(dir, "compose.env"),
    `ADMIN_PASSWORD=${password}\nSTORAGE_BOOTSTRAP_TOKEN=${randomUUID()}\nSTORAGE_SIGNING_SECRET=${randomUUID()}\nBASE_URL=${portal}\nREPORT_BASE_URL=${publishingOrigin}\nMETRICS_LISTEN=:9090\n`,
  );
  await writeFile(
    join(dir, "override.yaml"),
    `services:\n  portal:\n    image: ${portalImage}\n    ports: !override\n      - "127.0.0.1:${portalPort}:8080"\n      - "127.0.0.1:${reportPort}:8081"\n`,
  );
  if (published.portal) {
    console.log(`Pulling and starting published images ${portalImage} and ${image}…`);
    await Promise.all([docker([...compose, "pull", "portal"]), docker(["pull", image])]);
    await docker([...compose, "up", "-d", "--no-build", "--wait", "--wait-timeout", "120"]);
  } else {
    console.log("Building and starting the actual Compose services and CI image…");
    await Promise.all([
      docker([...compose, "up", "-d", "--build", "--wait", "--wait-timeout", "120"]),
      docker(["build", "-f", "Dockerfile.ci", "-t", image, "."]),
    ]);
  }
  await ready(`${portal}/healthz`);
  const scrapeMetrics = () =>
    docker([
      ...compose,
      "exec",
      "-T",
      "storage",
      "node",
      "-e",
      "fetch('http://portal:9090/metrics').then(r => r.text()).then(console.log)",
    ]);
  if (!published.portal || process.env.TEST_METRICS === "true") {
    assert.match(await scrapeMetrics(), /allure_hub_http_requests_total\{[^}]*server="portal"/);
    for (const origin of [portal, reports]) {
      assert.equal((await fetch(`${origin}/metrics`, { redirect: "manual" })).status, 404);
    }
  }
  step("Check administrator and developer permissions");
  const login = await fetch(`${portal}/login`, {
    method: "POST",
    headers: { Origin: portal, "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ username: "admin", password }),
    redirect: "manual",
  });
  assert.equal(login.status, 303);
  cookie = login.headers.get("set-cookie").split(";")[0];
  const adminSession = await json(`${portal}/api/v1/session`, { headers: { Cookie: cookie } });
  csrf = adminSession.csrf;
  const developer = await json(
    `${portal}/api/v1/admin/users`,
    admin("POST", {
      username: "developer",
      password,
      role: "developer",
      enabled: true,
    }),
  );
  const devLogin = await fetch(`${portal}/login`, {
    method: "POST",
    headers: { Origin: portal, "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ username: "developer", password }),
    redirect: "manual",
  });
  assert.equal(devLogin.status, 303);
  const devCookie = devLogin.headers.get("set-cookie").split(";")[0],
    devSession = await json(`${portal}/api/v1/session`, { headers: { Cookie: devCookie } });
  const devHeaders = {
    Cookie: devCookie,
    Origin: portal,
    "X-CSRF-Token": devSession.csrf,
    "Content-Type": "application/json",
  };
  const devProject = await json(`${portal}/api/v1/admin/projects`, {
    method: "POST",
    headers: devHeaders,
    body: JSON.stringify({
      slug: "developer-owned",
      name: "Developer project",
      defaultBranch: "main",
      ownerId: adminSession.user.id,
    }),
  });
  assert.equal(
    devProject.ownerId,
    developer.id,
    "developers cannot assign ownership to another user",
  );
  await json(
    `${portal}/api/v1/admin/projects`,
    admin("POST", {
      slug: "containers",
      name: "Container smoke test",
      defaultBranch: "main",
      enabled: true,
    }),
  );
  assert.equal(
    (
      await fetch(`${portal}/api/v1/admin/projects/containers`, {
        method: "PUT",
        headers: devHeaders,
        body: JSON.stringify({ name: "Unauthorized edit" }),
      })
    ).status,
    403,
  );
  assert.equal((await fetch(`${portal}/api/v1/admin/users`, { headers: devHeaders })).status, 403);
  await json(
    `${portal}/api/v1/admin/users/${developer.id}`,
    admin("PUT", {
      username: "developer",
      role: "developer",
      enabled: false,
    }),
  );
  assert.equal(
    (await fetch(`${portal}/api/v1/session`, { headers: { Cookie: devCookie } })).status,
    401,
  );
  token = (
    await json(
      `${portal}/api/v1/admin/projects/containers/tokens`,
      admin("POST", { name: "Real CI container" }),
    )
  ).token;
  step("Set up Gitea and pull request credentials");
  console.log("Starting a disposable Gitea instance…");
  await docker([
    "run",
    "-d",
    "--name",
    gitea,
    "--network",
    `${project}_default`,
    "-p",
    `127.0.0.1:${giteaPort}:3000`,
    "-e",
    "GITEA__database__DB_TYPE=sqlite3",
    "-e",
    "GITEA__security__INSTALL_LOCK=true",
    "-e",
    "GITEA__service__DISABLE_REGISTRATION=true",
    "-e",
    `GITEA__server__ROOT_URL=${gitHost}/`,
    giteaImage,
  ]);
  await ready(`${gitLocal}/api/v1/version`);
  await docker([
    "exec",
    "--user",
    "git",
    gitea,
    "gitea",
    "admin",
    "user",
    "create",
    "--config",
    "/data/gitea/conf/app.ini",
    "--username",
    "ci-bot",
    "--password",
    password,
    "--email",
    "ci@example.test",
    "--admin",
    "--must-change-password=false",
  ]);
  const basic = "Basic " + Buffer.from(`ci-bot:${password}`).toString("base64");
  const created = await json(`${gitLocal}/api/v1/users/ci-bot/tokens`, {
    method: "POST",
    headers: { Authorization: basic, "Content-Type": "application/json" },
    body: JSON.stringify({ name: "ci-comments", scopes: ["all"] }),
  });
  gitToken = created.sha1;
  await json(
    `${gitLocal}/api/v1/user/repos`,
    git("POST", {
      name: "app",
      private: true,
      auto_init: true,
      default_branch: "main",
    }),
  );
  await json(
    `${gitLocal}/api/v1/repos/ci-bot/app/branches`,
    git("POST", {
      new_branch_name: "feature/pr",
      old_branch_name: "main",
    }),
  );
  await json(
    `${gitLocal}/api/v1/repos/ci-bot/app/contents/change.txt`,
    git("POST", {
      branch: "feature/pr",
      content: Buffer.from("test change").toString("base64"),
      message: "Test PR",
    }),
  );
  const pr = await json(
    `${gitLocal}/api/v1/repos/ci-bot/app/pulls`,
    git("POST", {
      head: "feature/pr",
      base: "main",
      title: "CI smoke test",
    }),
  );
  const commentCredential = await json(`${gitLocal}/api/v1/users/ci-bot/tokens`, {
    method: "POST",
    headers: { Authorization: basic, "Content-Type": "application/json" },
    body: JSON.stringify({ name: "limited-ci-comments", scopes: ["read:user", "write:issue"] }),
  });
  gitToken = commentCredential.sha1;
  const workspace = join(dir, "workspace"),
    results = join(workspace, "allure-results");
  await mkdir(results, { recursive: true });
  await writeFile(
    join(results, "fixture-result.json"),
    JSON.stringify({
      uuid: randomUUID(),
      name: "Container publication",
      historyId: "container-fixture",
      fullName: "container.fixture",
      status: "failed",
      stage: "finished",
      start: Date.now(),
      stop: Date.now() + 10,
      attachments: [
        { name: "log", source: "fixture-attachment.txt", type: "text/plain" },
        {
          name: "empty log",
          source: "empty-attachment.txt",
          type: "text/plain",
        },
      ],
    }),
  );
  await writeFile(join(results, "fixture-attachment.txt"), "Container attachment");
  await writeFile(join(results, "empty-attachment.txt"), "");
  const perfStart = Date.now();
  await writeFile(
    join(results, "fixture-perf.json"),
    JSON.stringify([
      { id: "home", key: "page.load", value: 1240, start: perfStart, stop: perfStart + 1240 },
    ]),
  );

  async function publish(provider, branch, prNumber = "") {
    const vars = { ALLURE_TOKEN: token, ALLURE_COMMENT_TOKEN: gitToken };
    if (provider === "woodpecker")
      Object.assign(vars, {
        CI_PIPELINE_NUMBER: "42",
        CI_PIPELINE_URL: `${gitHost}/ci-bot/app/actions/runs/42`,
        CI_REPO: "ci-bot/app",
        CI_REPO_URL: `${gitHost}/ci-bot/app`,
        CI_COMMIT_BRANCH: prNumber ? "main" : branch,
        CI_COMMIT_SOURCE_BRANCH: branch,
        CI_COMMIT_TARGET_BRANCH: prNumber ? "main" : "",
        CI_COMMIT_PULL_REQUEST: prNumber,
      });
    else if (provider === "gitlab")
      Object.assign(vars, {
        // Allure's merge request note needs a real GitLab API; the unit tests cover that call.
        ALLURE_COMMENT_TOKEN: "",
        GITLAB_CI: "true",
        CI_PIPELINE_ID: "44",
        CI_PIPELINE_URL: `${gitHost}/group/sub/app/-/pipelines/44`,
        CI_PROJECT_NAME: "app",
        CI_PROJECT_PATH: "group/sub/app",
        CI_PROJECT_URL: `${gitHost}/group/sub/app`,
        CI_COMMIT_REF_NAME: branch,
        CI_COMMIT_SHA: "gitlab-sha",
        CI_MERGE_REQUEST_IID: prNumber,
        CI_MERGE_REQUEST_SOURCE_BRANCH_NAME: branch,
        CI_MERGE_REQUEST_TARGET_BRANCH_NAME: "main",
      });
    else if (provider === "forgejo") {
      await writeFile(
        join(workspace, "event.json"),
        JSON.stringify({
          number: Number(prNumber),
          pull_request: { head: { ref: branch, sha: "forgejo-sha" }, base: { ref: "main" } },
        }),
      );
      Object.assign(vars, {
        // Forgejo's documented variables: no GITEA_ names, and GITHUB_ACTIONS is set.
        GITHUB_ACTIONS: "true",
        FORGEJO_ACTIONS: "true",
        GITHUB_REPOSITORY: "ci-bot/app",
        GITHUB_SERVER_URL: gitHost,
        GITHUB_RUN_ID: "45",
        GITHUB_RUN_NUMBER: "45",
        GITHUB_HEAD_REF: branch,
        GITHUB_BASE_REF: "main",
        GITHUB_EVENT_PATH: "/workspace/event.json",
      });
    } else
      Object.assign(vars, {
        GITEA_REPOSITORY: "ci-bot/app",
        GITEA_SERVER_URL: gitHost,
        GITEA_RUN_ID: "43",
        GITEA_RUN_NUMBER: "43",
        GITEA_HEAD_REF: branch,
        GITEA_BASE_REF: "main",
        GITEA_PR_NUMBER: prNumber,
      });
    const envFile = join(dir, "publisher.env");
    await writeFile(
      envFile,
      Object.entries(vars)
        .map(([k, v]) => `${k}=${v}`)
        .join("\n"),
    );
    await docker([
      "run",
      "--rm",
      ...(process.platform === "linux"
        ? ["--user", `${process.getuid()}:${process.getgid()}`]
        : []),
      "--network",
      `${project}_default`,
      "--env-file",
      envFile,
      "--mount",
      `type=bind,source=${workspace},target=/workspace`,
      image,
    ]);
    const context = await createReportContext(join(workspace, "allure-report")),
      summary = context.reports.find((r) => r.published);
    assert.ok(summary);
    assert.equal(summary.stats.failed, 1);
    const remote = new URL(summary.remoteHref);
    assert.equal(remote.origin, publishingOrigin);
    const html = await fetch(reports + remote.pathname);
    assert.equal(html.status, 200);
    return remote.pathname.split("/")[1];
  }

  step("Publish reports, compare history and update Gitea comments");
  console.log("Publishing from the CI container with both runner environments…");
  await publish("woodpecker", "main");
  const reportId = await publish("woodpecker", "feature/pr", String(pr.number));
  // Delta and trend need the main report's metric averages back from Storage history.
  const metrics = JSON.parse(
    await readFile(join(workspace, "allure-report/widgets/metrics.json"), "utf8"),
  );
  assert.equal(metrics.current[0].key, "page.load");
  assert.ok(
    metrics.history.some((point) => point.metrics["page.load"] === 1240),
    "performance metric history round-trips through the hub",
  );
  let comments = await json(
    `${gitLocal}/api/v1/repos/ci-bot/app/issues/${pr.number}/comments`,
    git("GET"),
  );
  assert.equal(comments.length, 1);
  const commentId = comments[0].id;
  assert.match(comments[0].body, /<!-- allure-portal-hub-report-summary -->/);
  await publish("gitea", "feature/pr", String(pr.number));
  comments = await json(
    `${gitLocal}/api/v1/repos/ci-bot/app/issues/${pr.number}/comments`,
    git("GET"),
  );
  assert.equal(comments.length, 1);
  assert.equal(comments[0].id, commentId);
  const projectRuns = await json(`${portal}/api/v1/projects/containers/reports`);
  assert.equal(projectRuns.length, 3);
  assert.equal(projectRuns[0].metadata.prNumber, String(pr.number));

  step("Verify Forgejo and GitLab metadata");
  console.log("Publishing with simulated GitLab CI and Forgejo Actions environments…");
  await publish("forgejo", "feature/pr", String(pr.number));
  comments = await json(
    `${gitLocal}/api/v1/repos/ci-bot/app/issues/${pr.number}/comments`,
    git("GET"),
  );
  assert.equal(comments.length, 1, "Forgejo must update the same comment through the Gitea API");
  assert.equal(comments[0].id, commentId);
  const [forgejoRun] = await json(`${portal}/api/v1/projects/containers/reports`);
  assert.equal(forgejoRun.metadata.commitSha, "forgejo-sha");
  assert.equal(forgejoRun.metadata.prUrl, `${gitHost}/ci-bot/app/pulls/${pr.number}`);
  await publish("gitlab", "feature/gitlab", "7");
  const [gitlabRun] = await json(`${portal}/api/v1/projects/containers/reports`);
  assert.equal(gitlabRun.branch, "feature/gitlab");
  assert.equal(gitlabRun.metadata.commitSha, "gitlab-sha");
  assert.equal(gitlabRun.metadata.prNumber, "7");
  assert.equal(gitlabRun.metadata.targetBranch, "main");
  assert.equal(gitlabRun.metadata.prUrl, `${gitHost}/group/sub/app/-/merge_requests/7`);
  assert.equal(gitlabRun.metadata.buildUrl, `${gitHost}/group/sub/app/-/pipelines/44`);

  if (!published.portal) {
    const scrape = await scrapeMetrics();
    assert.match(scrape, /^allure_hub_publications_total 5$/m);
    assert.match(scrape, /^allure_hub_upload_bytes_total\{type="report"\} [1-9]/m);
  }
  step("Restart the portal and revoke the publishing token");
  await docker([...compose, "restart", "portal"]);
  await ready(`${portal}/healthz`);
  assert.equal((await fetch(`${reports}/${reportId}/awesome/index.html`)).status, 200);
  const credentials = await json(`${portal}/api/v1/admin/projects/containers/tokens`, admin("GET"));
  await json(
    `${portal}/api/v1/admin/projects/containers/tokens/${credentials[0].id}`,
    admin("DELETE"),
  );
  assert.equal(
    (await fetch(`${reports}/api/history`, { headers: { Authorization: `Bearer ${token}` } }))
      .status,
    401,
  );
  console.log(
    "Container integration passed: Compose health, admin/developer permissions, disabled sessions, Woodpecker/Gitea and simulated Forgejo/GitLab publication, real Gitea PR comments with scoped credentials, performance metric history, restart and revocation.",
  );
  Object.assign(steps.at(-1), { status: "passed", stop: Date.now() });
} catch (error) {
  const status = error instanceof assert.AssertionError ? "failed" : "broken";
  Object.assign(steps.at(-1), {
    status,
    stop: Date.now(),
    statusDetails: { message: error.name, trace: error.stack },
  });
  await docker(["logs", "--tail", "25", gitea]).catch(() => {});
  console.error(output.slice(-3).join("\n").slice(-10000));
  throw error;
} finally {
  const outputDir = process.env.ALLURE_RESULTS_DIR;
  if (outputDir) {
    const name = "Container integration · " + process.arch;
    const result = {
      name,
      fullName: name,
      start,
      stop: Date.now(),
      status: steps.at(-1).status,
      steps,
    };
    await mkdir(outputDir, { recursive: true });
    await writeFile(join(outputDir, randomUUID() + "-result.json"), JSON.stringify(result));
  }
  await docker(["rm", "-f", "-v", gitea]).catch(() => {});
  await docker([...compose, "down", "-v", "--remove-orphans"]).catch(console.error);
  if (!published.portal) await docker(["image", "rm", image, portalImage]).catch(() => {});
  assert.ok(dir.startsWith(local + "/containers-") || dir.startsWith(local + "\\containers-"));
  await rm(dir, { recursive: true, force: true });
}
