// Runs the documented example pipelines on real local forges and CI runners, then checks what
// reached the hub and the forge. Publishes the committed HEAD, so commit changes under test first.
//
//   node test/platforms/run.mjs [forgejo] [gitea] [woodpecker] [woodpecker-gitlab] [gitlab] [local] [--keep]
//
// With no platform names it runs them all; local publishes with docs/examples/local-publish.sh. GitLab needs about 6 GB of memory and several minutes to
// start. --keep leaves the stack up for inspection; otherwise everything is removed at the end.
import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const args = process.argv.slice(2);
const keep = args.includes("--keep");
const ALL = ["forgejo", "gitea", "woodpecker", "woodpecker-gitlab", "gitlab", "local"];
const selected = args.filter((a) => a !== "--keep");
const platforms = selected.length ? selected : ALL;
for (const name of platforms) if (!ALL.includes(name)) throw new Error(`Unknown platform: ${name}`);

const PIPELINE_TIMEOUT_MS = 10 * 60_000;
const portal = "http://127.0.0.1:18080";
const reports = "http://127.0.0.1:18081";
const publisherImage = "allure-platforms-publisher";
const password = randomUUID();
// Internal hostnames appear in links the hub stores; the driver runs on the host.
const localUrls = {
  "http://forgejo:3000": "http://127.0.0.1:13001",
  "http://gitea:3000": "http://127.0.0.1:13004",
  "http://woodpecker:8000": "http://127.0.0.1:13002",
  "http://gitlab": "http://127.0.0.1:13003",
};
const toLocal = (url) => {
  for (const [internal, local] of Object.entries(localUrls)) {
    if (url === internal || url.startsWith(`${internal}/`))
      return local + url.slice(internal.length);
  }
  return url;
};

const composeEnv = {
  ...process.env,
  COMPOSE_PROJECT_NAME: "allure-platforms",
  ADMIN_PASSWORD: password,
  STORAGE_BOOTSTRAP_TOKEN: randomUUID(),
  STORAGE_SIGNING_SECRET: randomUUID(),
  BASE_URL: portal,
  REPORT_BASE_URL: "http://portal:8081",
  AGENT_SECRET: randomUUID(),
};

function run(command, commandArgs, options = {}) {
  return new Promise((done, fail) => {
    const child = spawn(command, commandArgs, {
      cwd: root,
      env: composeEnv,
      windowsHide: true,
      stdio: ["ignore", "pipe", "pipe"],
      ...options,
    });
    let text = "";
    child.stdout.on("data", (b) => (text += b));
    child.stderr.on("data", (b) => (text += b));
    child.once("error", fail);
    child.once("exit", (code) =>
      code === 0
        ? done(text.trim())
        : fail(new Error(`${command} ${commandArgs.join(" ")}:\n${text.slice(-4000)}`)),
    );
  });
}

const profileArgs = (names) => names.flatMap((p) => ["--profile", p]);
const composeFile = [
  "compose",
  "--project-directory",
  ".",
  "-f",
  "compose.yaml",
  "-f",
  "test/platforms/compose.yaml",
];
const compose = (...a) => run("docker", [...composeFile, ...profileArgs(platforms), ...a]);
// Covers every profile: a previous run may have started platforms this one did not select.
const down = () =>
  run("docker", [...composeFile, ...profileArgs(ALL), "down", "-v", "--remove-orphans"]);
const up = (...services) => compose("up", "-d", "--no-deps", ...services);
const containerOf = (service) => `allure-platforms-${service}-1`;

async function waitFor(label, check, timeoutMs = PIPELINE_TIMEOUT_MS) {
  const deadline = Date.now() + timeoutMs;
  let last;
  while (Date.now() < deadline) {
    try {
      const value = await check();
      if (value) return value;
    } catch (error) {
      last = error;
    }
    await sleep(3000);
  }
  throw new Error(`Timed out waiting for ${label}${last ? `: ${last.message}` : ""}`);
}

