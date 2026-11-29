// Checks what this repository's action.yml publishes on real GitHub Actions, against GitHub's own
// context. .github/workflows/action.yaml runs it around the action step:
//
//   node test/integration/github-action.mjs setup    # project token output and a passed result
//   node test/integration/github-action.mjs verify   # the portal run's branch and CI metadata
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { appendFile, mkdir, readFile, writeFile } from "node:fs/promises";

const portal = "http://localhost:8080";
const env = process.env;

async function json(url, options = {}) {
  const res = await fetch(url, { ...options, signal: AbortSignal.timeout(10000) });
  assert.ok(
    res.ok,
    `${options.method || "GET"} ${url}: HTTP ${res.status} ${await res.clone().text()}`,
  );
  return res.json();
}

if (process.argv[2] === "setup") {
  const login = await fetch(`${portal}/login`, {
    method: "POST",
    headers: { Origin: portal, "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ username: "admin", password: env.ADMIN_PASSWORD }),
    redirect: "manual",
  });
  assert.equal(login.status, 303);
  const cookie = login.headers.get("set-cookie").split(";")[0];
  const { csrf } = await json(`${portal}/api/v1/session`, { headers: { Cookie: cookie } });
  const admin = (body) => ({
    method: "POST",
    headers: {
      Cookie: cookie,
      Origin: portal,
      "X-CSRF-Token": csrf,
      "Content-Type": "application/json",
    },
    body: JSON.stringify(body),
  });
  await json(
    `${portal}/api/v1/admin/projects`,
    admin({ slug: "action", name: "action.yml", defaultBranch: "main", enabled: true }),
  );
  const { token } = await json(
    `${portal}/api/v1/admin/projects/action/tokens`,
    admin({ name: "GitHub Actions" }),
  );
  await appendFile(env.GITHUB_OUTPUT, `token=${token}\n`);
  await mkdir("allure-results", { recursive: true });
  await writeFile(
    "allure-results/github-result.json",
    JSON.stringify({
      uuid: randomUUID(),
      name: "GitHub publication",
      historyId: "github-action",
      fullName: "github.action",
      status: "passed",
      stage: "finished",
      start: Date.now(),
      stop: Date.now() + 10,
    }),
  );
} else {
  const pr = JSON.parse(await readFile(env.GITHUB_EVENT_PATH, "utf8")).pull_request;
  const runs = await json(`${portal}/api/v1/projects/action/reports`);
  console.log(JSON.stringify(runs, null, 2));
  assert.equal(runs.length, 1);
  const [run] = runs;
  assert.equal(run.state, "ready");
  // Pushes and tags publish under the pushed ref's name, PRs under their head branch.
  assert.equal(run.branch, pr ? pr.head.ref : env.GITHUB_REF_NAME);
  const repository = `${env.GITHUB_SERVER_URL}/${env.GITHUB_REPOSITORY}`;
  const expected = {
    commitSha: pr ? pr.head.sha : env.GITHUB_SHA,
    buildUrl: `${repository}/actions/runs/${env.GITHUB_RUN_ID}`,
    prNumber: pr ? String(pr.number) : "",
    prUrl: pr ? `${repository}/pull/${pr.number}` : "",
    targetBranch: pr ? pr.base.ref : "",
  };
  const actual = Object.fromEntries(Object.keys(expected).map((k) => [k, run.metadata[k] || ""]));
  assert.deepEqual(actual, expected);
  assert.match(await readFile("allure-report/summary.md", "utf8"), /\S/);
  console.log("action.yml published the expected GitHub branch and CI metadata.");
}
