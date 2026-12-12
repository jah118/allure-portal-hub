const MARKER = "<!-- allure-portal-hub-report-summary -->";
const PAGE_SIZE = 50;
const MAX_PAGES = 100;
const TIMEOUT_MS = 30_000;

// Creates or updates the hub's PR summary comment. Only comments written by the token's own user
// count as ours, so another author's copy of the marker is never edited.
export async function updateComment({
  repositoryUrl,
  repo,
  prNumber,
  token,
  body,
  fetcher = fetch,
}) {
  const repository = new URL(repositoryUrl);
  repository.pathname = `${repository.pathname.replace(/\/+$/, "")}/`;
  // Resolve relative to the repository so Gitea installed under a subpath keeps it.
  const apiBase = new URL("../../api/v1/", repository).href.replace(/\/$/, "");
  const repoPath = repo.split("/").map(encodeURIComponent).join("/");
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

  let existing;
  for (let page = 1; ; page++) {
    const res = await request(`${comments}?limit=${PAGE_SIZE}&page=${page}`);
    if (!res.ok) throw new Error(`Gitea comment lookup failed (HTTP ${res.status})`);
    const batch = await res.json();
    existing = batch.find(
      (c) => c.user?.id === user.id && typeof c.body === "string" && c.body.startsWith(MARKER),
    );
    if (existing || batch.length < PAGE_SIZE) break;
    if (page >= MAX_PAGES) throw new Error("Gitea comment pagination exceeded 5000 entries");
  }

  const endpoint = existing
    ? `${apiBase}/repos/${repoPath}/issues/comments/${existing.id}`
    : comments;
  const res = await request(endpoint, {
    method: existing ? "PATCH" : "POST",
    body: JSON.stringify({ body: `${MARKER}\n${body}` }),
  });
  if (!res.ok) throw new Error(`Gitea comment update failed (HTTP ${res.status})`);
}
