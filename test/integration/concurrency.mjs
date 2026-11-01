// Isolated real-Storage exercise: npm run test:concurrency (Docker and Go required).
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { spawn } from "node:child_process";
import { mkdir, mkdtemp, readFile, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../..");
await mkdir(join(root, ".local"), { recursive: true });
const dir = await mkdtemp(join(root, ".local/concurrency-"));
const container = `allure-load-${randomUUID()}`;
const children = new Set();
const logs = [];
function start(command, args, env = process.env) {
  const child = spawn(command, args, { cwd: root, env, windowsHide: true });
  children.add(child);
  let output = "";
  child.stdout.on("data", (b) => (output += b));
  child.stderr.on("data", (b) => (output += b));
  child.done = new Promise((resolve, reject) => {
    child.once("error", reject);
    child.once("exit", (code) => {
      children.delete(child);
      logs.push(output);
      code === 0
        ? resolve(output)
        : reject(new Error(`${command}: ${code}\n${output.slice(-4000)}`));
    });
  });
  // Background services are deliberately stopped during cleanup.
  child.done.catch(() => {});
  return child;
}
const run = (cmd, args, env) => start(cmd, args, env).done;
async function port() {
  const server = createServer();
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const value = server.address().port;
  await new Promise((resolve) => server.close(resolve));
  return value;
}
const [sp, pp, rp] = await Promise.all([port(), port(), port()]);
const storage = `http://127.0.0.1:${sp}`,
  portal = `http://127.0.0.1:${pp}`,
  reports = `http://127.0.0.1:${rp}`;
const secret = randomUUID(),
  password = randomUUID();
async function request(url, options = {}) {
  const res = await fetch(url, { ...options, signal: AbortSignal.timeout(30000) });
  assert.ok(res.ok, `${url}: ${res.status} ${(await res.clone().text()).slice(0, 300)}`);
  return res;
}
const json = async (url, options) => (await request(url, options)).json();
async function ready(url) {
  for (let n = 0; n < 120; n++) {
    try {
      if ((await fetch(url, { signal: AbortSignal.timeout(1000) })).ok) return;
    } catch {}
    await sleep(500);
  }
  throw new Error(`Not ready: ${url}`);
}
async function pool(count, workers, fn) {
  let next = 0;
  const results = await Promise.allSettled(
    Array.from({ length: workers }, async () => {
      while (next < count) {
        const i = next++;
        await fn(i);
      }
    }),
  );
  for (const result of results) if (result.status === "rejected") throw result.reason;
}
const results = {
  workload: {
    projects: 3,
    fullReports: 12,
    publisherConcurrency: 4,
    testsPerReport: 100,
    attachmentBytes: 1048576,
  },
  phases: [],
};
const binary = join(dir, process.platform === "win32" ? "hub.exe" : "hub");
let hub;
try {
  console.log("Building current portal and starting pinned Storage in a disposable container...");
  await run("go", ["build", "-o", binary, "./cmd/allure-portal-hub"]);
  const compose = await readFile(join(root, "compose.yaml"), "utf8");
  const image = compose.match(/image: (allure\/allure-report-storage:\S+)/)[1];
  results.storageImage = image;
  await run("docker", [
    "run",
    "-d",
    "--name",
    container,
    "-p",
    `127.0.0.1:${sp}:3000`,
    "-e",
    `ACCESS_TOKEN=${secret}`,
    "-e",
    `SECRET=${randomUUID()}`,
    "-e",
    `PUBLIC_URL=${reports}`,
    "-e",
    "HOST=0.0.0.0",
    "-e",
    "PORT=3000",
    "-e",
    "DATA_DIR=/data",
    "-e",
    "DATABASE_PATH=/data/reports.sqlite",
    "-e",
    "REPORT_RETENTION_MAX_REPORTS_PER_BRANCH=200",
    image,
  ]);
  await ready(`${storage}/api/ping`);
  await mkdir(join(dir, "portal"));
  hub = start(binary, [], {
    ...process.env,
    DATA_DIR: join(dir, "portal"),
    STORAGE_URL: storage,
    STORAGE_BOOTSTRAP_TOKEN: secret,
    ADMIN_USER: "admin",
    ADMIN_PASSWORD: password,
    BASE_URL: portal,
    REPORT_BASE_URL: reports,
    LISTEN: `127.0.0.1:${pp}`,
    REPORT_LISTEN: `127.0.0.1:${rp}`,
  });
  await ready(`${portal}/healthz`);
  const login = await fetch(`${portal}/login`, {
    method: "POST",
    redirect: "manual",
    headers: { Origin: portal },
    body: new URLSearchParams({ username: "admin", password }),
  });
  assert.equal(login.status, 303);
  const cookie = login.headers.get("set-cookie").split(";")[0];
  const session = await json(`${portal}/api/v1/session`, { headers: { Cookie: cookie } });
  const admin = (body) => ({
    method: "POST",
    headers: {
      Cookie: cookie,
      Origin: portal,
      "X-CSRF-Token": session.csrf,
      "Content-Type": "application/json",
    },
    body: JSON.stringify(body),
  });
  const tokens = [];
  for (let i = 0; i < 3; i++) {
    await json(
      `${portal}/api/v1/admin/projects`,
      admin({ slug: `load-${i}`, name: `Load project ${i}`, defaultBranch: "main", enabled: true }),
    );
    tokens.push(
      (await json(`${portal}/api/v1/admin/projects/load-${i}/tokens`, admin({ name: "Load CI" })))
        .token,
    );
  }
  const fixture = join(dir, "results");
  await mkdir(fixture);
  await writeFile(join(fixture, "log.txt"), "x".repeat(1048576));
  for (let i = 0; i < 100; i++)
    await writeFile(
      join(fixture, `${i}-result.json`),
      JSON.stringify({
        uuid: randomUUID(),
        historyId: `case-${i}`,
        testCaseId: `case-${i}`,
        name: `Concurrent test ${i}`,
        fullName: `load.Concurrent test ${i}`,
        status: "passed",
        stage: "finished",
        start: Date.now(),
        stop: Date.now() + 10,
        attachments: i === 0 ? [{ name: "Large log", source: "log.txt", type: "text/plain" }] : [],
      }),
    );
  const cookies = [];
  for (let i = 0; i < 25; i++) {
    await json(
      `${portal}/api/v1/admin/users`,
      admin({ username: `reader-${i}`, password, role: "developer", enabled: true }),
    );
    const login = await fetch(`${portal}/login`, {
      method: "POST",
      redirect: "manual",
      headers: { Origin: portal },
      body: new URLSearchParams({ username: `reader-${i}`, password }),
    });
    assert.equal(login.status, 303);
    cookies.push(login.headers.get("set-cookie").split(";")[0]);
  }
  results.workload.signedInUsers = cookies.length;
  const readPhase = async (label, clients, count, paths, keepReading = () => false) => {
    const times = [],
      errors = [];
    const begin = performance.now();
    let next = 0;
    const read = async (i) => {
      const t = performance.now();
      try {
        await (
          await request(
            paths[i % paths.length],
            i % 2 || paths[i % paths.length] === `${portal}/admin`
              ? { headers: { Cookie: cookies[i % cookies.length] } }
              : {},
          )
        ).arrayBuffer();
      } catch (e) {
        errors.push(e.message);
      }
      times.push(performance.now() - t);
    };
    await pool(clients, clients, async () => {
      while (next < count || keepReading()) await read(next++);
    });
    count = times.length;
    times.sort((a, b) => a - b);
    const seconds = (performance.now() - begin) / 1000;
    const phase = {
      label,
      clients,
      requests: count,
      errors: errors.length,
      seconds: +seconds.toFixed(2),
      requestsPerSecond: +(count / seconds).toFixed(1),
      p50ms: +times[Math.floor(count * 0.5)].toFixed(1),
      p95ms: +times[Math.floor(count * 0.95)].toFixed(1),
      maxMs: +times.at(-1).toFixed(1),
      samples: errors.slice(0, 3),
    };
    results.phases.push(phase);
    console.log(JSON.stringify(phase));
    assert.equal(errors.length, 0, JSON.stringify(phase));
  };
  console.log(
    "Publishing 12 real Allure reports across 3 projects / 2 branches, with concurrent page readers...",
  );
  const begin = performance.now();
  let publishingActive = true;
  await Promise.all([
    pool(12, 4, async (i) => {
      const output = join(dir, `report-${i}`);
      await run(process.execPath, [join(root, "ci/publish.mjs"), fixture], {
        ...process.env,
        ALLURE_TOKEN: tokens[i % 3],
        ALLURE_OUTPUT: output,
        ALLURE_CONFIG: join(root, "ci/allurerc.mjs"),
        GITEA_TOKEN: "",
        GITEA_EVENT_PATH: "",
        GITHUB_EVENT_PATH: "",
        CI_REPO: `team/load-${i % 3}`,
        CI_REPO_URL: "https://git.example/team/load",
        CI_COMMIT_BRANCH: i % 2 ? "feature/load" : "main",
        CI_COMMIT_SOURCE_BRANCH: i % 2 ? "feature/load" : "main",
        CI_COMMIT_TARGET_BRANCH: "",
        CI_COMMIT_PULL_REQUEST: "",
        CI_PIPELINE_NUMBER: String(i + 1),
        CI_PIPELINE_URL: `https://ci.example/build/${i + 1}`,
      });
    }).finally(() => {
      publishingActive = false;
    }),
    readPhase(
      "pages during publishing",
      25,
      1000,
      [
        portal,
        `${portal}/p/load-0`,
        `${portal}/p/load-1?branch=feature%2Fload`,
        `${portal}/api/v1/projects`,
      ],
      () => publishingActive,
    ),
  ]);
  results.publishSeconds = +((performance.now() - begin) / 1000).toFixed(2);
  const ids = [];
  for (let i = 0; i < 3; i++) {
    const runs = await json(`${portal}/api/v1/projects/load-${i}/reports`);
    assert.equal(runs.length, 4);
    for (const run of runs) {
      assert.equal(run.projectSlug, `load-${i}`);
      assert.equal(run.state, "ready");
      assert.equal(run.summary.total, 100);
      ids.push(run.id);
    }
    for (const branch of ["main", "feature/load"]) {
      const filtered = await json(
        `${portal}/api/v1/projects/load-${i}/reports?branch=${encodeURIComponent(branch)}`,
      );
      assert.equal(filtered.length, 2);
      const latest = await fetch(
        `${portal}/p/load-${i}/latest?branch=${encodeURIComponent(branch)}`,
        { redirect: "manual" },
      );
      assert.equal(latest.headers.get("location"), `${reports}/-/view/${filtered[0].id}`);
    }
  }
  const first = ids[0];
  const viewer = await (await request(`${reports}/-/view/${first}`)).text();
  assert.ok(viewer.includes(`src="/${first}"`));
  assert.ok(viewer.includes("Back to project"));
  assert.equal(
    (
      await fetch(`${reports}/api/reports/${first}/files?path=intrusion.txt`, {
        method: "PUT",
        headers: { Authorization: `Bearer ${tokens[1]}` },
        body: "denied",
      })
    ).status,
    404,
  );
  const search = await (await request(`${portal}/?q=load-1`)).text();
  assert.ok(search.includes("/p/load-1"));
  assert.ok(!search.includes("/p/load-0"));
  const paths = [
    portal,
    `${portal}/p/load-0`,
    `${portal}/p/load-1?branch=feature%2Fload`,
    `${portal}/admin`,
    `${reports}/${first}/awesome/index.html`,
    `${reports}/-/view/${first}`,
    `${portal}/api/v1/projects/load-2/reports`,
  ];
  // /admin requires a session; other endpoints also exercise anonymous readers.
  for (const clients of [25, 50, 100]) await readPhase("mixed browsing", clients, 2000, paths);
  console.log(
    "Creating 120 small native publications with 12 concurrent publishers and 50 page readers...",
  );
  const publishing = (i, body) => ({
    method: "POST",
    headers: { Authorization: `Bearer ${tokens[i]}`, "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const burstStart = performance.now();
  let burstActive = true;
  await Promise.all([
    pool(120, 12, async (i) => {
      const id = randomUUID(),
        project = 0;
      await json(
        `${reports}/api/reports`,
        publishing(project, { reportUuid: id, branch: "burst", reportName: `Burst ${i}` }),
      );
      await json(`${reports}/api/reports/${id}/files?path=index.html`, {
        method: "PUT",
        headers: { Authorization: `Bearer ${tokens[project]}` },
        body: `<!doctype html><title>${id}</title>`,
      });
      await json(
        `${reports}/api/reports/${id}/complete`,
        publishing(project, {
          historyPoint: {
            uuid: id,
            name: `Burst ${i}`,
            timestamp: Date.now(),
            known: {},
            metrics: {},
            url: `${reports}/${id}`,
          },
        }),
      );
    }).finally(() => {
      burstActive = false;
    }),
    readPhase("pages during publication burst", 50, 2000, paths, () => burstActive),
  ]);
  results.burstSeconds = +((performance.now() - burstStart) / 1000).toFixed(2);
  for (let i = 0; i < 3; i++) {
    const runs = await json(`${portal}/api/v1/projects/load-${i}/reports`);
    assert.equal(runs.length, i === 0 ? 100 : 4);
    assert.ok(runs.every((r) => r.state === "ready"));
  }
  const page1 = await json(`${portal}/api/v1/projects/load-0/reports`);
  const page2 = await json(
    `${portal}/api/v1/projects/load-0/reports?before=${page1.at(-1).sequence}`,
  );
  assert.equal(page2.length, 24);
  assert.equal(new Set([...page1, ...page2].map((r) => r.id)).size, 124);
  const historyPage = await (await request(`${portal}/p/load-0`)).text();
  assert.match(historyPage, /Older reports/);
  results.checks = [
    "25 distinct signed-in users mixed with anonymous readers",
    "pagination across 124 reports without gaps or duplicates",
    "3 projects, 2 branches, 12 real CLI reports, 100 tests each",
    "120 native publications, 12 publishers",
    "project isolation",
    "latest redirect and branch filtering",
    "project search",
    "all reports ready",
  ];
  results.portal = portal;
  results.reports = reports;
  await writeFile(join(dir, "results.json"), JSON.stringify(results, null, 2));
  console.log(`PASS. Results: ${join(dir, "results.json")}`);
} finally {
  for (const child of children) child.kill();
  await Promise.allSettled([...children].map((child) => child.done));
  await run("docker", ["rm", "-f", "-v", container]).catch((e) => console.error(e.message));
  await writeFile(join(dir, "process.log"), logs.join("\n"));
}
