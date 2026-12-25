const DEFAULT_NAME = "Allure Report";
const TIMEOUT_MS = 30_000;

// Reports with different names get their own comment, so that projects in a monorepo do not replace
// each other's. The name is encoded because it could contain "-->".
function commentMarker(reportName) {
  const key = reportName === DEFAULT_NAME ? "" : `:${Buffer.from(reportName).toString("base64")}`;
  return `<!-- allure-portal-hub-report-summary${key} -->`;
}

// Creates or updates the hub's PR summary comment. Only comments written by the token's own user
// count as ours, so another author's copy of the marker is never edited.
export async function updateComment({
  repositoryUrl,
  repo,
  prNumber,
  token,
  reportName = DEFAULT_NAME,
  body,
  fetcher = fetch,
}) {
  const marker = commentMarker(reportName);
  const repository = new URL(repositoryUrl);
  repository.pathname = `${repository.pathname.replace(/\/+$/, "")}/`;
  // Resolve relative to the repository so Gitea installed under a subpath keeps it.
  const apiBase = new URL("../../api/v1/", repository).href.replace(/\/$/, "");
  // ci/local.mjs takes repo from the git remote, which includes that subpath.
  const repoPath = repo.split("/").slice(-2).map(encodeURIComponent).join("/");
  const comments = `${apiBase}/repos/${repoPath}/issues/${prNumber}/comments`;
  const request = (url, options = {}) =>
    fetcher(url, {
      ...options,
      headers: { Authorization: `token ${token}`, "Content-Type": "application/json" },
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });

  const userResponse = await request(`${apiBase}/user`);
  if (!userResponse.ok) {
    throw new Error(`Gitea identity lookup failed (HTTP ${userResponse.status})`);
  }
  const user = await userResponse.json();

  // Gitea and Forgejo do not page this list: one request returns every comment.
  const commentsResponse = await request(comments);
  if (!commentsResponse.ok) {
    throw new Error(`Gitea comment lookup failed (HTTP ${commentsResponse.status})`);
  }
  const existing = (await commentsResponse.json()).find(
    (c) => c.user?.id === user.id && typeof c.body === "string" && c.body.startsWith(marker),
  );

  const endpoint = existing
    ? `${apiBase}/repos/${repoPath}/issues/comments/${existing.id}`
    : comments;
  const res = await request(endpoint, {
    method: existing ? "PATCH" : "POST",
    body: JSON.stringify({ body: `${marker}\n${body}` }),
  });
  if (!res.ok) throw new Error(`Gitea comment update failed (HTTP ${res.status})`);
}
