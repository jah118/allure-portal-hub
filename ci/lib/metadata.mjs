import { detect } from "@allurereport/ci";

// Allure uses the first CI system whose variable it finds. That can be the machine's host instead of
// the job's own CI or the local checkout: AWS CodeBuild, for example, can host GitHub runners.
const OTHER_CI = {
  CODEBUILD_BUILD_ARN: "",
  SYSTEM_DEFINITIONID: "",
  BITBUCKET_PIPELINE_UUID: "",
  CIRCLECI: "",
  DRONE_SYSTEM_HOST: "",
};

// Gitea and Forgejo also set GITHUB_ACTIONS, so check their own variables first.
function actionsForge(env) {
  if (env.FORGEJO_ACTIONS === "true") return "forgejo";
  if (env.GITEA_ACTIONS === "true" || (env.GITEA_REPOSITORY && env.GITEA_SERVER_URL))
    return "gitea";
  return env.GITHUB_ACTIONS === "true" ? "github" : "";
}

export function nativeCi(env) {
  const forge = actionsForge(env);
  return forge ? forge === "github" : Boolean(env.GITLAB_CI);
}

export function githubTagEnv(env) {
  const tagPrefix = "refs/tags/";
  const tagRef = env.GITHUB_REF?.startsWith(tagPrefix);
  if (actionsForge(env) !== "github" || (env.GITHUB_REF_TYPE !== "tag" && !tagRef)) {
    return {};
  }
  const tag = env.GITHUB_REF_NAME || (tagRef ? env.GITHUB_REF.slice(tagPrefix.length) : "");
  // Allure reads HEAD_REF for the branch and misidentifies REF_NAME values like 123/merge as PRs.
  return tag ? { GITHUB_HEAD_REF: tag, GITHUB_REF_NAME: "" } : {};
}

