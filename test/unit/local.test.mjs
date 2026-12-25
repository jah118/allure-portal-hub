import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { localEnvironment, repository } from "../../ci/local.mjs";
import { ciEnvironment, metadata } from "../../ci/lib/metadata.mjs";

test("git remotes map to the forge web URL and owner/repository", () => {
  const want = { server: "https://git.example", repo: "team/app" };
  assert.deepEqual(repository("https://git.example/team/app.git"), want);
  assert.deepEqual(repository("https://user:secret@git.example/team/app"), want);
  assert.deepEqual(repository("git@git.example:team/app.git"), want);
  assert.deepEqual(repository("ssh://git@git.example:2222/team/app.git"), want);
});

test("local publishing uses Allure's local detector and preserves Git metadata", async () => {
  const dir = await mkdtemp(join(tmpdir(), "allure-local-ci-"));
  const git = (...args) => execFileSync("git", args, { cwd: dir, encoding: "utf8" }).trim();
  try {
    git("init", "--initial-branch=feature/local");
    git("remote", "add", "origin", "https://github.com/team/app.git");
    git(
      "-c",
      "user.name=Test",
      "-c",
      "user.email=test@example.com",
      "commit",
      "--no-gpg-sign",
      "--allow-empty",
      "-m",
      "fixture",
    );
    // Allure would use the variables of a Jenkins or Drone host instead of the checkout.
    const host = { JENKINS_URL: "https://jenkins.example/", DRONE_SYSTEM_HOST: "drone.example" };
    const env = localEnvironment(host, git);
    const childEnv = ciEnvironment(env, metadata(env));
    assert.equal(childEnv.DRONE_REPO, undefined);
    const ciModule = import.meta.resolve("@allurereport/ci");
    const ci = JSON.parse(
      execFileSync(
        process.execPath,
        [
          "--input-type=module",
          "-e",
          `
      import { detect } from ${JSON.stringify(ciModule)};
      const ci = detect();
      console.log(JSON.stringify({ type: ci.type, branch: ci.sourceBranch, commit: ci.commitSha, repository: ci.repository }));
    `,
        ],
        {
          cwd: dir,
          env: { PATH: process.env.PATH, SystemRoot: process.env.SystemRoot, ...childEnv },
          encoding: "utf8",
        },
      ),
    );
    assert.equal(ci.type, "local");
    assert.equal(ci.branch, "feature/local");
    assert.equal(ci.commit, git("rev-parse", "HEAD"));
    assert.equal(ci.repository.url, "https://github.com/team/app");
    const overridden = localEnvironment({ GITHUB_REF_NAME: "feature/override" }, git);
    assert.equal(ciEnvironment(overridden, metadata(overridden)).DRONE_BRANCH, "feature/override");
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("HTTP remotes preserve the web scheme and port and normalize a trailing slash", () => {
  assert.deepEqual(repository("http://localhost:3000/team/app.git"), {
    server: "http://localhost:3000",
    repo: "team/app",
  });
  assert.deepEqual(repository("https://user:secret@git.example:8443/team/app.git/"), {
    server: "https://git.example:8443",
    repo: "team/app",
  });
});

test("local repository overrides reach Allure's detector without a branch override", () => {
  const git = (...args) =>
    ({
      "remote get-url origin": "https://github.com/team/app.git",
      "rev-parse --abbrev-ref HEAD": "main",
      "rev-parse HEAD": "abc123",
    })[args.join(" ")];
  for (const overrides of [
    { GITHUB_SERVER_URL: "https://github.example:8443" },
    { GITHUB_REPOSITORY: "other/repo" },
    { GITHUB_SERVER_URL: "https://gitlab.example", GITHUB_REPOSITORY: "group/sub/app" },
  ]) {
    const env = localEnvironment(overrides, git);
    const ci = JSON.parse(
      execFileSync(
        process.execPath,
        [
          "--input-type=module",
          "-e",
          `import { detect } from "@allurereport/ci";
           const ci = detect();
           console.log(JSON.stringify({ repository: ci.repository, branch: ci.sourceBranch, commit: ci.commitSha }));`,
        ],
        {
          env: {
            PATH: process.env.PATH,
            SystemRoot: process.env.SystemRoot,
            ...ciEnvironment(env, metadata(env)),
          },
          encoding: "utf8",
        },
      ),
    );
    assert.equal(ci.repository.url, `${env.GITHUB_SERVER_URL}/${env.GITHUB_REPOSITORY}`);
    assert.equal(ci.branch, "main");
    assert.equal(ci.commit, "abc123");
  }
  const unchanged = localEnvironment(
    { GITHUB_SERVER_URL: "https://github.com", GITHUB_REPOSITORY: "team/app" },
    git,
  );
  assert.equal(ciEnvironment(unchanged, metadata(unchanged)).DRONE_REPO, undefined);
});

test("local environment comes from git and explicit variables win", () => {
  const git = (...args) =>
    ({
      "remote get-url origin": "git@git.example:team/app.git",
      "rev-parse --abbrev-ref HEAD": "feature/x",
      "rev-parse HEAD": "abc123",
    })[args.join(" ")];
  const m = metadata(localEnvironment({}, git));
  assert.equal(m.repositoryUrl, "https://git.example/team/app");
  assert.equal(m.branch, "feature/x");
  assert.equal(m.commitSha, "abc123");
  assert.equal(m.prNumber, "");
  const env = localEnvironment({ GITHUB_SERVER_URL: "http://localhost:3000" }, git);
  assert.equal(metadata(env).repositoryUrl, "http://localhost:3000/team/app");
  assert.throws(
    () => localEnvironment({}, (...a) => (a.includes("--abbrev-ref") ? "HEAD" : git(...a))),
    /Detached HEAD/,
  );
});
