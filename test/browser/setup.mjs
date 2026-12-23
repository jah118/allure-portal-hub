// Runs the current hub against a disposable, real Storage container (Docker and Go required).
import { execFile, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { mkdir, mkdtemp, open, readFile, rm } from "node:fs/promises";
import { createServer } from "node:net";
import { join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { promisify } from "node:util";
import { expect, request } from "@playwright/test";

const root = resolve(import.meta.dirname, "../..");
const local = join(root, ".local");
const defaultResults = join(local, "allure-results/browser");
export const allureResults = process.env.ALLURE_RESULTS_DIR || defaultResults;

// Starting may take minutes, because the first run downloads Storage.
const run = (command, args, timeout = 10 * 60_000) =>
  promisify(execFile)(command, args, { cwd: root, windowsHide: true, maxBuffer: 1 << 26, timeout });

async function port() {
  const server = createServer().listen(0, "127.0.0.1");
  await once(server, "listening");
  const value = server.address().port;
  server.close();
  await once(server, "close");
  return value;
}

async function ready(url) {
  for (let n = 0; n < 120; n++) {
    try {
      if ((await fetch(url, { signal: AbortSignal.timeout(1000) })).ok) return;
    } catch {}
    await sleep(250);
  }
  throw new Error(`Not ready: ${url}`);
}

let started;

export default async function setup() {
  started = start();
  await started;
}

// Playwright also runs this after Ctrl+C, when it no longer waits for setup to finish.
export async function teardown() {
  const stop = await started.catch(() => {});
  await stop?.();
}

// Returns a function that stops everything it started.
async function start() {
  // Results from earlier runs would otherwise show up in this run's report.
  if (allureResults === defaultResults) await rm(defaultResults, { recursive: true, force: true });
  await mkdir(join(local, "browser-results"), { recursive: true });
  const dir = await mkdtemp(join(local, "browser-hub-"));
  const container = `allure-browser-${randomUUID()}`;
  let hub;

  async function stop() {
    if (hub?.pid && hub.exitCode === null && hub.signalCode === null) {
      hub.kill();
      await once(hub, "exit");
    }
    try {
      // Removing takes seconds, so a stalled Docker does not block cleanup for long.
      await run("docker", ["rm", "-f", "-v", container], 60_000);
    } finally {
      await rm(dir, { recursive: true, force: true, maxRetries: 10 });
    }
  }

  try {
    const [storagePort, portalPort, reportPort] = await Promise.all([port(), port(), port()]);
    const storage = `http://127.0.0.1:${storagePort}`;
    const portal = `http://127.0.0.1:${portalPort}`;
    const reports = `http://127.0.0.1:${reportPort}`;
    const secret = randomUUID();
    const password = randomUUID();
    const compose = await readFile(join(root, "compose.yaml"), "utf8");
    const image = compose.match(/image: (allure\/allure-report-storage:\S+)/)[1];
    const storageEnv = {
      ACCESS_TOKEN: secret,
      SECRET: randomUUID(),
      PUBLIC_URL: reports,
      HOST: "0.0.0.0",
      PORT: "3000",
      DATA_DIR: "/data",
      DATABASE_PATH: "/data/reports.sqlite",
    };
    const binary = join(dir, process.platform === "win32" ? "hub.exe" : "hub");
    // The pages are embedded in the binary, so always test a fresh build.
    const launched = await Promise.allSettled([
      run("go", ["build", "-o", binary, "./cmd/allure-portal-hub"]),
      run("docker", [
        ...["run", "-d", "--platform", "linux/amd64", "--name", container],
        ...["-p", `127.0.0.1:${storagePort}:3000`],
        ...Object.entries(storageEnv).flatMap(([name, value]) => ["-e", `${name}=${value}`]),
        image,
      ]),
    ]);
    for (const result of launched) if (result.status === "rejected") throw result.reason;
    await ready(`${storage}/api/ping`);

    const logPath = join(local, "browser-results/hub.log");
    const log = await open(logPath, "w");
    hub = spawn(binary, [], {
      windowsHide: true,
      stdio: ["ignore", log.fd, log.fd],
      // Only these settings: a developer's own environment must not change the tested hub.
      env: {
        DATA_DIR: join(dir, "portal"),
        STORAGE_URL: storage,
        STORAGE_BOOTSTRAP_TOKEN: secret,
        ADMIN_USER: "admin",
        ADMIN_PASSWORD: password,
        BASE_URL: portal,
        REPORT_BASE_URL: reports,
        LISTEN: `127.0.0.1:${portalPort}`,
        REPORT_LISTEN: `127.0.0.1:${reportPort}`,
        ANONYMOUS_PROJECTS: "true",
        AUTO_CREATE_PROJECTS: "true",
        // Finish project deletion in seconds instead of a minute.
        RECONCILE_INTERVAL: "2s",
        RECONCILE_TIMEOUT: "1500ms",
        RECONCILE_ITEM_TIMEOUT: "1s",
      },
    });
    await once(hub, "spawn");
    await log.close();
    await ready(`${portal}/healthz`).catch((cause) => {
      throw new Error(`The hub did not start, see ${logPath}`, { cause });
    });

    // One shared administrator session: the hub allows five sign-ins per account a minute.
    const admin = await request.newContext({ baseURL: portal });
    const login = await admin.post("/login", {
      form: { username: "admin", password },
      headers: { Origin: portal },
      maxRedirects: 0,
    });
    expect(login.status()).toBe(303);
    process.env.HUB_ADMIN_SESSION = join(dir, "admin.json");
    await admin.storageState({ path: process.env.HUB_ADMIN_SESSION });
    await admin.dispose();
    process.env.HUB_PORTAL_URL = portal;
    process.env.HUB_REPORTS_URL = reports;
    return stop;
  } catch (error) {
    // Report why setup failed, even if cleaning up fails too.
    await stop().catch((e) => console.error(e.message));
    throw error;
  }
}