export function detectNativeMetadata(env, overrides) {
  if (!nativeCi(env)) return undefined;
  // Allure reads process.env through synchronous descriptor getters.
  const applied = { ...OTHER_CI, ...overrides };
  const original = Object.keys(applied).map((key) => [key, process.env[key]]);
  try {
    Object.assign(process.env, applied);
    const ci = detect();
    // The hub rejects a report without a branch, so fall back to the adapter.
    if (ci.type === "github" && !ci.sourceBranch) return undefined;
    return allureMetadata(ci);
  } finally {
    for (const [key, value] of original) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
}

// Maps the descriptor from Allure's detect() for CI systems it supports natively.
export function allureMetadata(ci) {
  return {
    native: true,
    repo: ci.repository?.slug || "",
    branch: ci.sourceBranch || "",
    targetBranch: ci.targetBranch || "",
    prNumber: ci.pullRequest?.id || "",
    commitSha: ci.commitSha || "",
    buildUrl: ci.pipelineRunUrl || ci.jobRunUrl || "",
    repositoryUrl: ci.repository?.url || "",
    run: ci.jobRunUid || "",
    prUrl: ci.pullRequest?.url || "",
    forge: ci.type,
  };
}

// Woodpecker names its forge; otherwise only the well-known hostnames can be told apart.
function forgeType(env, hostname) {
  if (env.CI_FORGE_TYPE) return env.CI_FORGE_TYPE;
  const host = hostname.toLowerCase();
  if (host.startsWith("github.")) return "github";
  return host.startsWith("gitlab.") ? "gitlab" : "";
}

const PR_PATHS = { github: "pull", gitlab: "-/merge_requests" };

function woodpeckerFacts(env) {
  return {
    repo: env.CI_REPO,
    repositoryUrl: env.CI_REPO_URL,
    pr: env.CI_COMMIT_PULL_REQUEST || "",
    // For tags, Woodpecker leaves the branch empty or sets it to the tag's base branch.
    source: env.CI_COMMIT_SOURCE_BRANCH || env.CI_COMMIT_TAG || env.CI_COMMIT_BRANCH,
    target: env.CI_COMMIT_TARGET_BRANCH,
    run: env.CI_PIPELINE_NUMBER,
    buildUrl: env.CI_PIPELINE_URL,
    commit: env.CI_COMMIT_SHA,
  };
}

function actionsFacts(env, event) {
  const repo = env.GITEA_REPOSITORY || env.GITHUB_REPOSITORY;
  const server = env.GITEA_SERVER_URL || env.GITHUB_SERVER_URL;
  const repositoryUrl = repo && server ? `${server}/${repo}` : "";
  const run =
    env.GITEA_RUN_NUMBER || env.GITHUB_RUN_NUMBER || env.GITEA_RUN_ID || env.GITHUB_RUN_ID;
  // Forgejo run pages use the per-repository run number; Gitea's look up the run ID first.
  const page = env.FORGEJO_ACTIONS === "true" ? run : env.GITEA_RUN_ID || env.GITHUB_RUN_ID;
  return {
    repo,
    repositoryUrl,
    pr: event.number || event.pull_request?.number || env.GITEA_PR_NUMBER || "",
    source:
      env.GITEA_HEAD_REF ||
      env.GITHUB_HEAD_REF ||
      event.pull_request?.head?.ref ||
      env.GITEA_REF_NAME ||
      env.GITHUB_REF_NAME,
    target: env.GITEA_BASE_REF || env.GITHUB_BASE_REF || event.pull_request?.base?.ref,
    run,
    buildUrl: repositoryUrl && page ? `${repositoryUrl}/actions/runs/${page}` : "",
    commit: event.pull_request?.head?.sha || env.GITEA_SHA || env.GITHUB_SHA,
  };
}

// Reads repository, branch, PR and build facts from Woodpecker or Gitea/Forgejo Actions variables,
// which Allure cannot detect. Forgejo mirrors its variables under the GITHUB_ names.
export function metadata(env, event = {}) {
  const woodpecker = Boolean(env.CI_PIPELINE_NUMBER || env.CI_PIPELINE_URL);
  const facts = woodpecker ? woodpeckerFacts(env) : actionsFacts(env, event);
  const { repo, repositoryUrl, source, run, buildUrl, commit } = facts;
  const pr = String(facts.pr);
  const isPR = /^[1-9]\d*$/.test(pr);
  const target = isPR ? facts.target : "";

  if (!repo || !source || !repositoryUrl || (isPR && !target)) {
    throw new Error(
      "CI repository, source branch, repository URL, and PR target branch are required",
    );
  }
  const url = new URL(repositoryUrl);
  if (
    !["https:", "http:"].includes(url.protocol) ||
    url.username ||
    url.password ||
    !/^[^/]+(\/[^/]+)+$/.test(repo)
  ) {
    throw new Error("Invalid CI repository URL or owner/repository");
  }
  const repository = repositoryUrl.replace(/\/$/, "");
  const forge = (!woodpecker && actionsForge(env)) || forgeType(env, url.hostname);
  return {
    repo,
    branch: source,
    targetBranch: target || "",
    prNumber: isPR ? pr : "",
    commitSha: commit || "",
    buildUrl: buildUrl || "",
    repositoryUrl: repository,
    run: run || "",
    prUrl: isPR ? `${repository}/${PR_PATHS[forge] || "pulls"}/${pr}` : "",
    forge,
  };
}

// Use native detection for local runs and CI systems Allure supports. Allure has no detector or
// generic CI type for the others, so they supply publishing identity and PR history through its
// Drone detector. Their reports show a Drone icon even though no Drone service is involved.
export function ciEnvironment(env, m) {
  // Allure may only read the Git remote once ci/local.mjs has checked it for credentials.
  const nativeLocal =
    !m.run && !m.buildUrl && !m.prNumber && env.ALLURE_LOCAL_BRANCH_COMPAT === "false";
  if (m.native) return { ...env, ...OTHER_CI };
  // Allure checks for Jenkins last, so only a local run can be mistaken for it.
  if (nativeLocal) return { ...env, ...OTHER_CI, JENKINS_URL: "" };
  return {
    ...env,
    ...OTHER_CI,
    DRONE_SYSTEM_HOST: new URL(m.repositoryUrl).host,
    DRONE_REPO: m.repo,
    DRONE_REPO_NAME: m.repo.split("/").at(-1),
    DRONE_REPO_LINK: m.repositoryUrl,
    DRONE_BUILD_NUMBER: m.run,
    DRONE_BUILD_LINK: m.buildUrl,
    DRONE_BRANCH: m.branch,
    DRONE_SOURCE_BRANCH: m.branch,
    DRONE_TARGET_BRANCH: m.targetBranch,
    DRONE_PULL_REQUEST: m.prNumber,
    DRONE_COMMIT_SHA: m.commitSha,
    DRONE_TAG: "",
  };
}
