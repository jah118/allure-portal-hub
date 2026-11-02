// Reads repository, branch, PR and build facts from Woodpecker or Gitea/GitHub Actions variables.
export function metadata(env, event = {}) {
  const woodpecker = Boolean(env.CI_PIPELINE_NUMBER || env.CI_PIPELINE_URL);
  const repo = woodpecker ? env.CI_REPO : env.GITEA_REPOSITORY || env.GITHUB_REPOSITORY;
  const server = env.GITEA_SERVER_URL || env.GITHUB_SERVER_URL;
  const repositoryUrl = woodpecker ? env.CI_REPO_URL : repo && server ? `${server}/${repo}` : "";
  const pr = String(
    woodpecker
      ? env.CI_COMMIT_PULL_REQUEST || ""
      : event.number || event.pull_request?.number || env.GITEA_PR_NUMBER || "",
  );
  const isPR = /^[1-9]\d*$/.test(pr);
  const source = woodpecker
    ? env.CI_COMMIT_SOURCE_BRANCH || env.CI_COMMIT_BRANCH
    : env.GITEA_HEAD_REF ||
      env.GITHUB_HEAD_REF ||
      event.pull_request?.head?.ref ||
      env.GITEA_REF_NAME ||
      env.GITHUB_REF_NAME;
  const target = !isPR
    ? ""
    : woodpecker
      ? env.CI_COMMIT_TARGET_BRANCH
      : env.GITEA_BASE_REF || env.GITHUB_BASE_REF || event.pull_request?.base?.ref;
  const run = woodpecker
    ? env.CI_PIPELINE_NUMBER
    : env.GITEA_RUN_NUMBER || env.GITHUB_RUN_NUMBER || env.GITEA_RUN_ID || env.GITHUB_RUN_ID;
  const runId = env.GITEA_RUN_ID || env.GITHUB_RUN_ID;
  const buildUrl = woodpecker
    ? env.CI_PIPELINE_URL
    : repositoryUrl && runId
      ? `${repositoryUrl}/actions/runs/${runId}`
      : "";
  const commit = woodpecker
    ? env.CI_COMMIT_SHA
    : event.pull_request?.head?.sha || env.GITEA_SHA || env.GITHUB_SHA;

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
    !/^[^/]+\/[^/]+$/.test(repo)
  ) {
    throw new Error("Invalid CI repository URL or owner/repository");
  }
  const repository = repositoryUrl.replace(/\/$/, "");
  return {
    repo,
    branch: source,
    targetBranch: target || "",
    prNumber: isPR ? pr : "",
    commitSha: commit || "",
    buildUrl: buildUrl || "",
    repositoryUrl: repository,
    run: run || "",
    prUrl: isPR ? `${repository}/pulls/${pr}` : "",
  };
}

// Use native detection for local runs and GitHub Actions. Unsupported runners still need
// the Drone adapter to supply publishing identity and PR history to the pinned Allure CLI.
export function ciEnvironment(env, m) {
  const nativeLocal =
    !m.run && !m.buildUrl && !m.prNumber && env.ALLURE_LOCAL_BRANCH_COMPAT !== "true";
  const nativeGithub = env.GITHUB_ACTIONS === "true" && env.GITEA_ACTIONS !== "true";
  if (nativeLocal || nativeGithub) return { ...env };
  return {
    ...env,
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
