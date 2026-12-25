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

export async function publish(env = process.env, args = process.argv.slice(2)) {
  if (!env.ALLURE_TOKEN) {
    if (env.ALLURE_SKIP_WITHOUT_TOKEN === "true") {
      console.log("Allure publication skipped: no publishing secret is available.");
      return 0;
    }
    throw new Error("ALLURE_TOKEN is required");
  }
  const eventPath = env.GITEA_EVENT_PATH || env.GITHUB_EVENT_PATH;
  const event = eventPath ? JSON.parse(await readFile(eventPath, "utf8")) : {};
  const tagEnv = githubTagEnv(env);
  const native = detectNativeMetadata(env, tagEnv);
  const m = native ?? metadata(env, event);
  const output = resolve(env.ALLURE_OUTPUT || "allure-report");
  // A config/startup failure can leave the previous run's published summary in place.
  const previous = new Set((await createReportContext(output)).reports.map((r) => r.remoteHref));

  const status = generate(
    native ? { ...env, ...tagEnv } : env,
    m,
    args.length ? args : ["allure-results"],
    output,
  );
  const context = await createReportContext(output);
  const report = publishedReport(context, env.ALLURE_TOKEN, previous);
  console.log(`Published: ${report.href}`);

  const meta = await fetch(`${report.origin}/api/reports/${report.id}/metadata`, {
    method: "POST",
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
function generate(env, m, resultDirs, output) {
  const config = resolve(env.ALLURE_CONFIG || join(root, "ci/allurerc.mjs"));
  // The pinned package's Node entry point also works on Windows without shell quoting.
  const cli = join(root, "node_modules/allure/cli.js");
  const result = spawnSync(
    process.execPath,
    [cli, "generate", "--config", config, "--output", output, "--clean", "--", ...resultDirs],
    { env: ciEnvironment(env, m), stdio: "inherit" },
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
  const parts = token.split(".");
  if (parts.length !== 3 || parts[0] !== "ars1") {
    throw new Error("An Allure Report Storage token is required");
  }
  const origin = new URL(JSON.parse(Buffer.from(parts[1], "base64url").toString("utf8")).url);
  if (
    !["http:", "https:"].includes(origin.protocol) ||
    origin.username ||
    origin.password ||
    origin.pathname !== "/"
  ) {
    throw new Error("Invalid Storage token origin");
  }
  const remote = new URL(published[0].remoteHref);
  if (remote.origin !== origin.origin) {
    throw new Error("Published report origin does not match the project token");
  }
  const id = remote.pathname.split("/")[1];
  if (!/^[a-zA-Z0-9_-]+$/.test(id)) throw new Error("Invalid published report ID");
  return { href: remote.href, origin: origin.origin, id, name: published[0].name };
}

if (process.argv[1] && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  try {
    process.exitCode = await publish();
  } catch (error) {
    console.error(`Allure publishing failed: ${error.message}`);
    process.exitCode = 1;
  }
}
