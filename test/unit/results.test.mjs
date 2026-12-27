import assert from "node:assert/strict";
import { mkdir, mkdtemp, readdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { assemble, collect, goResults } from "../../ci/results.mjs";

async function workspace(t) {
  const dir = await mkdtemp(join(tmpdir(), "results-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  return dir;
}

test("Go keeps package identity, subtests, durations, failures and skips", () => {
  const results = goResults(
    '<testsuites><testsuite name="pkg"><testcase name="TestA/sub" time="0.05"/><testcase name="TestB"><failure>failed</failure></testcase><testcase name="TestC"><skipped/></testcase></testsuite></testsuites>',
  );
  assert.deepEqual(
    results.map((r) => r.status),
    ["passed", "failed", "skipped"],
  );
  assert.equal(results[0].fullName, "pkg#TestA/sub");
  assert.equal(results[0].stop, 50);
});

test("only explicit safe screenshots and source locations survive collection", async (t) => {
  const dir = await workspace(t);
  const output = join(dir, "out");
  await writeFile(join(dir, "safe.png"), "approved");
  const input = {
    name: "failure",
    status: "failed",
    statusDetails: {
      message: "Error: private",
      trace: "private at /repo/test/browser/behavior.spec.mjs:5:4",
    },
    steps: [{ name: "submit", status: "failed", attachments: [{ source: "private" }] }],
    parameters: [{ value: "private" }],
    attachments: [
      { name: "trace", source: "private.zip" },
      { name: "screenshot", source: "private.png", type: "image/png" },
      { name: "Public slug field", source: "safe.png", type: "image/png" },
    ],
  };
  await writeFile(join(dir, "x-result.json"), JSON.stringify(input));
  await collect("browser", dir, output);
  const files = await readdir(output);
  assert.equal(files.length, 2);
  const text = await readFile(
    join(
      output,
      files.find((f) => f.endsWith(".json")),
    ),
    "utf8",
  );
  assert.doesNotMatch(text, /private/);
  const result = JSON.parse(text);
  assert.equal(result.statusDetails.trace, "test/browser/behavior.spec.mjs:5:4");
  assert.equal(result.attachments.length, 1);
  assert.equal(await readFile(join(output, result.attachments[0].source), "utf8"), "approved");
});

test("partial reruns select only the job attempts that ran and preserve history IDs", async (t) => {
  const dir = await workspace(t);
  const attempts = { go: 1, node: 1, browser: 1, fuzz: 1, amd64: 1, arm64: 2 };
  for (const [suite, attempt] of Object.entries(attempts)) {
    const source = ["go", "node", "browser"].includes(suite)
      ? join(dir, "results-checks-" + attempt, suite)
      : join(dir, "results-" + suite + "-" + attempt);
    await mkdir(source, { recursive: true });
    await writeFile(
      join(source, suite + "-result.json"),
      JSON.stringify({ name: suite, status: "passed", historyId: suite }),
    );
  }
  const env = {
    GITHUB_RUN_ATTEMPT: "2",
    GITHUB_RUN_ID: "42",
    GITHUB_REF_NAME: "8/merge",
    GITHUB_HEAD_REF: "feature",
    GITHUB_BASE_REF: "main",
    GITHUB_SHA: "123456789",
  };
  const output = join(dir, "report");
  const report = await assemble(dir, output, attempts, env);
  assert.deepEqual(report.missing, []);
  assert.equal(report.name, "PR #8 → main · merge 12345678 · run 42 · attempt 2");
  const result = JSON.parse(await readFile(join(output, "go-result.json")));
  assert.equal(result.historyId, "go");
  assert.equal(result.description, "Carried over from attempt 1");
  const retry = await assemble(dir, join(dir, "retry"), attempts, {
    ...env,
    GITHUB_RUN_ATTEMPT: "3",
  });
  assert.equal(retry.name, report.name);
  const retried = JSON.parse(await readFile(join(dir, "retry", "arm64-result.json")));
  assert.equal(retried.description, "Attempt 2");
  assert.equal(
    JSON.parse(await readFile(join(dir, "retry", "go-result.json"))).description,
    "Carried over from attempt 1",
  );
  const missing = await assemble(dir, join(dir, "missing"), { ...attempts, amd64: 2 }, env);
  assert.deepEqual(missing.missing, ["Containers · amd64"]);
  assert.equal(missing.sources.length, 5);
});
