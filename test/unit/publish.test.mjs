import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, readFile, rm, symlink, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { createReportContext } from "@allurereport/ci/report-context";
import { publish, publishedReport, updatePrSummary } from "../../ci/publish.mjs";
import { updateComment } from "../../ci/lib/gitea.mjs";
import {
  allureMetadata,
  ciEnvironment,
  githubTagEnv,
  metadata,
  nativeCi,
} from "../../ci/lib/metadata.mjs";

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
for (const [ref, name, type, refName = name] of [
  ["refs/heads/feature/a", "feature/a", "branch"],
  ["refs/tags/v1.2.3", "v1.2.3", "tag"],
  ["refs/tags/123/merge", "123/merge", "tag"],
  ["refs/tags/v1.2.3", "v1.2.3", "", ""],
]) {
  test(`GitHub Actions keeps native detection for ${ref} (${type || "ref only"})`, () => {
    const env = {
      GITHUB_ACTIONS: "true",
      GITHUB_SERVER_URL: "https://github.com",
      GITHUB_REPOSITORY: "team/app",
      GITHUB_REF: ref,
      GITHUB_REF_NAME: refName,
      GITHUB_REF_TYPE: type,
      GITHUB_RUN_ID: "42",
      GITHUB_SHA: "head-sha",
    };
    const metadataModule = import.meta.resolve("../../ci/lib/metadata.mjs");
    const ci = JSON.parse(
      execFileSync(
        process.execPath,
        [
          "--input-type=module",
          "-e",
          `
    import { detectNativeMetadata, githubTagEnv } from ${JSON.stringify(metadataModule)};
    const { forge, branch, commitSha, prNumber } =
      detectNativeMetadata(process.env, githubTagEnv(process.env));
    console.log(JSON.stringify({ forge, branch, commitSha, prNumber, refName: process.env.GITHUB_REF_NAME,
      headRef: process.env.GITHUB_HEAD_REF }));
  `,
        ],
        {
          env: { PATH: process.env.PATH, ...env },
          encoding: "utf8",
        },
      ),
    );
    assert.deepEqual(ci, {
      forge: "github",
      branch: name,
      commitSha: "head-sha",
      prNumber: "",
      refName,
    });
  });
}
test("GitHub falls back to the adapter when Allure's detector names no branch", () => {
  const env = {
    GITHUB_ACTIONS: "true",
    GITHUB_SERVER_URL: "https://git.example",
    GITHUB_REPOSITORY: "team/app",
    GITHUB_REF_NAME: "v1.2.3",
    GITHUB_RUN_ID: "42",
    GITHUB_RUN_NUMBER: "7",
    GITHUB_SHA: "tag-sha",
  };
  const m = metadata(env);
  assert.equal(m.forge, "github");
  assert.equal(m.buildUrl, "https://git.example/team/app/actions/runs/42");
  assert.equal(m.commitSha, "tag-sha");
  assert.equal(m.prNumber, "");
  const childEnv = ciEnvironment(env, m);
  assert.equal(childEnv.DRONE_BRANCH, "v1.2.3");
  const ciModule = import.meta.resolve("@allurereport/ci");
  const metadataModule = import.meta.resolve("../../ci/lib/metadata.mjs");
  const ci = JSON.parse(
    execFileSync(
      process.execPath,
      [
        "--input-type=module",
        "-e",
        `
    import assert from "node:assert/strict";
    import { detect } from ${JSON.stringify(ciModule)};
    import { ciEnvironment, detectNativeMetadata, githubTagEnv, metadata } from ${JSON.stringify(metadataModule)};
    assert.equal(detectNativeMetadata(process.env, githubTagEnv(process.env)), undefined);
    Object.assign(process.env, ciEnvironment(process.env, metadata(process.env)));
    const ci = detect();
    console.log(JSON.stringify({ type: ci.type, branch: ci.sourceBranch, commit: ci.commitSha,
      buildUrl: ci.pipelineRunUrl, pullRequest: ci.pullRequest }));
  `,
      ],
      { env: { PATH: process.env.PATH, ...env }, encoding: "utf8" },
    ),
  );
  assert.deepEqual(ci, {
    type: "drone",
    branch: "v1.2.3",
    commit: "tag-sha",
    buildUrl: "https://git.example/team/app/actions/runs/42",
  });
});
for (const [kind, ref, mergeRequest] of [
  [
    "merge request",
    "feature/a",
    {
      CI_MERGE_REQUEST_IID: "12",
      CI_MERGE_REQUEST_SOURCE_BRANCH_NAME: "feature/a",
      CI_MERGE_REQUEST_TARGET_BRANCH_NAME: "main",
    },
  ],
  ["tag", "v1.2.3", { CI_COMMIT_TAG: "v1.2.3" }],
]) {
  test(`GitLab shares native metadata with the CLI for a subgroup ${kind}`, () => {
    const env = {
      GITLAB_CI: "true",
      // GitLab also sets this name, which Woodpecker uses too.
      CI_PIPELINE_URL: "https://gitlab.example/group/sub/app/-/pipelines/42",
      CI_PIPELINE_ID: "42",
      CI_PROJECT_PATH: "group/sub/app",
      CI_PROJECT_URL: "https://gitlab.example/group/sub/app",
      CI_COMMIT_REF_NAME: ref,
      CI_COMMIT_SHA: "head-sha",
      ...mergeRequest,
    };
    const metadataModule = import.meta.resolve("../../ci/lib/metadata.mjs");
    const m = JSON.parse(
      execFileSync(
        process.execPath,
        [
          "--input-type=module",
          "-e",
          `
    import assert from "node:assert/strict";
    import { ciEnvironment, detectNativeMetadata, githubTagEnv } from ${JSON.stringify(metadataModule)};
    const overrides = githubTagEnv(process.env);
    const metadata = detectNativeMetadata(process.env, overrides);
    assert.deepEqual(overrides, {});
    assert.deepEqual(ciEnvironment(process.env, metadata), { ...process.env });
    console.log(JSON.stringify(metadata));
  `,
        ],
        { env: { PATH: process.env.PATH, ...env }, encoding: "utf8" },
      ),
    );
    assert.deepEqual(m, {
      repo: "group/sub/app",
      branch: ref,
      targetBranch: mergeRequest.CI_MERGE_REQUEST_TARGET_BRANCH_NAME || "",
      prNumber: mergeRequest.CI_MERGE_REQUEST_IID || "",
      commitSha: "head-sha",
      buildUrl: env.CI_PIPELINE_URL,
      repositoryUrl: env.CI_PROJECT_URL,
      run: "42",
      prUrl: kind === "tag" ? "" : "https://gitlab.example/group/sub/app/-/merge_requests/12",
      forge: "gitlab",
      native: true,
    });
  });
}
for (const [name, forge, server, marker, page] of [
  ["Forgejo", "forgejo", "https://github.example", { FORGEJO_ACTIONS: "true" }, "7"],
  ["Gitea", "gitea", "https://gitlab.example", { GITEA_ACTIONS: "true" }, "42"],
  [
    "Gitea aliases",
    "gitea",
    "https://gitlab.example",
    {
      GITEA_REPOSITORY: "team/app",
      GITEA_SERVER_URL: "https://gitlab.example",
    },
    "42",
  ],
]) {
  test(`${name} uses the adapter for PRs and tags with mirrored GitHub variables`, () => {
    const env = {
      GITHUB_ACTIONS: "true",
      ...marker,
      GITHUB_SERVER_URL: server,
      GITHUB_REPOSITORY: "team/app",
      GITHUB_RUN_ID: "42",
      GITHUB_RUN_NUMBER: "7",
    };
    assert.equal(nativeCi(env), false);
    const m = metadata(
      { ...env, GITHUB_HEAD_REF: "feature/a", GITHUB_BASE_REF: "main" },
      { number: 4 },
    );
    assert.equal(m.forge, forge);
    assert.equal(m.prUrl, `${server}/team/app/pulls/4`);
    assert.equal(m.buildUrl, `${server}/team/app/actions/runs/${page}`);
    assert.equal(ciEnvironment(env, m).DRONE_PULL_REQUEST, "4");
    const tag = {
      ...env,
      GITHUB_REF_TYPE: "tag",
      GITHUB_REF: "refs/tags/123/merge",
      GITHUB_REF_NAME: "123/merge",
    };
    assert.deepEqual(githubTagEnv(tag), {});
    const childEnv = ciEnvironment(tag, metadata(tag));
    assert.equal(childEnv.DRONE_BRANCH, "123/merge");
    assert.equal(childEnv.DRONE_PULL_REQUEST, "");
  });
}
test("native metadata keeps Allure's GitHub PR link", () => {
  const m = allureMetadata({
    type: "github",
    jobRunUrl: "https://github.com/team/app/actions/runs/1",
    pullRequest: { id: "4", url: "https://github.com/team/app/pull/4" },
  });
  assert.equal(m.prUrl, "https://github.com/team/app/pull/4");
  assert.equal(m.prNumber, "4");
  assert.equal(m.buildUrl, "https://github.com/team/app/actions/runs/1");
});
for (const [forge, repo, prUrl] of [
  ["github", "team/app", "https://git.example/team/app/pull/12"],
  ["gitlab", "group/sub/app", "https://git.example/group/sub/app/-/merge_requests/12"],
  ["forgejo", "team/app", "https://git.example/team/app/pulls/12"],
]) {
  test(`Woodpecker on ${forge} builds that forge's PR link`, () => {
    const m = metadata({
      CI_FORGE_TYPE: forge,
      CI_PIPELINE_NUMBER: "42",
      CI_REPO: repo,
      CI_REPO_URL: `https://git.example/${repo}`,
      CI_COMMIT_SOURCE_BRANCH: "feature/a",
      CI_COMMIT_TARGET_BRANCH: "main",
      CI_COMMIT_PULL_REQUEST: "12",
    });
    assert.equal(m.prUrl, prUrl);
    assert.equal(m.forge, forge);
  });
}
test("PR summaries use the Gitea API only where it exists", async () => {
  const fetcher = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (url) => {
    requests.push(String(url));
    return { ok: true, json: async () => (String(url).endsWith("/user") ? { id: 7 } : []) };
  };
  const m = { repositoryUrl: "https://git.example/team/app", repo: "team/app", prNumber: "4" };
  const env = { ALLURE_COMMENT_TOKEN: "secret" };
  try {
    for (const forge of ["github", "gitlab", "bitbucket"]) {
      await updatePrSummary(env, { ...m, forge }, {}, {}, "Summary");
    }
    assert.deepEqual(requests, []);
    for (const forge of ["", "gitea", "forgejo"]) {
      requests.length = 0;
      await updatePrSummary(env, { ...m, forge }, {}, {}, "Summary");
      assert.equal(requests[0], "https://git.example/api/v1/user");
    }
  } finally {
    globalThis.fetch = fetcher;
  }
});
test("GitLab CI posts Allure's merge request note with the published report link", async () => {
  const requests = [];
  const server = createServer((req, res) => {
    let body = "";
    req.on("data", (chunk) => (body += chunk));
    req.on("end", () => {
      requests.push({
        method: req.method,
        url: req.url,
        token: req.headers["private-token"],
        body,
      });
      res.setHeader("Content-Type", "application/json");
      res.setHeader("x-next-page", "");
      res.end(req.method === "GET" ? "[]" : "{}");
    });
  });
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  const gitlabEnv = {
    GITLAB_CI: "true",
    CI_API_V4_URL: `http://127.0.0.1:${server.address().port}/api/v4`,
    CI_PROJECT_ID: "123",
    CI_PROJECT_PATH: "group/sub/app",
    CI_PROJECT_DIR: "/builds/group/sub/app",
    CI_PIPELINE_ID: "42",
    CI_PIPELINE_SOURCE: "merge_request_event",
    CI_JOB_NAME: "allure",
    CI_JOB_ID: "9",
    CI_COMMIT_REF_NAME: "feature/a",
    CI_MERGE_REQUEST_IID: "12",
  };
  const saved = Object.fromEntries(Object.keys(gitlabEnv).map((k) => [k, process.env[k]]));
  Object.assign(process.env, gitlabEnv);
  const href = "http://localhost:8081/report-id/awesome/index.html";
  const output = await mkdtemp(join(tmpdir(), "allure-gitlab-note-"));
  await writeFile(
    join(output, "summary.json"),
    JSON.stringify({
      name: "Allure Report",
      stats: { total: 1, passed: 1 },
      published: true,
      remoteHref: href,
    }),
  );
  try {
    await updatePrSummary(
      { GITLAB_CI: "true", ALLURE_COMMENT_TOKEN: "secret" },
      { forge: "gitlab" },
      await createReportContext(output),
      { href },
      "unused",
    );
  } finally {
    for (const [k, v] of Object.entries(saved)) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
    server.close();
    await rm(output, { recursive: true, force: true });
  }
  assert.deepEqual(
    requests.map((r) => [r.method, r.url.split("?")[0], r.token]),
    [
      ["GET", "/api/v4/projects/123/merge_requests/12/notes", "secret"],
      ["POST", "/api/v4/projects/123/merge_requests/12/notes", "secret"],
    ],
  );
  assert.ok(JSON.parse(requests[1].body).body.includes(href));
});
test("Gitea aliases and event payload preserve the PR head commit", () => {
  const m = metadata(
    {
      GITHUB_REPOSITORY: "team/app",
      GITHUB_SERVER_URL: "https://git.example",
      GITHUB_RUN_ID: "7",
      GITHUB_RUN_NUMBER: "2",
    },
    {
      number: 4,
      pull_request: { head: { ref: "fix/slash", sha: "head-sha" }, base: { ref: "release" } },
    },
  );
  assert.equal(m.branch, "fix/slash");
  assert.equal(m.commitSha, "head-sha");
  assert.equal(m.targetBranch, "release");
  // Gitea run pages look up the run ID first, so a run number can open another run.
  assert.equal(m.buildUrl, "https://git.example/team/app/actions/runs/7");
  const env = ciEnvironment({ GITHUB_ACTIONS: "true", GITEA_ACTIONS: "true" }, m);
  assert.equal(env.DRONE_PULL_REQUEST, "4");
  assert.equal(env.DRONE_SOURCE_BRANCH, "fix/slash");
  assert.equal(env.DRONE_TARGET_BRANCH, "release");
  assert.equal(env.DRONE_COMMIT_SHA, "head-sha");
});
test("local PR publication retains the adapter for target-branch history", () => {
  const env = {
    GITHUB_REPOSITORY: "team/app",
    GITHUB_SERVER_URL: "https://git.example",
    GITHUB_REF_NAME: "feature/local",
    GITEA_PR_NUMBER: "4",
    GITHUB_BASE_REF: "main",
  };
  const childEnv = ciEnvironment(env, metadata(env));
  assert.equal(childEnv.DRONE_SOURCE_BRANCH, "feature/local");
  assert.equal(childEnv.DRONE_TARGET_BRANCH, "main");
  assert.equal(childEnv.DRONE_PULL_REQUEST, "4");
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
test("Gitea comment lookup pages until it finds the marker, then stops", async () => {
  const calls = [];
  const others = (from) =>
    Array.from({ length: 50 }, (_, i) => ({ id: from + i, user: { id: 8 }, body: "other" }));
  await updateComment({
    repositoryUrl: "https://git.example/team/app",
    repo: "team/app",
    prNumber: "4",
    token: "secret",
    body: "Summary",
    fetcher: async (url, options) => {
      calls.push({ url, ...options });
      const page2 = others(100);
      page2[20] = { id: 120, user: { id: 7 }, body: "<!-- allure-portal-hub-report-summary -->" };
      return {
        ok: true,
        json: async () => {
          if (url.endsWith("/user")) return { id: 7 };
          return url.endsWith("page=1") ? others(0) : page2;
        },
      };
    },
  });
  // Both pages are full: page 1 has no match so lookup continues; page 2's match stops it.
  assert.deepEqual(
    calls.map((call) => call.url.split("?")[1] ?? call.method ?? "user"),
    ["user", "limit=50&page=1", "limit=50&page=2", "PATCH"],
  );
  assert.equal(calls[3].url, "https://git.example/api/v1/repos/team/app/issues/comments/120");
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

test("failed generation cannot reuse a previously published report", async () => {
  const output = await mkdtemp(join(tmpdir(), "allure-stale-publication-"));
  const fetcher = globalThis.fetch;
  let metadataRequests = 0;
  globalThis.fetch = async () => {
    metadataRequests++;
    return { ok: true };
  };
  try {
    await writeFile(
      join(output, "summary.json"),
      JSON.stringify({
        name: "Previous run",
        stats: { total: 1, passed: 1 },
        published: true,
        remoteHref: "http://localhost:8081/previous/awesome/index.html",
      }),
    );
    const payload = Buffer.from(JSON.stringify({ url: "http://localhost:8081" })).toString(
      "base64url",
    );
    await assert.rejects(
      publish(
        {
          ...process.env,
          ALLURE_TOKEN: `ars1.${payload}.test`,
          ALLURE_OUTPUT: output,
          ALLURE_CONFIG: join(output, "missing-config.mjs"),
          GITHUB_SERVER_URL: "https://git.example",
          GITHUB_REPOSITORY: "team/app",
          GITHUB_REF_NAME: "main",
        },
        [join(output, "missing-results")],
      ),
      /No published Allure report was confirmed/,
    );
    assert.equal(metadataRequests, 0, "an old report must not receive this run's metadata");
  } finally {
    globalThis.fetch = fetcher;
    await rm(output, { recursive: true, force: true });
  }
});

// act-based runners (Forgejo, Gitea) start the action through the /var/run -> /run symlink.
test("the publisher and local entry points run when started through a symlink", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "allure-symlink-"));
  const link = join(dir, "ci");
  try {
    try {
      await symlink(fileURLToPath(new URL("../../ci", import.meta.url)), link, "junction");
    } catch (error) {
      return t.skip(`cannot create a symlink here: ${error.code}`);
    }
    for (const script of ["publish.mjs", "local.mjs"]) {
      const output = execFileSync(process.execPath, [join(link, script)], {
        encoding: "utf8",
        env: { ...process.env, ALLURE_TOKEN: "", ALLURE_SKIP_WITHOUT_TOKEN: "true" },
      });
      assert.match(output, /Allure publication skipped/, script);
    }
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("allure and @allurereport/ci stay on the same exact version", async () => {
  // The publisher reads report context with @allurereport/ci from reports allure generated.
  const { dependencies } = JSON.parse(
    await readFile(new URL("../../package.json", import.meta.url), "utf8"),
  );
  assert.match(dependencies.allure, /^\d+\.\d+\.\d+$/);
  assert.equal(dependencies["@allurereport/ci"], dependencies.allure);
});

// publishedReport decides where this run's metadata, and the project token with it, is sent.
test("published reports must come from this run and the token's own Storage origin", () => {
  const token = (url, prefix = "ars1") =>
    `${prefix}.${Buffer.from(JSON.stringify({ url })).toString("base64url")}.signature`;
  const ctx = (...reports) => ({ reports });
  const report = (remoteHref, published = true) => ({ published, remoteHref });
  const good = token("https://reports.example");

  assert.deepEqual(
    publishedReport(
      ctx(report("https://reports.example/run-1/awesome/index.html")),
      good,
      new Set(),
    ),
    {
      href: "https://reports.example/run-1/awesome/index.html",
      origin: "https://reports.example",
      id: "run-1",
    },
  );
  // The previous run's summary and unpublished reports are not this run's publication.
  const old = "https://reports.example/old/awesome/index.html";
  assert.equal(
    publishedReport(
      ctx(
        report(old),
        report("https://reports.example/draft", false),
        report("https://reports.example/new/"),
      ),
      good,
      new Set([old]),
    ).id,
    "new",
  );

  for (const [name, context, tok, message] of [
    ["only the previous report", ctx(report(old)), good, /No published Allure report/],
    [
      "unpublished",
      ctx(report("https://reports.example/x/", false)),
      good,
      /No published Allure report/,
    ],
    ["no remote link", ctx({ published: true }), good, /No published Allure report/],
    ["extra token segment", ctx(report(old)), `${good}.extra`, /Storage token is required/],
    [
      "wrong token prefix",
      ctx(report(old)),
      token("https://reports.example", "ars2"),
      /Storage token is required/,
    ],
    [
      "non-HTTP origin",
      ctx(report(old)),
      token("ftp://reports.example"),
      /Invalid Storage token origin/,
    ],
    [
      "origin with a username",
      ctx(report(old)),
      token("https://u@reports.example"),
      /Invalid Storage token origin/,
    ],
    [
      "origin with a password",
      ctx(report(old)),
      token("https://:p@reports.example"),
      /Invalid Storage token origin/,
    ],
    [
      "origin with a path",
      ctx(report(old)),
      token("https://reports.example/base"),
      /Invalid Storage token origin/,
    ],
    [
      "other host",
      ctx(report("https://evil.example/run/")),
      good,
      /does not match the project token/,
    ],
    [
      "other scheme",
      ctx(report("http://reports.example/run/")),
      good,
      /does not match the project token/,
    ],
    [
      "other port",
      ctx(report("https://reports.example:8443/run/")),
      good,
      /does not match the project token/,
    ],
    [
      "empty report ID",
      ctx(report("https://reports.example/")),
      good,
      /Invalid published report ID/,
    ],
    [
      "encoded report ID",
      ctx(report("https://reports.example/a%2Fb/")),
      good,
      /Invalid published report ID/,
    ],
  ]) {
    const previous = name === "only the previous report" ? new Set([old]) : new Set();
    assert.throws(() => publishedReport(context, tok, previous), message, name);
  }
});
