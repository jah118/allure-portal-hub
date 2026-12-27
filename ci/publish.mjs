// Generates an Allure 3 report from CI results, publishes it through the project token, records
// CI metadata in the hub and optionally updates the Gitea, Forgejo or GitLab PR summary.
//
//   node ci/publish.mjs [allure-results...]
import { spawnSync } from "node:child_process";
import { realpathSync } from "node:fs";
import { readFile, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { upsertGitlabJobNote } from "@allurereport/ci";
import { createReportContext } from "@allurereport/ci/report-context";
import { renderReportSummaryMarkdown } from "@allurereport/ci/report-markdown";
import { updateComment } from "./lib/gitea.mjs";
import { ciEnvironment, detectNativeMetadata, githubTagEnv, metadata } from "./lib/metadata.mjs";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const TIMEOUT_MS = 30_000;

export async function publish(env = process.env, args = process.argv.slice(2), privateCI = false) {
  if (!env.ALLURE_TOKEN) {
    if (env.ALLURE_SKIP_WITHOUT_TOKEN === "true") {
      console.log("Allure publication skipped: no publishing secret is available.");
      return 0;
    }
    throw new Error("ALLURE_TOKEN is required");
  }
  const origin = privateCI ? checkedOrigin(env) : undefined;
  const eventPath = env.GITEA_EVENT_PATH || env.GITHUB_EVENT_PATH;
  const event = eventPath ? JSON.parse(await readFile(eventPath, "utf8")) : {};
  const tagEnv = githubTagEnv(env);
  const native = detectNativeMetadata(env, tagEnv);
  const m = native ?? metadata(env, event);
  const output = resolve(env.ALLURE_OUTPUT || "allure-report");
  // A config/startup failure can leave the previous run's published summary in place.
  const previous = new Set((await createReportContext(output)).reports.map((r) => r.remoteHref));

  let report;
  let context;
  let status = 0;
  if (privateCI) {
    if (!m.branch || !env.ALLURE_REPORT_NAME) throw new Error("Missing CI report identity");
    report = await previousPublication(origin, env, m);
  }
  if (!report) {
    status = generate(
      native ? { ...env, ...tagEnv } : env,
      m,
      args.length ? args : ["allure-results"],
      output,
      privateCI,
    );
    context = await createReportContext(output);
    report = publishedReport(context, env.ALLURE_TOKEN, previous);
  }
  if (!privateCI) console.log(`Published: ${report.href}`);

  // A metadata failure is recoverable without creating another report.
  try {
    const meta = await fetch(`${report.origin}/api/reports/${report.id}/metadata`, {
      method: "POST",
      redirect: "error",
      headers: { Authorization: `Bearer ${env.ALLURE_TOKEN}`, "Content-Type": "application/json" },
      signal: AbortSignal.timeout(TIMEOUT_MS),
      body: JSON.stringify({
        commitSha: m.commitSha,
        buildUrl: m.buildUrl,
        prUrl: m.prUrl,
        prNumber: m.prNumber,
        targetBranch: m.targetBranch,
      }),
    });
    if (!meta.ok) {
      throw new Error(
        `Report is published at ${report.href}, but portal CI metadata update failed (HTTP ${meta.status})`,
      );
    }
  } catch (error) {
    if (privateCI) throw new Error("Report uploaded, but CI metadata could not be saved.");
    throw error;
  }
  if (privateCI) return status;
  const markdown = renderReportSummaryMarkdown(context);
  await writeFile(join(output, "summary.md"), markdown);
  if (m.prNumber && env.ALLURE_COMMENT_TOKEN) {
    try {
      await updatePrSummary(env, m, context, report, markdown);
    } catch (error) {
      throw new Error(
        `Report is published at ${report.href}, but the PR summary failed: ${error.message}`,
      );
    }
  } else if (m.prNumber) {
    console.log("PR comment skipped: ALLURE_COMMENT_TOKEN is not set.");
  }
  return status;
}

export async function updatePrSummary(env, m, context, report, markdown) {
  const token = env.ALLURE_COMMENT_TOKEN;
  if (env.GITLAB_CI) {
    try {
      await upsertGitlabJobNote({ token, summary: context, reportUrl: report.href });
    } catch (error) {
      if (error.message !== "newer owned note exists") throw error;
      console.log("PR comment skipped: a newer pipeline has already posted its summary.");
    }
  } else if (["", "gitea", "forgejo"].includes(m.forge)) {
    await updateComment({ ...m, token, reportName: report.name, body: markdown });
  } else {
    console.log(
      `PR comment skipped: not supported on ${m.forge}. See summary.md in the output directory.`,
    );
  }
}

// generate runs the pinned Allure CLI. Its exit status reports generation errors and failed
// quality gates, not failed tests or publication.
function generate(env, m, resultDirs, output, privateCI) {
  const config = resolve(env.ALLURE_CONFIG || join(root, "ci/allurerc.mjs"));
  // The pinned package's Node entry point also works on Windows without shell quoting.
  const cli = join(root, "node_modules/allure/cli.js");
  const result = spawnSync(
    process.execPath,
    [cli, "generate", "--config", config, "--output", output, "--clean", "--", ...resultDirs],
    { env: ciEnvironment(env, m), stdio: privateCI ? "ignore" : "inherit" },
  );
  if (result.error) throw result.error;
  return result.status ?? 1;
}

// publishedReport checks that Allure published to the origin the project token belongs to.
export function publishedReport(context, token, previous) {
  const published = context.reports.filter(
    (r) => r.published && r.remoteHref && !previous.has(r.remoteHref),
  );
  if (!published.length) throw new Error("No published Allure report was confirmed");
  const origin = tokenOrigin(token);
  const remote = new URL(published[0].remoteHref);
  if (remote.origin !== origin.origin) {
    throw new Error("Published report origin does not match the project token");
  }
  const id = remote.pathname.split("/")[1];
  if (!/^[a-zA-Z0-9_-]+$/.test(id)) throw new Error("Invalid published report ID");
  return { href: remote.href, origin: origin.origin, id, name: published[0].name };
}

function tokenOrigin(token) {
  const parts = token.split(".");
  if (parts.length !== 3 || parts[0] !== "ars1") {
    throw new Error("An Allure Report Storage token is required");
  }
  const { url } = JSON.parse(Buffer.from(parts[1], "base64url").toString("utf8"));
  const origin = new URL(url);
  if (
    !["http:", "https:"].includes(origin.protocol) ||
    origin.username ||
    origin.password ||
    origin.pathname !== "/" ||
    !/^https?:\/\/[^\s/@?#\\]+\/?$/i.test(url)
  ) {
    throw new Error("Invalid Storage token origin");
  }
  return origin;
}

export function checkedOrigin(env) {
  const expected = env.ALLURE_REPORT_URL;
  if (!env.ALLURE_TOKEN || !expected)
    throw new Error("Configure ALLURE_TOKEN and ALLURE_REPORT_URL.");
  let origin;
  try {
    if (!/^https:\/\/[^\s/@?#\\]+\/?$/i.test(expected)) throw new Error();
    origin = new URL(expected).origin;
  } catch {
    throw new Error("ALLURE_REPORT_URL must be an HTTPS origin without a path, query or fragment.");
  }
  let actual;
  try {
    actual = tokenOrigin(env.ALLURE_TOKEN);
  } catch {
    throw new Error("ALLURE_TOKEN must be the complete project publishing token.");
  }
  if (actual.origin !== origin) {
    throw new Error("Report origin mismatch");
  }
  return origin;
}

const CHALLENGED =
  "Cloudflare challenged the request before it reached the report server. Let CI runners past the zone's bot protection.";

// Allure adds a job or PR suffix to the configured name. Look up the exact run
// and attempt on the published branch, even for PRs that compare against main.
async function previousPublication(origin, env, m) {
  const url = new URL("/api/history", origin);
  url.search = new URLSearchParams({ branch: m.branch, limit: "100" });
  const response = await fetch(url, {
    headers: { Authorization: `Bearer ${env.ALLURE_TOKEN}` },
    redirect: "error",
    signal: AbortSignal.timeout(TIMEOUT_MS),
  }).catch(() => {
    throw new Error("Unable to reach the report server. Check DNS, TLS and network access.");
  });
  // Cloudflare marks its own challenge responses; those never reached the report server.
  if (response.headers.get("cf-mitigated") === "challenge") {
    throw new Error(CHALLENGED);
  }
  if (response.status === 401 || response.status === 403) {
    throw new Error("The report server rejected ALLURE_TOKEN. Check the project and token status.");
  }
  if (!response.ok) throw new Error("Unable to check report history.");
  const { history } = await response.json();
  const matches = history.filter(
    ({ name }) =>
      name === env.ALLURE_REPORT_NAME || name?.startsWith(env.ALLURE_REPORT_NAME + " – "),
  );
  if (!matches.length) return;
  if (matches.length !== 1 || !/^[a-zA-Z0-9_-]+$/.test(matches[0].uuid)) {
    throw new Error("Ambiguous report identity");
  }
  return { origin, id: matches[0].uuid };
}

export async function publishCI(env, dirs) {
  env = {
    ...env,
    ALLURE_TOKEN: env.ALLURE_TOKEN?.trim(),
    ALLURE_REPORT_URL: env.ALLURE_REPORT_URL?.trim(),
  };
  if (!env.ALLURE_TOKEN || !env.ALLURE_REPORT_URL) {
    console.error("Configure ALLURE_TOKEN and ALLURE_REPORT_URL before publishing.");
    return 1;
  }
  try {
    const status = await publish(env, dirs, true);
    if (status) throw new Error("Generation failed");
    console.log("Allure report and CI metadata published.");
    return 0;
  } catch (error) {
    // Never forward CLI output, URL parser errors, or server responses to Actions.
    if (
      [
        "ALLURE_REPORT_URL must be an HTTPS origin without a path, query or fragment.",
        "ALLURE_TOKEN must be the complete project publishing token.",
        "Unable to reach the report server. Check DNS, TLS and network access.",
        "The report server rejected ALLURE_TOKEN. Check the project and token status.",
        CHALLENGED,
        "Unable to check report history.",
        "Report uploaded, but CI metadata could not be saved.",
      ].includes(error.message)
    ) {
      console.error(error.message);
    } else if (error.message === "Report origin mismatch") {
      console.error("ALLURE_REPORT_URL does not match the project token.");
    } else {
      console.error(
        "Allure publication could not be confirmed. Check the secrets and portal before retrying.",
      );
    }
    return 1;
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  try {
    process.exitCode =
      process.env.ALLURE_PRIVATE_CI === "true"
        ? await publishCI(process.env, process.argv.slice(2))
        : await publish();
  } catch (error) {
    console.error(`Allure publishing failed: ${error.message}`);
    process.exitCode = 1;
  }
}
