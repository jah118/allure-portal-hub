import assert from "node:assert/strict";
import { test } from "node:test";
import { localEnvironment, repository } from "../../ci/local.mjs";
import { metadata } from "../../ci/lib/metadata.mjs";

test("git remotes map to the forge web URL and owner/repository", () => {
  const want = { server: "https://git.example", repo: "team/app" };
  assert.deepEqual(repository("https://git.example/team/app.git"), want);
  assert.deepEqual(repository("https://user:secret@git.example/team/app"), want);
  assert.deepEqual(repository("git@git.example:team/app.git"), want);
  assert.deepEqual(repository("ssh://git@git.example:2222/team/app.git"), want);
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