async function request(url, { method = "GET", token, scheme = "token", headers, body } = {}) {
  const res = await fetch(url, {
    method,
    headers: {
      ...(token ? { Authorization: `${scheme} ${token}` } : {}),
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...headers,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(60_000),
  });
  const text = await res.text();
  if (!res.ok) throw new Error(`${method} ${url}: HTTP ${res.status} ${text.slice(0, 500)}`);
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

const results = [];
function check(platform, name, passed, detail = "") {
  results.push({ platform, name, passed, detail });
  console.log(`  ${passed ? "PASS" : "FAIL"} ${name}${detail ? ` (${detail})` : ""}`);
}
// Follows redirects by hand: forges redirect to their internal hostname, which the host can't resolve.
async function status(url) {
  for (let hop = 0; hop < 5; hop++) {
    const res = await fetch(toLocal(url), {
      redirect: "manual",
      signal: AbortSignal.timeout(30_000),
    });
    if (res.status < 300 || res.status >= 400) return res.status;
    url = new URL(res.headers.get("location"), url).href;
  }
  throw new Error(`Too many redirects from ${url}`);
}

// ---- Portal -------------------------------------------------------------------------------------

let session;
async function portalLogin() {
  await waitFor("portal", async () => (await fetch(`${portal}/healthz`)).ok, 120_000);
  const login = await fetch(`${portal}/login`, {
    method: "POST",
    headers: { Origin: portal, "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ username: "admin", password }),
    redirect: "manual",
  });
  const cookie = login.headers.get("set-cookie").split(";")[0];
  const { csrf } = await request(`${portal}/api/v1/session`, { headers: { Cookie: cookie } });
  session = { Cookie: cookie, Origin: portal, "X-CSRF-Token": csrf };
}

async function projectToken(slug) {
  const admin = (body) => ({ method: "POST", headers: session, body });
  await request(
    `${portal}/api/v1/admin/projects`,
    admin({ slug, name: slug, defaultBranch: "main", enabled: true }),
  );
  const created = await request(
    `${portal}/api/v1/admin/projects/${slug}/tokens`,
    admin({ name: "local platform test" }),
  );
  return created.token;
}

const projectRuns = (slug) => request(`${portal}/api/v1/projects/${slug}/reports`);

// Shared by every platform: the report must arrive, with metadata a reader can follow.
async function checkReports(platform, slug, { prNumber, prUrl, buildUrlPattern }) {
  const main = await waitFor(`${platform} main report`, async () =>
    (await projectRuns(slug)).find((r) => r.branch === "main" && r.state === "ready"),
  );
  check(platform, "branch push publishes under its branch", Boolean(main));
  const pr = await waitFor(`${platform} PR report`, async () =>
    (await projectRuns(slug)).find(
      (r) => r.metadata?.prNumber === String(prNumber) && r.state === "ready",
    ),
  );
  const m = pr.metadata;
  check(platform, "PR publishes under the source branch", pr.branch === "feature/pr", pr.branch);
  check(platform, "PR records its target branch", m.targetBranch === "main", m.targetBranch);
  check(platform, "PR link has the forge's format", m.prUrl === prUrl, m.prUrl);
  const prStatus = await status(m.prUrl);
  check(platform, "PR link opens", prStatus === 200, `HTTP ${prStatus}`);
  check(platform, "commit is recorded", Boolean(m.commitSha), m.commitSha);
  check(platform, "build link has the expected form", buildUrlPattern.test(m.buildUrl), m.buildUrl);
  const reportStatus = await status(`${reports}/${pr.id}/awesome/index.html`);
  check(platform, "report opens", reportStatus === 200, `HTTP ${reportStatus}`);
  return pr;
}

// ---- Example pipelines --------------------------------------------------------------------------

const example = (name) => readFile(join(root, "docs/examples", name), "utf8");
// A minimal result stands in for the test suite; everything else in the example stays as documented.
const WRITE_RESULT =
  `mkdir -p allure-results && echo '{"uuid":"00000000-0000-4000-8000-000000000001",` +
  `"name":"fixture","fullName":"fixture","status":"passed","start":1,"stop":2}' ` +
  `> allure-results/00000000-0000-4000-8000-000000000001-result.json`;

function replaceOnce(text, pattern, replacement) {
  if (!pattern.test(text)) throw new Error(`Example no longer matches ${pattern}`);
  return text.replace(pattern, () => replacement);
}

// ---- Forgejo and Gitea Actions ------------------------------------------------------------------

const b64 = (s) => Buffer.from(s).toString("base64");

// Forgejo also backs Woodpecker, so one run can ask for its admin twice.
const forgeAdmins = new Map();
function forgeAdmin(forge) {
  if (!forgeAdmins.has(forge.service)) forgeAdmins.set(forge.service, createForgeAdmin(forge));
  return forgeAdmins.get(forge.service);
}

async function createForgeAdmin({ service, bin, local }) {
  await waitFor(`${service} API`, async () => (await fetch(`${local}/api/v1/version`)).ok, 180_000);
  await waitFor(
    `${service} admin user`,
    () =>
      run("docker", [
        "exec",
        "--user",
        "git",
        containerOf(service),
        bin,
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
      ]).then(() => true),
    60_000,
  );
  const basic = b64(`ci-bot:${password}`);
  const newToken = (name, scopes) =>
    request(`${local}/api/v1/users/ci-bot/tokens`, {
      method: "POST",
      token: basic,
      scheme: "Basic",
      body: { name, scopes },
    }).then((t) => t.sha1);
  return { adminToken: await newToken("admin", ["all"]), newToken };
}

function forgeRepo(local, token, repo) {
  const api = `${local}/api/v1/repos/ci-bot/${repo}`;
  const call = (path, method, body) => request(`${api}${path}`, { method, token, body });
  return {
    api,
    create: (autoInit = true) =>
      request(`${local}/api/v1/user/repos`, {
        method: "POST",
        token,
        body: { name: repo, auto_init: autoInit, default_branch: "main" },
      }),
    file: (path, content, branch, newBranch) =>
      call(`/contents/${path}`, "POST", {
        content: b64(content),
        message: `Add ${path}`,
        branch,
        ...(newBranch ? { new_branch: newBranch } : {}),
      }),
    secret: (name, data) => call(`/actions/secrets/${name}`, "PUT", { data }),
    pull: () =>
      call("/pulls", "POST", { head: "feature/pr", base: "main", title: "Local platform test" }),
    comments: (pr) => request(`${api}/issues/${pr}/comments`, { token }),
  };
}

// Publishes this checkout's HEAD where the runner can clone it as an action.
async function pushPublisher(local, token, repo) {
  await repo.create(false);
  const sha = await run("git", ["rev-parse", "HEAD"]);
  await run("git", [
    "push",
    "-q",
    `${local.replace("http://", `http://ci-bot:${token}@`)}/ci-bot/publisher.git`,
    "HEAD:refs/heads/main",
  ]);
  return sha;
}

async function actionsPlatform({
  name,
  service,
  bin,
  runner,
  tokenVar,
  workflowDir,
  generateToken,
}) {
  const internal = `http://${service}:3000`;
  const local = toLocal(internal);
  console.log(`\n${name}: starting…`);
  await up(service);
  const { adminToken, newToken } = await forgeAdmin({ service, bin, local });
  composeEnv[tokenVar] = await run("docker", [
    "exec",
    "--user",
    "git",
    containerOf(service),
    ...generateToken,
  ]);
  await up(runner);

  console.log(`${name}: pushing the publisher and creating runs…`);
  const sha = await pushPublisher(local, adminToken, forgeRepo(local, adminToken, "publisher"));
  // Several runs elsewhere make this instance's run IDs differ from the consumer's run numbers.
  const warmup = forgeRepo(local, adminToken, "warmup");
  await warmup.create();
  const warmupFlow = `on: [push]\njobs:\n  warm:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo warm\n`;
  await warmup.file(`${workflowDir}/warm.yaml`, warmupFlow, "main");
  for (const i of [1, 2, 3]) await warmup.file(`warm${i}.txt`, "warm", "main");

  const slug = service;
  const repo = forgeRepo(local, adminToken, "app");
  await repo.create();
  await repo.secret("ALLURE_TOKEN", await projectToken(slug));
  const commentToken = await newToken("comments", ["read:user", "write:issue"]);
  await repo.secret("ALLURE_COMMENT_TOKEN", commentToken);

  let flow = await example("gitea-actions.yaml");
  flow = replaceOnce(
    flow,
    /uses: https:\/\/git\.example\.com\/infra\/allure-portal-hub@PINNED_COMMIT/,
    `uses: ${internal}/ci-bot/publisher@${sha}`,
  );
  flow = replaceOnce(
    flow,
    /      - run: npm ci\n[\s\S]*?      - run: npx playwright test\n/,
    `      - run: ${WRITE_RESULT}\n      - run: env | grep -E '^(FORGEJO|GITEA|GITHUB)_ACTIONS=' || true\n`,
  );
  await repo.file(`${workflowDir}/ci.yaml`, flow, "main");
  await repo.file("change.txt", "first", "main", "feature/pr");
  const pr = await repo.pull();

  console.log(`${name}: waiting for pipelines…`);
  const report = await checkReports(name, slug, {
    prNumber: pr.number,
    prUrl: `${internal}/ci-bot/app/pulls/${pr.number}`,
    buildUrlPattern: new RegExp(`^${internal}/ci-bot/app/actions/runs/\\d+$`),
  });

  // Issue #10: only one of run ID and run number can resolve here, thanks to the warmup runs.
  const buildStatus = await status(report.metadata.buildUrl);
  check(
    name,
    "build link opens",
    buildStatus === 200,
    `${report.metadata.buildUrl} HTTP ${buildStatus}`,
  );
  // Run pages render client-side, so ask the API which run the link names: Gitea resolves the run
  // ID first, Forgejo only the per-repository number.
  const linkedKey = Number(report.metadata.buildUrl.split("/").pop());
  const { workflow_runs: runs = [] } = await request(`${repo.api}/actions/runs?limit=50`, {
    token: adminToken,
  });
  const linked = runs.find((r) => (name === "gitea" ? r.id : r.index_in_repo) === linkedKey);
  const linkedSha = linked?.head_sha || linked?.commit_sha;
  check(
    name,
    "build link shows this commit's run",
    linkedSha === report.metadata.commitSha,
    linked ? `run commit ${linkedSha}` : `no run ${linkedKey}`,
  );

  const first = await waitFor(`${name} PR comment`, async () => {
    const list = await repo.comments(pr.number);
    return list.length ? list : undefined;
  });
  check(name, "PR comment appears", first.length === 1, `${first.length} comment(s)`);
  const before = (await projectRuns(slug)).length;
  await repo.file("change2.txt", "rerun", "feature/pr");
  await waitFor(`${name} rerun`, async () => {
    const runs = await projectRuns(slug);
    const prRuns = runs.filter(
      (r) => r.metadata?.prNumber === String(pr.number) && r.state === "ready",
    );
    return runs.length > before && prRuns.length > 1;
  });
  const after = await repo.comments(pr.number);
  check(
    name,
    "rerun updates the same comment",
    after.length === 1 && after[0].id === first[0].id,
    `${after.length} comment(s)`,
  );
}

// ---- Woodpecker ---------------------------------------------------------------------------------

// A minimal browser: Woodpecker only issues API tokens after a real OAuth login through the forge.
function browser() {
  const jar = new Map();
  const send = async (url, options = {}) => {
    const target = new URL(toLocal(url));
    const cookies = jar.get(target.host) || new Map();
    const res = await fetch(target, {
      redirect: "manual",
      ...options,
      headers: {
        ...options.headers,
        Cookie: [...cookies].map(([k, v]) => `${k}=${v}`).join("; "),
      },
    });
    for (const line of res.headers.getSetCookie()) {
      const [pair] = line.split(";");
      const at = pair.indexOf("=");
      cookies.set(pair.slice(0, at), pair.slice(at + 1));
    }
    jar.set(target.host, cookies);
    return res;
  };
  const follow = async (url, options) => {
    let current = new URL(url);
    let res = await send(current.href, options);
    for (let hop = 0; hop < 10 && res.status >= 300 && res.status < 400; hop++) {
      current = new URL(res.headers.get("location"), current);
      res = await send(current.href);
    }
    return { res, url: current };
  };
  return { send, follow };
}

const field = (html, name) =>
  new RegExp(`name="${name}"[^>]*value="([^"]*)"`).exec(html)?.[1] ??
  new RegExp(`value="([^"]*)"[^>]*name="${name}"`).exec(html)?.[1];

const form = (values) => ({
  method: "POST",
  headers: { "Content-Type": "application/x-www-form-urlencoded" },
  body: new URLSearchParams(values),
});

async function woodpeckerToken(local, internalWoodpecker) {
  const b = browser();
  const loginPage = await (await b.send(`${local}/user/login`)).text();
  await b.follow(
    `${local}/user/login`,
    form({ _csrf: field(loginPage, "_csrf") ?? "", user_name: "ci-bot", password }),
  );
  let { res, url } = await b.follow(`${internalWoodpecker}/authorize`);
  if (url.pathname.includes("/login/oauth/authorize")) {
    const grant = await res.text();
    ({ res, url } = await b.follow(
      `${local}/login/oauth/grant`,
      form({
        _csrf: field(grant, "_csrf") ?? "",
        client_id: field(grant, "client_id"),
        state: field(grant, "state"),
        scope: field(grant, "scope") ?? "",
        nonce: field(grant, "nonce") ?? "",
        redirect_uri: field(grant, "redirect_uri"),
        granted: "true",
      }),
    ));
  }
  return woodpeckerApiToken(b, internalWoodpecker, url);
}

// The same login through GitLab: Rails forms carry authenticity_token, and the consent page posts
// back the OAuth request's own fields.
async function gitlabWoodpeckerToken(local, internalWoodpecker) {
  const b = browser();
  const signIn = await (await b.send(`${local}/users/sign_in`)).text();
  await b.follow(
    `${local}/users/sign_in`,
    form({
      authenticity_token: field(signIn, "authenticity_token"),
      "user[login]": "root",
      "user[password]": password,
    }),
  );
  let { res, url } = await b.follow(`${internalWoodpecker}/authorize`);
  if (url.pathname === "/oauth/authorize") {
    const consent = await res.text();
    const names = ["authenticity_token", "client_id", "redirect_uri", "state", "response_type"];
    const optional = ["scope", "nonce", "code_challenge", "code_challenge_method"];
    const values = Object.fromEntries(names.map((n) => [n, field(consent, n)]));
    for (const n of optional) if (field(consent, n) !== undefined) values[n] = field(consent, n);
    ({ res, url } = await b.follow(`${local}/oauth/authorize`, form(values)));
  }
  return woodpeckerApiToken(b, internalWoodpecker, url);
}

async function woodpeckerApiToken(b, internalWoodpecker, url) {
  const web = await (await b.send(`${internalWoodpecker}/web-config.js`)).text();
  const csrf = /WOODPECKER_CSRF\s*=\s*"([^"]+)"/.exec(web)?.[1];
  const tokenRes = await b.send(`${internalWoodpecker}/api/user/token`, {
    method: "POST",
    headers: { "X-CSRF-TOKEN": csrf },
  });
  if (!tokenRes.ok) throw new Error(`Woodpecker login failed: HTTP ${tokenRes.status} at ${url}`);
  return (await tokenRes.text()).trim();
}

async function woodpeckerPlatform() {
  const name = "woodpecker";
  const internal = "http://forgejo:3000";
  const local = toLocal(internal);
  const server = toLocal("http://woodpecker:8000");
  console.log(`\n${name}: starting…`);
  await up("forgejo");
  const { adminToken, newToken } = await forgeAdmin({ service: "forgejo", bin: "forgejo", local });
  const app = await request(`${local}/api/v1/user/applications/oauth2`, {
    method: "POST",
    token: adminToken,
    body: {
      name: "woodpecker",
      redirect_uris: ["http://woodpecker:8000/authorize"],
      // Woodpecker signs in with the client secret; a public client would need PKCE.
      confidential_client: true,
    },
  });
  // Explicit, because woodpecker-gitlab may have switched the shared server to GitLab earlier.
  Object.assign(composeEnv, {
    WOODPECKER_FORGEJO: "true",
    WOODPECKER_GITLAB: "false",
    WOODPECKER_FORGE_URL: internal,
    WOODPECKER_ADMIN: "ci-bot",
    WOODPECKER_CLIENT: app.client_id,
    WOODPECKER_SECRET: app.client_secret,
  });
  await up("woodpecker");
  await waitFor(`${name} server`, async () => (await fetch(`${server}/healthz`)).ok, 120_000);
  // A recreated server has a new database, so the agent must re-register rather than keep its old ID.
  await up("--force-recreate", "woodpecker-agent");
  const token = await woodpeckerToken(local, "http://woodpecker:8000");
  const wp = (path, method, body) =>
    request(`${server}/api${path}`, { method, token, scheme: "Bearer", body });

  const repo = forgeRepo(local, adminToken, "wp-app");
  const created = await repo.create();
  const activated = await wp(`/repos?forge_remote_id=${created.id}`, "POST");
  const slug = "woodpecker";
  const secret = (secretName, value) =>
    wp(`/repos/${activated.id}/secrets`, "POST", {
      name: secretName,
      value,
      events: ["push", "pull_request"],
    });
  await secret("allure_token", await projectToken(slug));
  await secret("allure_comment_token", await newToken("wp-comments", ["read:user", "write:issue"]));

  let flow = await example("woodpecker.yaml");
  flow = replaceOnce(
    flow,
    /image: ghcr\.io\/jah118\/allure-portal-hub-ci:v[\d.]+/,
    `image: ${publisherImage}`,
  );
  flow = replaceOnce(
    flow,
    /    commands:\n      - npm ci\n[\s\S]*?      - npx playwright test\n/,
    `    commands:\n      - ${WRITE_RESULT}\n`,
  );
  await repo.file(".woodpecker.yaml", flow, "main");
  await repo.file("change.txt", "first", "main", "feature/pr");
  const pr = await repo.pull();

  console.log(`${name}: waiting for pipelines…`);
  await checkReports(name, slug, {
    prNumber: pr.number,
    prUrl: `${internal}/ci-bot/wp-app/pulls/${pr.number}`,
    buildUrlPattern: new RegExp(`^http://woodpecker:8000/repos/${activated.id}/pipeline/\\d+$`),
  });
  const first = await waitFor(`${name} PR comment`, async () => {
    const list = await repo.comments(pr.number);
    return list.length ? list : undefined;
  });
  check(name, "PR comment appears", first.length === 1, `${first.length} comment(s)`);
  await repo.file("change2.txt", "rerun", "feature/pr");
  await waitFor(`${name} rerun`, async () => {
    const prRuns = (await projectRuns(slug)).filter(
      (r) => r.metadata?.prNumber === String(pr.number) && r.state === "ready",
    );
    return prRuns.length > 1;
  });
  const after = await repo.comments(pr.number);
  check(
    name,
    "rerun updates the same comment",
    after.length === 1 && after[0].id === first[0].id,
    `${after.length} comment(s)`,
  );
}

// Issue #13: the Woodpecker example on a GitLab forge. Comments are not supported there, so the
// publisher must log a skip without failing the pipeline.
async function woodpeckerGitlabPlatform() {
  const name = "woodpecker-gitlab";
  const server = toLocal("http://woodpecker:8000");
  const { local, gl } = await startGitlab(name);
  // Woodpecker's webhook targets a private address, which GitLab refuses by default.
  await gl("/application/settings", "PUT", {
    allow_local_requests_from_web_hooks_and_services: true,
  });
  const app = await gl("/applications", "POST", {
    name: "woodpecker",
    redirect_uri: "http://woodpecker:8000/authorize",
    scopes: "api",
    confidential: true,
  });
  Object.assign(composeEnv, {
    WOODPECKER_FORGEJO: "false",
    WOODPECKER_GITLAB: "true",
    WOODPECKER_FORGE_URL: "http://gitlab",
    WOODPECKER_ADMIN: "root",
    WOODPECKER_CLIENT: app.application_id,
    WOODPECKER_SECRET: app.secret,
  });
  await up("woodpecker");
  await waitFor(`${name} server`, async () => (await fetch(`${server}/healthz`)).ok, 120_000);
  // A recreated server has a new database, so the agent must re-register rather than keep its old ID.
  await up("--force-recreate", "woodpecker-agent");
  const token = await gitlabWoodpeckerToken(local, "http://woodpecker:8000");
  const wp = (path, method, body) =>
    request(`${server}/api${path}`, { method, token, scheme: "Bearer", body });

  const project = await gitlabProject(gl, "wp-group");
  const activated = await wp(`/repos?forge_remote_id=${project.id}`, "POST");
  const slug = "woodpecker-gitlab";
  const secret = (secretName, value) =>
    wp(`/repos/${activated.id}/secrets`, "POST", {
      name: secretName,
      value,
      events: ["push", "pull_request"],
    });
  await secret("allure_token", await projectToken(slug));
  // Set so the publisher reaches its comment step, which must skip on GitLab.
  await secret("allure_comment_token", "unused");

  let flow = await example("woodpecker.yaml");
  flow = replaceOnce(
    flow,
    /image: ghcr\.io\/jah118\/allure-portal-hub-ci:v[\d.]+/,
    `image: ${publisherImage}`,
  );
  flow = replaceOnce(
    flow,
    /    commands:\n      - npm ci\n[\s\S]*?      - npx playwright test\n/,
    `    commands:\n      - printenv CI_FORGE_TYPE\n      - ${WRITE_RESULT}\n`,
  );
  const commit = (path, content, branch, startBranch) =>
    gl(`/projects/${project.id}/repository/commits`, "POST", {
      branch,
      ...(startBranch ? { start_branch: startBranch } : {}),
      commit_message: `Add ${path}`,
      actions: [{ action: "create", file_path: path, content }],
    });
  await commit(".woodpecker.yaml", flow, "main");
  await commit("change.txt", "first", "feature/pr", "main");
  const mr = await gl(`/projects/${project.id}/merge_requests`, "POST", {
    source_branch: "feature/pr",
    target_branch: "main",
    title: "Woodpecker on GitLab",
  });

  console.log(`${name}: waiting for pipelines…`);
  await checkReports(name, slug, {
    prNumber: mr.iid,
    prUrl: `${project.web_url}/-/merge_requests/${mr.iid}`,
    buildUrlPattern: new RegExp(`^http://woodpecker:8000/repos/${activated.id}/pipeline/\\d+$`),
  });
  const pipeline = await waitFor(`${name} pull request pipeline`, async () => {
    const list = await wp(`/repos/${activated.id}/pipelines`);
    const pr = list.find((p) => p.event === "pull_request");
    return pr && !["pending", "running"].includes(pr.status) ? pr : undefined;
  });
  const steps = (await wp(`/repos/${activated.id}/pipelines/${pipeline.number}`)).workflows.flatMap(
    (w) => w.children ?? [],
  );
  const log = async (stepName) => {
    const step = steps.find((x) => x.name === stepName);
    const lines = await wp(`/repos/${activated.id}/logs/${pipeline.number}/${step.id}`);
    return lines.map((l) => Buffer.from(l.data ?? "", "base64").toString("utf8")).join("\n");
  };
  const forgeType = (await log("tests")).split("\n").map((l) => l.trim());
  check(
    name,
    "CI_FORGE_TYPE is gitlab",
    forgeType.includes("gitlab"),
    forgeType.join(" | ").slice(0, 120),
  );
  const publisherLog = await log("allure");
  check(
    name,
    "comment step logs a skip",
    publisherLog.includes("PR comment skipped: not supported on gitlab"),
  );
  check(name, "pipeline does not fail", pipeline.status === "success", pipeline.status);
}

// ---- Local machine ------------------------------------------------------------------------------

// Runs the documented local-publish.sh from a throwaway checkout. It runs in a container because
// project tokens carry the hub's in-network upload URL (http://portal:8081).
async function localPlatform() {
  const name = "local";
  const slug = "local";
  console.log(`\n${name}: publishing from a developer checkout…`);
  const script = [
    "set -eu",
    "apk add --no-cache git >/dev/null",
    "git config --global user.email dev@example.test && git config --global user.name dev",
    "git init -q -b feature/local /work && cd /work",
    "git remote add origin git@git.example.test:team/app.git",
    "git commit -q --allow-empty -m local",
    'echo "SHA=$(git rev-parse HEAD)"',
    WRITE_RESULT,
    "HUB=/opt/allure-portal-hub sh /examples/local-publish.sh",
  ].join("\n");
  const output = await run("docker", [
    "run",
    "--rm",
    // The image doubles as a developer machine here and installs git, so it needs root.
    "--user",
    "0:0",
    "--network",
    "allure-platforms",
    "-e",
    `ALLURE_TOKEN=${await projectToken(slug)}`,
    "-v",
    `${join(root, "docs/examples")}:/examples:ro`,
    "--entrypoint",
    "sh",
    publisherImage,
    "-c",
    script,
  ]);
  const sha = /^SHA=(\w+)$/m.exec(output)?.[1];
  const report = await waitFor(`${name} report`, async () =>
    (await projectRuns(slug)).find((r) => r.state === "ready"),
  );
  check(
    name,
    "publishes under the checked-out branch",
    report.branch === "feature/local",
    report.branch,
  );
  const m = report.metadata;
  check(name, "commit is HEAD", Boolean(sha) && m.commitSha === sha, m.commitSha);
  check(name, "no PR is recorded", !m.prNumber, m.prNumber);
  const reportStatus = await status(`${reports}/${report.id}/awesome/index.html`);
  check(name, "report opens", reportStatus === 200, `HTTP ${reportStatus}`);
}

// ---- GitLab -------------------------------------------------------------------------------------

// Starts GitLab and returns an API client with a root token.
async function startGitlab(name) {
  const local = toLocal("http://gitlab");
  console.log(`\n${name}: starting GitLab, which takes several minutes…`);
  await up("gitlab");
  await waitFor("GitLab", async () => (await fetch(`${local}/-/readiness`)).ok, 15 * 60_000);
  const pat = randomUUID().replaceAll("-", "");
  await run("docker", [
    "exec",
    containerOf("gitlab"),
    "gitlab-rails",
    "runner",
    `t = User.find_by_username('root').personal_access_tokens.create!(name: 'admin', scopes: [:api], expires_at: 7.days.from_now); t.set_token('glpat-${pat}'); t.save!`,
  ]);
  const token = `glpat-${pat}`;
  const headers = { "PRIVATE-TOKEN": token };
  const gl = (path, method = "GET", body) =>
    request(`${local}/api/v4${path}`, { method, headers, body });
  return { local, gl };
}

// A subgroup project: the case the publisher used to reject. Each platform names its own top-level
// group, because a full run starts them on the same GitLab.
async function gitlabProject(gl, groupPath) {
  const group = await gl("/groups", "POST", {
    name: groupPath,
    path: groupPath,
    visibility: "public",
  });
  const sub = await gl("/groups", "POST", {
    name: "sub",
    path: "sub",
    parent_id: group.id,
    visibility: "public",
  });
  return gl("/projects", "POST", {
    name: "app",
    path: "app",
    namespace_id: sub.id,
    visibility: "public",
    initialize_with_readme: true,
    default_branch: "main",
  });
}

async function gitlabPlatform() {
  const name = "gitlab";
  const { local, gl } = await startGitlab(name);
  const runner = await gl("/user/runners", "POST", {
    runner_type: "instance_type",
    run_untagged: true,
  });
  composeEnv.GITLAB_RUNNER_TOKEN = runner.token;
  await up("gitlab-runner");

  const project = await gitlabProject(gl, "group");
  const slug = "gitlab";
  const variable = (key, value) =>
    gl(`/projects/${project.id}/variables`, "POST", { key, value, masked: false });
  await variable("ALLURE_TOKEN", await projectToken(slug));
  const access = await gl(`/projects/${project.id}/access_tokens`, "POST", {
    name: "comments",
    scopes: ["api"],
    access_level: 40,
    expires_at: new Date(Date.now() + 7 * 86_400_000).toISOString().slice(0, 10),
  });
  await variable("ALLURE_COMMENT_TOKEN", access.token);

  let flow = await example("gitlab-ci.yaml");
  flow = replaceOnce(
    flow,
    /name: ghcr\.io\/jah118\/allure-portal-hub-ci:v[\d.]+/,
    `name: ${publisherImage}`,
  );
  flow = replaceOnce(
    flow,
    /  script:\n    - npm ci\n[\s\S]*?    - npx playwright test\n/,
    `  script:\n    - ${WRITE_RESULT}\n`,
  );
  const commit = (path, content, branch, startBranch) =>
    gl(`/projects/${project.id}/repository/commits`, "POST", {
      branch,
      ...(startBranch ? { start_branch: startBranch } : {}),
      commit_message: `Add ${path}`,
      actions: [{ action: "create", file_path: path, content }],
    });
  await commit(".gitlab-ci.yml", flow, "main");
  await commit("change.txt", "first", "feature/pr", "main");
  const mr = await gl(`/projects/${project.id}/merge_requests`, "POST", {
    source_branch: "feature/pr",
    target_branch: "main",
    title: "Local platform test",
  });

  console.log(`${name}: waiting for pipelines…`);
  const web = "http://gitlab/group/sub/app";
  const report = await checkReports(name, slug, {
    prNumber: mr.iid,
    prUrl: `${web}/-/merge_requests/${mr.iid}`,
    buildUrlPattern: new RegExp(`^${web}/-/pipelines/\\d+$`),
  });
  const buildStatus = await status(report.metadata.buildUrl);
  check(
    name,
    "build link opens",
    buildStatus === 200,
    `${report.metadata.buildUrl} HTTP ${buildStatus}`,
  );
  // The portal shows the commit as text, so it must be the commit the linked pipeline ran.
  const pipeline = await gl(
    `/projects/${project.id}/pipelines/${report.metadata.buildUrl.split("/").pop()}`,
  );
  check(
    name,
    "build link shows this commit's pipeline",
    pipeline.sha === report.metadata.commitSha,
    `pipeline commit ${pipeline.sha}`,
  );
  const reportNotes = async () =>
    (await gl(`/projects/${project.id}/merge_requests/${mr.iid}/notes?per_page=100`)).filter((n) =>
      n.body.startsWith("<!-- allure-gitlab-summary"),
    );
  const first = await waitFor(`${name} merge request note`, async () => {
    const notes = await reportNotes();
    return notes.length ? notes : undefined;
  });
  check(name, "merge request note appears", first.length === 1, `${first.length} note(s)`);
  await commit("change2.txt", "rerun", "feature/pr");
  await waitFor(`${name} rerun`, async () => {
    const prRuns = (await projectRuns(slug)).filter(
      (r) => r.metadata?.prNumber === String(mr.iid) && r.state === "ready",
    );
    return prRuns.length > 1;
  });
  const after = await reportNotes();
  check(
    name,
    "rerun updates the same note",
    after.length === 1 && after[0].id === first[0].id,
    `${after.length} note(s)`,
  );

  // A fork's merge request pipeline runs in the fork, without the parent's CI/CD variables.
  const forker = await gl("/users", "POST", {
    username: "forker",
    name: "Forker",
    email: "forker@example.test",
    password,
    skip_confirmation: true,
  });
  const { token: forkerToken } = await gl(`/users/${forker.id}/impersonation_tokens`, "POST", {
    name: "fork",
    scopes: ["api"],
    expires_at: new Date(Date.now() + 7 * 86_400_000).toISOString().slice(0, 10),
  });
  const fgl = (path, method = "GET", body) =>
    request(`${local}/api/v4${path}`, { method, headers: { "PRIVATE-TOKEN": forkerToken }, body });
  const fork = await fgl(`/projects/${project.id}/fork`, "POST", {});
  await waitFor(
    `${name} fork`,
    async () => (await fgl(`/projects/${fork.id}`)).import_status === "finished",
  );
  await fgl(`/projects/${fork.id}/repository/commits`, "POST", {
    branch: "fork-change",
    start_branch: "main",
    commit_message: "Fork change",
    actions: [{ action: "create", file_path: "fork.txt", content: "fork" }],
  });
  const forkMr = await fgl(`/projects/${fork.id}/merge_requests`, "POST", {
    source_branch: "fork-change",
    target_branch: "main",
    target_project_id: project.id,
    title: "Fork platform test",
  });
  const forkJob = await waitFor(`${name} fork merge request pipeline`, async () => {
    const [p] = await fgl(`/projects/${fork.id}/pipelines?source=merge_request_event`);
    if (!p || !["success", "failed"].includes(p.status)) return undefined;
    return (await fgl(`/projects/${fork.id}/pipelines/${p.id}/jobs`)).find(
      (j) => j.name === "allure",
    );
  });
  const trace = await fgl(`/projects/${fork.id}/jobs/${forkJob.id}/trace`);
  check(
    name,
    "fork merge request job stops without the parent's token",
    forkJob.status === "failed" && trace.includes("ALLURE_TOKEN is required"),
    `job ${forkJob.status}`,
  );
  const forkRuns = (await projectRuns(slug)).filter(
    (r) => r.metadata?.prNumber === String(forkMr.iid),
  );
  check(
    name,
    "fork merge request publishes nothing",
    forkRuns.length === 0,
    `${forkRuns.length} run(s)`,
  );
}

// ---- Main ---------------------------------------------------------------------------------------

const RUNNERS = {
  forgejo: () =>
    actionsPlatform({
      name: "forgejo",
      service: "forgejo",
      bin: "forgejo",
      runner: "forgejo-runner",
      tokenVar: "FORGEJO_RUNNER_TOKEN",
      workflowDir: ".forgejo/workflows",
      generateToken: ["forgejo", "forgejo-cli", "actions", "generate-runner-token"],
    }),
  gitea: () =>
    actionsPlatform({
      name: "gitea",
      service: "gitea",
      bin: "gitea",
      runner: "gitea-runner",
      tokenVar: "GITEA_RUNNER_TOKEN",
      workflowDir: ".gitea/workflows",
      generateToken: [
        "gitea",
        "actions",
        "generate-runner-token",
        "--config",
        "/data/gitea/conf/app.ini",
      ],
    }),
  woodpecker: woodpeckerPlatform,
  "woodpecker-gitlab": woodpeckerGitlabPlatform,
  gitlab: gitlabPlatform,
  local: localPlatform,
};

// Job logs usually explain a failure, and the job containers are gone by then.
async function diagnose(platform) {
  const services = {
    forgejo: ["forgejo-runner"],
    gitea: ["gitea-runner"],
    woodpecker: ["woodpecker", "woodpecker-agent"],
    "woodpecker-gitlab": ["woodpecker", "woodpecker-agent"],
    gitlab: ["gitlab-runner"],
    local: ["portal"],
  }[platform];
  console.log(await compose("logs", "--tail", "60", ...services).catch((e) => e.message));
}

let failed = false;
try {
  await down();
  console.log("Building the hub and publisher images…");
  await Promise.all([
    compose("up", "-d", "--build", "--wait", "--wait-timeout", "180", "portal"),
    run("docker", ["build", "-f", "Dockerfile.ci", "-t", publisherImage, "."]),
  ]);
  await portalLogin();
  for (const platform of platforms) {
    try {
      await RUNNERS[platform]();
    } catch (error) {
      failed = true;
      check(platform, "pipeline completed", false, error.message);
      await diagnose(platform);
    }
  }
} finally {
  console.log("\nSummary");
  for (const r of results.filter((x) => !x.passed)) {
    failed = true;
    console.log(`  FAIL ${r.platform}: ${r.name}${r.detail ? ` (${r.detail})` : ""}`);
  }
  console.log(`  ${results.filter((r) => r.passed).length}/${results.length} checks passed`);
  if (keep) {
    console.log(`\nStack kept. Portal ${portal}, user admin, password ${password}`);
    console.log("Forges use ci-bot / root with the same password. Local ports:");
    for (const [internal, url] of Object.entries(localUrls)) console.log(`  ${internal} -> ${url}`);
  } else {
    await down().catch((e) => console.error(e.message));
  }
}
process.exitCode = failed ? 1 : 0;
