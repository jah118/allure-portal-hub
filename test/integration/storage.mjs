import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { spawn } from "node:child_process";
import { cp, mkdir, mkdtemp, readdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";
import { DatabaseSync } from "node:sqlite";
import { createReportContext } from "@allurereport/ci/report-context";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
const local = join(root, ".local");
await mkdir(local, { recursive: true });
const dir = await mkdtemp(join(local, "integration-"));
const children = [];
const logs = [];
const port = () =>
  new Promise((resolve, reject) => {
    const s = createServer();
    s.on("error", reject);
    s.listen(0, "127.0.0.1", () => {
      const n = s.address().port;
      s.close(() => resolve(n));
    });
  });
const [storagePort, portalPort, reportPort] = await Promise.all([port(), port(), port()]);
const storage = `http://127.0.0.1:${storagePort}`;
const portal = `http://127.0.0.1:${portalPort}`;
const reports = `http://127.0.0.1:${reportPort}`;
const bootstrap = randomUUID();
const password = randomUUID();
const env = {
  ...process.env,
  ACCESS_TOKEN: bootstrap,
  SECRET: randomUUID(),
  PUBLIC_URL: reports,
  PORT: String(storagePort),
  HOST: "127.0.0.1",
  DATA_DIR: join(dir, "storage"),
  DATABASE_PATH: join(dir, "storage/reports.sqlite"),
  REPORT_RETENTION_MAX_REPORTS_PER_BRANCH: "100",
};

function start(command, args, options = {}) {
  const child = spawn(command, args, {
    cwd: root,
    windowsHide: true,
    ...options,
    stdio: ["ignore", "pipe", "pipe"],
  });
  children.push(child);
  child.stdout.on("data", (b) => logs.push(b.toString()));
  child.stderr.on("data", (b) => logs.push(b.toString()));
  child.on("error", (e) => logs.push(e.stack));
  return child;
}

async function ready(url) {
  for (let n = 0; n < 150; n++) {
    try {
      const r = await fetch(url, { signal: AbortSignal.timeout(1000) });
      if (r.ok) return;
    } catch {}
    await sleep(100);
  }
  throw new Error(`Service did not start: ${url}`);
}

async function json(url, options = {}) {
  const response = await fetch(url, { ...options, signal: AbortSignal.timeout(10000) });
  assert.ok(
    response.ok,
    `${options.method || "GET"} ${url}: HTTP ${response.status} ${await response.clone().text()}`,
  );
  return response.json();
}

const hubEnv = {
  ...process.env,
  DATA_DIR: join(dir, "portal"),
  STORAGE_URL: storage,
  STORAGE_BOOTSTRAP_TOKEN: bootstrap,
  ADMIN_USER: "admin",
  ADMIN_PASSWORD: password,
  BASE_URL: portal,
  REPORT_BASE_URL: reports,
  LISTEN: `127.0.0.1:${portalPort}`,
  REPORT_LISTEN: `127.0.0.1:${reportPort}`,
};
const binary = join(
  root,
  ".local",
  process.platform === "win32" ? "allure-portal-hub.exe" : "allure-portal-hub",
);
const source = resolve(process.env.STORAGE_SOURCE_DIR || join(local, "report-storage"));
let cookie, csrf, token;
const admin = (method, body) => ({
  method,
  headers: {
    Cookie: cookie,
    Origin: portal,
    "Content-Type": "application/json",
    "X-CSRF-Token": csrf,
  },
  body: body === undefined ? undefined : JSON.stringify(body),
});
const publishing = (body) => ({
  method: "POST",
  headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
  body: JSON.stringify(body),
});

try {
  let storageProcess = start(process.execPath, [join(source, "dist/server.js")], {
    cwd: source,
    env,
  });
  await ready(`${storage}/api/ping`);
  let hub = start(binary, [], { env: hubEnv });
  await ready(`${portal}/healthz`);
  const login = await fetch(`${portal}/login`, {
    method: "POST",
    headers: { Origin: portal, "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ username: "admin", password }),
    redirect: "manual",
  });
  assert.equal(login.status, 303);
  cookie = login.headers.get("set-cookie").split(";")[0];
  csrf = (await json(`${portal}/api/v1/session`, { headers: { Cookie: cookie } })).csrf;
  await json(
    `${portal}/api/v1/admin/projects`,
    admin("POST", {
      slug: "sample",
      name: "Sample services",
      repositoryUrl: "https://git.example/team/app",
      defaultBranch: "main",
      enabled: true,
    }),
  );
  token = (
    await json(
      `${portal}/api/v1/admin/projects/sample/tokens`,
      admin("POST", { name: "Integration CI" }),
    )
  ).token;
  assert.match(token, /^ars1\./);
  const results = join(dir, "results");
  await mkdir(results);
  const fixtures = [
    { name: "Java JUnit authentication", status: "passed", framework: "junit5", language: "java" },
    { name: "C# NUnit checkout", status: "failed", framework: "nunit", language: "csharp" },
    {
      name: "Playwright browser checkout",
      status: "passed",
      framework: "playwright",
      language: "javascript",
    },
  ];
  const now = Date.now();
  for (const [index, f] of fixtures.entries())
    await writeFile(
      join(results, `${index}-result.json`),
      JSON.stringify({
        uuid: randomUUID(),
        historyId: f.framework,
        testCaseId: f.framework,
        fullName: f.name,
        name: f.name,
        status: f.status,
        stage: "finished",
        start: now + index,
        stop: now + index + 20,
        labels: [
          { name: "framework", value: f.framework },
          { name: "language", value: f.language },
        ],
        steps: [{ name: "Exercise application", status: f.status }],
        attachments: [
          { name: "execution log", source: "log-attachment.txt", type: "text/plain" },
          {
            name: "empty log",
            source: "empty-attachment.txt",
            type: "text/plain",
          },
        ],
      }),
    );
  await writeFile(join(results, "log-attachment.txt"), "Representative adapter fixture attachment");
  await writeFile(join(results, "empty-attachment.txt"), "");
  const offline = join(dir, "offline-report");
  const offlineProcess = start(process.execPath, [
    join(root, "node_modules/allure/cli.js"),
    "generate",
    results,
    "--config",
    join(root, "docs/examples/offline-allurerc.mjs"),
    "--output",
    offline,
    "--clean",
  ]);
  assert.equal(
    await new Promise((resolve) => offlineProcess.once("exit", resolve)),
    0,
    logs.slice(-15).join(""),
  );
  const offlineHTML = await readFile(join(offline, "index.html"), "utf8");
  const externalScripts = [...offlineHTML.matchAll(/<script[^>]+src="([^"]+)"/gi)].map(
    (match) => match[1],
  );
  assert.ok(
    externalScripts.every((url) => url.startsWith("https://www.googletagmanager.com/gtag/js?")),
    "report runtime scripts must be embedded; upstream analytics is optional",
  );
  assert.equal(JSON.parse(await readFile(join(offline, "summary.json"), "utf8")).stats.total, 3);
  assert.ok(
    offlineHTML.includes(
      Buffer.from("Representative adapter fixture attachment").toString("base64"),
    ),
    "offline report must embed attachments",
  );

  async function generate(branch, pr = "", target = "") {
    const output = join(dir, "report-" + branch.replaceAll("/", "-"));
    const child = start(process.execPath, [join(root, "ci/publish.mjs"), results], {
      env: {
        ...process.env,
        ALLURE_TOKEN: token,
        ALLURE_OUTPUT: output,
        CI_PIPELINE_NUMBER: "42",
        CI_PIPELINE_URL: "https://ci.example/build/42",
        CI_REPO: "team/app",
        CI_REPO_URL: "https://git.example/team/app",
        CI_COMMIT_BRANCH: target || branch,
        CI_COMMIT_SOURCE_BRANCH: branch,
        CI_COMMIT_TARGET_BRANCH: target,
        CI_COMMIT_PULL_REQUEST: pr,
      },
    });
    const code = await new Promise((resolve) => child.once("exit", resolve));
    assert.equal(code, 0, logs.slice(-15).join(""));
    const summary = (await createReportContext(output)).reports.find((r) => r.published);
    assert.equal(summary.stats.total, 3);
    assert.equal(summary.stats.failed, 1);
    assert.equal(summary.published, true);
    const html = await fetch(summary.remoteHref);
    assert.equal(html.status, 200);
    assert.match(await html.text(), /<!doctype html>/i);
    const files = await readdir(output, { recursive: true });
    let attachment, emptyAttachment;
    for (const file of files.filter(
      (path) => path.endsWith(".txt") && !path.endsWith(".LICENSE.txt"),
    )) {
      const body = await readFile(join(output, file), "utf8");
      if (body === "Representative adapter fixture attachment") attachment = file;
      if (body === "") emptyAttachment = file;
    }
    assert.ok(attachment, "the generated report includes the fixture attachment");
    const attachmentResponse = await fetch(
      new URL(attachment.replaceAll("\\", "/"), summary.remoteHref),
    );
    assert.equal(attachmentResponse.status, 200);
    assert.equal(await attachmentResponse.text(), "Representative adapter fixture attachment");
    assert.ok(emptyAttachment, "the generated report includes the zero-byte attachment");
    const emptyResponse = await fetch(
      new URL(emptyAttachment.replaceAll("\\", "/"), summary.remoteHref),
    );
    assert.equal(emptyResponse.status, 200);
    assert.equal((await emptyResponse.arrayBuffer()).byteLength, 0);
    return summary;
  }

  await generate("main");
  await generate("feature/pr", "12", "main");
  let runs = await json(`${portal}/api/v1/projects/sample/reports`);
  assert.equal(runs.length, 2);
  assert.equal(runs[0].summary.total, 3);
  assert.equal(runs[0].metadata.prNumber, "12");
  const reportId = runs[0].id;
  const history = await json(`${reports}/api/history?repo=wrong&branch=feature/pr`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  assert.ok(history.history.length >= 1, "branch history falls back to main");
  const latest = await fetch(`${portal}/p/sample/latest?branch=feature%2Fpr`, {
    redirect: "manual",
  });
  assert.equal(latest.headers.get("location"), `${reports}/-/view/${reportId}`);
  assert.equal((await fetch(`${reports}/${reportId}/awesome/index.html`)).status, 200);
  const attachmentList = await json(`${portal}/api/v1/projects/sample/reports`);
  assert.equal(attachmentList[0].summary.failed, 1);
  // Exercise retention with tiny native publications instead of rendering 101 full reports.
  const retentionIDs = [];
  for (let i = 0; i < 101; i++) {
    const id = randomUUID();
    retentionIDs.push(id);
    await json(
      `${reports}/api/reports`,
      publishing({
        repo: "ignored",
        branch: "retention",
        reportUuid: id,
        reportName: `Retention ${i}`,
      }),
    );
    await json(`${reports}/api/reports/${id}/files?path=index.html`, {
      method: "PUT",
      headers: { Authorization: `Bearer ${token}`, "Content-Length": "15" },
      body: "<!doctype html>",
    });
    await json(
      `${reports}/api/reports/${id}/complete`,
      publishing({
        historyPoint: {
          uuid: id,
          name: `Retention ${i}`,
          timestamp: Date.now(),
          known: {},
          metrics: {},
          url: `${reports}/${id}`,
        },
      }),
    );
  }
  let retained;
  const nativeCount = () =>
    retained.history.filter((point) => retentionIDs.includes(point.uuid)).length;
  for (let attempt = 0; attempt < 50; attempt++) {
    retained = await json(`${reports}/api/history?branch=retention&limit=200`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    if (nativeCount() === 100) break;
    await sleep(100);
  }
  assert.equal(
    nativeCount(),
    100,
    "count this branch's IDs separately from native main-branch fallback history",
  );
  assert.equal((await fetch(`${reports}/${retentionIDs[0]}`)).status, 404);
  assert.equal((await fetch(`${reports}/${retentionIDs.at(-1)}`)).status, 200);
  hub.kill();
  await new Promise((resolve) => hub.once("exit", resolve));
  hub = start(binary, [], { env: hubEnv });
  await ready(`${portal}/healthz`);
  runs = await json(`${portal}/api/v1/projects/sample/reports?branch=feature%2Fpr`);
  assert.equal(runs.find((r) => r.id === reportId).state, "ready");
  assert.equal((await fetch(`${reports}/${reportId}/awesome/index.html`)).status, 200);
  const credentials = await json(`${portal}/api/v1/admin/projects/sample/tokens`, admin("GET"));
  await json(`${portal}/api/v1/admin/projects/sample/tokens/${credentials[0].id}`, admin("DELETE"));
  assert.equal(
    (await fetch(`${reports}/api/history`, { headers: { Authorization: `Bearer ${token}` } }))
      .status,
    401,
  );
  // Back up both services offline, disturb the portal database, and restore the matching pair.
  hub.kill();
  await new Promise((resolve) => hub.once("exit", resolve));
  storageProcess.kill();
  await new Promise((resolve) => storageProcess.once("exit", resolve));
  await cp(join(dir, "portal"), join(dir, "backup/portal"), { recursive: true });
  await cp(join(dir, "storage"), join(dir, "backup/storage"), { recursive: true });
  const db = new DatabaseSync(join(dir, "portal/portal.sqlite"));
  db.prepare("UPDATE projects SET name='Changed after backup'").run();
  db.close();
  await rename(join(dir, "portal"), join(dir, "discarded-portal"));
  await rename(join(dir, "storage"), join(dir, "discarded-storage"));
  await cp(join(dir, "backup/portal"), join(dir, "portal"), { recursive: true });
  await cp(join(dir, "backup/storage"), join(dir, "storage"), { recursive: true });
  storageProcess = start(process.execPath, [join(source, "dist/server.js")], { cwd: source, env });
  await ready(`${storage}/api/ping`);
  hub = start(binary, [], { env: hubEnv });
  await ready(`${portal}/healthz`);
  const project = await json(`${portal}/api/v1/projects/sample`);
  assert.equal(project.name, "Sample services");
  assert.equal((await fetch(`${reports}/${reportId}/awesome/index.html`)).status, 200);
  assert.equal(
    (await fetch(`${reports}/api/history`, { headers: { Authorization: `Bearer ${token}` } }))
      .status,
    401,
  );
  console.log(
    "Integration passed: real Allure generation and Storage, mixed adapter fixtures, branch history, PR metadata, 100-report retention, restart, revocation, and coordinated backup/restore.",
  );
} catch (error) {
  console.error(logs.slice(-35).join(""));
  throw error;
} finally {
  const alive = children.filter((c) => c.exitCode === null && c.signalCode === null);
  const stopped = alive.map((c) => new Promise((resolve) => c.once("exit", resolve)));
  for (const child of alive) child.kill();
  await Promise.all(stopped);
  if (process.env.KEEP_INTEGRATION === "true") console.log(`Test data retained at ${dir}`);
  else {
    assert.ok(dir.startsWith(local + "/integration-") || dir.startsWith(local + "\\integration-"));
    await rm(dir, { recursive: true, force: true });
  }
}
