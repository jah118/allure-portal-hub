// Checks the composite action and CLI example on real GitHub Actions against GitHub's own context.
//
//   node test/integration/github-action.mjs setup    # project token output and a passed result
//   node test/integration/github-action.mjs verify   # the published reports' branches and CI metadata
//   node test/integration/github-action.mjs comment  # a summary without disposable report links
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { appendFile, cp, mkdir, readFile, writeFile } from "node:fs/promises";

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
} else if (process.argv[2] === "verify") {
  const { createReportContext } = await import("@allurereport/ci/report-context");
  const pr = JSON.parse(await readFile(env.GITHUB_EVENT_PATH, "utf8")).pull_request;
  const runs = await json(`${portal}/api/v1/projects/action/reports`);
  console.log(JSON.stringify(runs, null, 2));
  const repository = `${env.GITHUB_SERVER_URL}/${env.GITHUB_REPOSITORY}`;
  const expected = {
    commitSha: pr ? pr.head.sha : env.GITHUB_SHA,
    buildUrl: `${repository}/actions/runs/${env.GITHUB_RUN_ID}`,
    prUrl: pr ? `${repository}/pull/${pr.number}` : "",
  };
  const reports = [
    ["allure-report", "github"],
    ["allure-report-cli", "github"],
  ];
  if (env.GITHUB_REF_TYPE === "tag") reports.push(["allure-report-fallback", "drone"]);
  assert.equal(runs.length, reports.length);
  const byId = new Map(runs.map((run) => [run.id, run]));
  for (const [dir, type] of reports) {
    const { reports: generated } = await createReportContext(dir);
    assert.equal(generated.length, 1, dir);
    const [report] = generated;
    assert.ok(report.published && report.remoteHref, `${dir} published a report`);
    const id = new URL(report.remoteHref).pathname.split("/")[1];
    const run = byId.get(id);
    assert.ok(run, `${dir} has its own portal run`);
    byId.delete(id);
    assert.equal(run.state, "ready", dir);
    assert.equal(run.branch, pr ? pr.head.ref : env.GITHUB_REF_NAME, dir);
    // The publisher explicitly records the PR number and target. The CLI summary supplies the URL.
    const publisherPR = pr && dir !== "allure-report-cli";
    const expectedMetadata = {
      ...expected,
      prNumber: publisherPR ? String(pr.number) : "",
      targetBranch: publisherPR ? pr.base.ref : "",
    };
    const actual = Object.fromEntries(
      Object.keys(expectedMetadata).map((key) => [key, run.metadata[key] || ""]),
    );
    assert.deepEqual(actual, expectedMetadata, dir);
    assert.ok(
      (await readFile(`${dir}/index.html`, "utf8")).includes(`"ci":{"type":"${type}"`),
      `${dir} uses the ${type} detector`,
    );
  }
  assert.match(await readFile("allure-report/summary.md", "utf8"), /\S/);
} else if (process.argv[2] === "comment") {
  // setup runs before the composite action installs these dependencies.
  const { createReportContext } = await import("@allurereport/ci/report-context");
  const { renderReportSummaryMarkdown } = await import("@allurereport/ci/report-markdown");
  // The official action reads summary.json, not summary.md. Keep the publication evidence intact.
  const original = await createReportContext("allure-report");
  assert.equal(original.reports.length, 1);
  assert.equal(original.totals.stats.passed, 1);
  await cp("allure-report", "allure-comment", { recursive: true });
  for (const report of (await createReportContext("allure-comment")).reports) {
    const summary = JSON.parse(await readFile(report.summaryFile, "utf8"));
    delete summary.remoteHref;
    delete summary.href;
    await writeFile(report.summaryFile, JSON.stringify(summary));
  }
  const context = await createReportContext("allure-comment");
  assert.deepEqual(context.totals, original.totals);
  const markdown = renderReportSummaryMarkdown(context);
  assert.doesNotMatch(markdown, /localhost|127\.0\.0\.1/);
  await writeFile("allure-comment/summary.md", markdown);
  await appendFile(
    env.GITHUB_STEP_SUMMARY,
    "## GitHub action smoke test\n\nThe report was published to a disposable portal. " +
      "Report links are omitted because that portal is only reachable inside this job.\n\n" +
      markdown,
  );
} else {
  throw new Error("Expected setup, verify, or comment");
}
