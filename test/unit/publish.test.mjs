import assert from "node:assert/strict";
import { test } from "node:test";
import { publish } from "../../ci/publish.mjs";
import { updateComment } from "../../ci/lib/gitea.mjs";
import { ciEnvironment, metadata } from "../../ci/lib/metadata.mjs";

test("Woodpecker PR publishes source branch and compares with target", () => {
  const m = metadata({
    CI_PIPELINE_NUMBER: "42",
    CI_REPO: "team/app",
    CI_REPO_URL: "https://git.example/team/app",
    CI_PIPELINE_URL: "https://ci.example/build/42",
    CI_COMMIT_BRANCH: "main",
    CI_COMMIT_SOURCE_BRANCH: "feature/a",
    CI_COMMIT_TARGET_BRANCH: "main",
    CI_COMMIT_PULL_REQUEST: "12",
  });
  assert.equal(m.branch, "feature/a");
  assert.equal(m.targetBranch, "main");
  assert.equal(m.prUrl, "https://git.example/team/app/pulls/12");
  const env = ciEnvironment({}, m);
  assert.equal(env.DRONE_BRANCH, "feature/a");
  assert.equal(env.DRONE_TARGET_BRANCH, "main");
});
test("Gitea aliases and event payload preserve the PR head commit", () => {
  const m = metadata(
    { GITHUB_REPOSITORY: "team/app", GITHUB_SERVER_URL: "https://git.example", GITHUB_RUN_ID: "7" },
    {
      number: 4,
      pull_request: { head: { ref: "fix/slash", sha: "head-sha" }, base: { ref: "release" } },
    },
  );
  assert.equal(m.branch, "fix/slash");
  assert.equal(m.commitSha, "head-sha");
  assert.equal(m.targetBranch, "release");
  assert.equal(m.buildUrl, "https://git.example/team/app/actions/runs/7");
});
test("ordinary branches do not use a stale PR baseline", () => {
  const m = metadata({
    GITHUB_REPOSITORY: "team/app",
    GITHUB_SERVER_URL: "https://git.example",
    GITHUB_REF_NAME: "feature/a",
    GITHUB_BASE_REF: "wrong",
  });
  assert.equal(m.targetBranch, "");
  assert.equal(m.prNumber, "");
  assert.throws(() => metadata({}), /required/);
});
test("Gitea summary updates the existing marker comment", async () => {
  const calls = [];
  await updateComment({
    repositoryUrl: "https://git.example/team/app",
    repo: "team/app",
    prNumber: "4",
    token: "secret",
    body: "Summary",
    fetcher: async (url, options) => {
      calls.push({ url, ...options });
      return {
        ok: true,
        json: async () =>
          url.endsWith("/user")
            ? { id: 7 }
            : [{ id: 9, user: { id: 7 }, body: "<!-- allure-portal-hub-report-summary -->\nOld" }],
      };
    },
  });
  assert.equal(calls.length, 3);
  assert.equal(calls[2].method, "PATCH");
  assert.equal(calls[2].url, "https://git.example/api/v1/repos/team/app/issues/comments/9");
  assert.match(JSON.parse(calls[2].body).body, /Summary/);
});
test("Gitea comments preserve the installation subpath and ignore somebody else's marker", async () => {
  const calls = [];
  await updateComment({
    repositoryUrl: "https://git.example/gitea/team/app/",
    repo: "team/app",
    prNumber: "4",
    token: "secret",
    body: "Summary",
    fetcher: async (url, options) => {
      calls.push({ url, ...options });
      return {
        ok: true,
        json: async () =>
          url.endsWith("/user")
            ? { id: 7 }
            : [
                {
                  id: 9,
                  user: { id: 8 },
                  body: "<!-- allure-portal-hub-report-summary -->\nOther author",
                },
              ],
      };
    },
  });
  assert.equal(calls[0].url, "https://git.example/gitea/api/v1/user");
  assert.equal(
    calls[1].url,
    "https://git.example/gitea/api/v1/repos/team/app/issues/4/comments?limit=50&page=1",
  );
  assert.equal(calls[2].url, "https://git.example/gitea/api/v1/repos/team/app/issues/4/comments");
  assert.equal(calls[2].method, "POST");
  assert.ok(calls.every((call) => call.signal instanceof AbortSignal));
});
test("Gitea rejects failed identity lookups before changing comments", async () => {
  let calls = 0;
  await assert.rejects(
    updateComment({
      repositoryUrl: "https://git.example/team/app",
      repo: "team/app",
      prNumber: "4",
      token: "secret",
      body: "Summary",
      fetcher: async () => {
        calls++;
        return { ok: false, status: 403 };
      },
    }),
    /identity lookup failed \(HTTP 403\)/,
  );
  assert.equal(calls, 1);
});
test("missing publishing secrets skip only when explicitly requested", async () => {
  await assert.rejects(publish({}, []), /ALLURE_TOKEN is required/);
  assert.equal(await publish({ ALLURE_SKIP_WITHOUT_TOKEN: "true" }, []), 0);
});
