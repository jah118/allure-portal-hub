// Publishes from a developer machine: fills the CI variables publish.mjs expects from the git
// checkout in the current directory, then runs the normal publisher.
//
//   ALLURE_TOKEN=... node /path/to/allure-portal-hub/ci/local.mjs [allure-results...]
import { execFileSync } from "node:child_process";
import { realpathSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { publish } from "./publish.mjs";

// repository turns an https, scp-style or ssh:// git remote into the web URL and owner/repository.
export function repository(remote) {
  const scp = /^(?!https?:)[^@/]+@([^:/]+):(.+)$/i.exec(remote);
  const url = new URL(scp ? `https://${scp[1]}/${scp[2]}` : remote);
  // Git rejects a password with an unescaped /, ? or #, but URL takes the rest of it for the path.
  // An @ right after the host is fine, as in https://git.example/@user/app.
  if (!scp && /..@/s.test(url.pathname + url.search + url.hash)) {
    throw new Error("Invalid origin URL: write / ? # @ in its password as %2F %3F %23 %40");
  }
  const repo = url.pathname.replace(/^\/+|\/+$/g, "").replace(/\.git$/, "");
  const server = ["http:", "https:"].includes(url.protocol)
    ? url.origin
    : `https://${url.hostname}`;
  return { server, repo };
}

export function localEnvironment(env = process.env, git = gitOutput) {
  const remote = git("remote", "get-url", "origin");
  // Cut a login off an http(s) remote before URL parses it, because URL misreads some that Git
  // accepts, such as DOMAIN\user:password. Like Git, look for it only before the path.
  const clean = remote.replace(/^(https?:)[\\/\s]*[^/?#]*@/i, "$1//");
  const { server, repo } = repository(clean);
  const checkedOutBranch = git("rev-parse", "--abbrev-ref", "HEAD");
  const branch = env.GITHUB_REF_NAME || checkedOutBranch;
  if (branch === "HEAD") throw new Error("Detached HEAD: set GITHUB_REF_NAME to the branch name");
  // Explicit variables win, e.g. when the forge's web origin differs from its SSH remote.
  return {
    GITHUB_SERVER_URL: server,
    GITHUB_REPOSITORY: repo,
    GITHUB_REF_NAME: branch,
    GITHUB_SHA: git("rev-parse", "HEAD"),
    ...env,
    // Native Allure reads Git directly; retain the adapter when overrides change its metadata, or
    // when the remote may contain a secret, because Allure copies it into the report.
    ALLURE_LOCAL_BRANCH_COMPAT: String(
      clean !== remote ||
        /[?#]|@.*@/s.test(remote) ||
        branch !== checkedOutBranch ||
        (env.GITHUB_SERVER_URL !== undefined && env.GITHUB_SERVER_URL !== server) ||
        (env.GITHUB_REPOSITORY !== undefined && env.GITHUB_REPOSITORY !== repo),
    ),
  };
}

function gitOutput(...args) {
  return execFileSync("git", args, { encoding: "utf8" }).trim();
}

if (process.argv[1] && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  try {
    process.exitCode = await publish(localEnvironment(), process.argv.slice(2));
  } catch (error) {
    console.error(`Allure publishing failed: ${error.message}`);
    process.exitCode = 1;
  }
}
