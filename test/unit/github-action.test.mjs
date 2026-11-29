import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { createReportContext } from "@allurereport/ci/report-context";

test("GitHub smoke comment keeps statistics without advertising the disposable portal", async () => {
  const cwd = await mkdtemp(join(tmpdir(), "allure-action-comment-"));
  const reportDir = join(cwd, "allure-report");
  const summary = {
    name: "Allure Report",
    plugin: "Awesome",
    stats: { passed: 1, total: 1 },
    duration: 10,
    newTests: ["test-1"],
    published: true,
    href: "awesome/index.html",
    remoteHref: "http://localhost:8081/report-id/awesome/index.html",
  };
  try {
    await mkdir(join(reportDir, "awesome"), { recursive: true });
    const original = JSON.stringify(summary);
    await writeFile(join(reportDir, "awesome/summary.json"), original);
    await writeFile(
      join(reportDir, "test-results.json"),
      JSON.stringify({ byId: { "test-1": { status: "passed", duration: 10 } } }),
    );
    const jobSummary = join(cwd, "job-summary.md");
    execFileSync(
      process.execPath,
      [fileURLToPath(new URL("../integration/github-action.mjs", import.meta.url)), "comment"],
      { cwd, env: { ...process.env, GITHUB_STEP_SUMMARY: jobSummary } },
    );
    const context = await createReportContext(join(cwd, "allure-comment"));
    assert.equal(context.totals.stats.passed, 1);
    assert.equal(context.totals.flags.new, 1);
    assert.equal(context.reports[0].href, undefined);
    assert.equal(context.reports[0].remoteHref, undefined);
    assert.equal(await readFile(join(reportDir, "awesome/summary.json"), "utf8"), original);
    assert.doesNotMatch(await readFile(jobSummary, "utf8"), /localhost|127\.0\.0\.1/);
    assert.match(await readFile(jobSummary, "utf8"), /disposable portal/);
  } finally {
    await rm(cwd, { recursive: true, force: true });
  }
});
