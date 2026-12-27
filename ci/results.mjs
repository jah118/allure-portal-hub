// Convert the CI reporters to a common, public subset of Allure results.
import { createHash, randomUUID } from "node:crypto";
import { mkdir, readFile, readdir, writeFile, copyFile } from "node:fs/promises";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { XMLParser } from "fast-xml-parser";

const suites = {
  go: "Go unit tests",
  node: "Frontend and Node.js",
  browser: "Playwright · Chromium",
  fuzz: "Go fuzzing",
  amd64: "Containers · amd64",
  arm64: "Containers · arm64",
};
const list = (value) => (Array.isArray(value) ? value : value ? [value] : []);
const hash = (value) => createHash("sha256").update(value).digest("hex");
const failed = (status) => status === "failed" || status === "broken";

export function goResults(xml) {
  const { testsuites } = new XMLParser({
    ignoreAttributes: false,
    parseTagValue: false,
    processEntities: false,
  }).parse(xml);
  return list(testsuites?.testsuite).flatMap((suite) =>
    list(suite.testcase).map((test) => {
      const file = suite["@_name"];
      const name = test["@_name"];
      const failure = test.failure ?? test.error;
      return {
        name,
        fullName: file + "#" + name,
        status:
          test.error !== undefined
            ? "broken"
            : test.failure !== undefined
              ? "failed"
              : test.skipped !== undefined
                ? "skipped"
                : "passed",
        start: Date.parse(suite["@_timestamp"]) || 0,
        stop:
          (Date.parse(suite["@_timestamp"]) || 0) + Math.round(Number(test["@_time"] || 0) * 1000),
        statusDetails: { message: failure?.["@_message"], trace: failure?.["#text"] ?? failure },
        labels: [{ name: "suite", value: file }],
      };
    }),
  );
}

// Error bodies can include cookies, request payloads and test credentials. Keep
// the error class and source locations, never the values printed by assertions.
function diagnostics({ message = "", trace = "" } = {}) {
  const kind = /^(?:\w*Error|panic|FAIL|timeout|assertion failed)\b/i.exec(String(message))?.[0];
  const frames = String(trace)
    .replaceAll("\\", "/")
    .match(
      /(?:test\/(?:unit|browser|integration)|ci|internal)\/[\w./-]+\.(?:mjs|js|go):\d+(?::\d+)?/g,
    );
  return { message: kind || "Test failed. See the CI job for details.", trace: frames?.join("\n") };
}

function publicStep(step) {
  const { name, status, start, stop } = step;
  return {
    name,
    status,
    start,
    stop,
    statusDetails: failed(status) ? diagnostics(step.statusDetails) : undefined,
    steps: list(step.steps).map(publicStep),
  };
}

export async function collect(suite, source, output) {
  const files = await readdir(source);
  const tests = [];
  for (const file of files) {
    if (suite === "go" && file === "go-junit.xml") {
      tests.push(...goResults(await readFile(join(source, file), "utf8")));
    } else if (file.endsWith("-result.json")) {
      tests.push(JSON.parse(await readFile(join(source, file), "utf8")));
    }
  }
  if (!tests.length) throw new Error("Missing results for " + suite);
  await mkdir(output, { recursive: true });
  for (const test of tests) {
    const uuid = randomUUID();
    const identity = suite + ":" + (test.fullName || test.name);
    const result = {
      ...publicStep(test),
      uuid,
      stage: "finished",
      fullName: identity,
      testCaseId: hash(identity),
      historyId: test.historyId ? hash(suite + ":" + test.historyId) : hash(identity),
      labels: [
        { name: "parentSuite", value: suites[suite] },
        ...list(test.labels).filter(({ name }) =>
          ["suite", "subSuite", "package", "framework", "language"].includes(name),
        ),
      ],
      attachments: [],
    };
    // Only the fixed test data in the slug field is eligible.
    if (suite === "browser" && failed(test.status)) {
      for (const { name, source: file, type } of list(test.attachments)) {
        if (name !== "Public slug field" || type !== "image/png" || !/^[\w-]+\.png$/.test(file)) {
          continue;
        }
        const target = uuid + "-attachment.png";
        await copyFile(join(source, file), join(output, target));
        result.attachments.push({ name, type, source: target });
        break;
      }
    }
    await writeFile(join(output, uuid + "-result.json"), JSON.stringify(result));
  }
}

export async function assemble(root, output, attempts, env) {
  const missing = [];
  const sources = [];
  const current = Number(env.GITHUB_RUN_ATTEMPT);
  const validAttempt = (n) => Number.isInteger(n) && n >= 1 && n <= current;
  const latest = Math.max(0, ...Object.values(attempts).map(Number).filter(validAttempt));
  await mkdir(output, { recursive: true });
  for (const [suite, label] of Object.entries(suites)) {
    const attempt = Number(attempts[suite]);
    if (!validAttempt(attempt)) {
      missing.push(label);
      continue;
    }
    const dir = ["go", "node", "browser"].includes(suite)
      ? join(root, "results-checks-" + attempt, suite)
      : join(root, "results-" + suite + "-" + attempt);
    const files = await readdir(dir).catch((error) => {
      if (error.code !== "ENOENT") throw error;
      return [];
    });
    const results = files.filter((file) => file.endsWith("-result.json"));
    if (!results.length) {
      missing.push(label);
      continue;
    }
    const source = "Attempt " + attempt;
    sources.push(label + " · " + source);
    for (const file of results) {
      const test = JSON.parse(await readFile(join(dir, file), "utf8"));
      test.description = attempt === latest ? source : "Carried over from attempt " + attempt;
      for (const { source } of list(test.attachments)) {
        if (!/^[\w-]+-attachment\.png$/.test(source)) throw new Error("Invalid attachment");
        await copyFile(join(dir, source), join(output, source));
      }
      await writeFile(join(output, file), JSON.stringify(test));
    }
  }
  const event = env.GITHUB_HEAD_REF
    ? "PR #" +
      env.GITHUB_REF_NAME.split("/")[0] +
      " → " +
      env.GITHUB_BASE_REF +
      " · merge " +
      env.GITHUB_SHA.slice(0, 8)
    : (env.GITHUB_REF_TYPE === "tag"
        ? "Release"
        : env.GITHUB_EVENT_NAME === "workflow_dispatch"
          ? "Manual"
          : "Push") +
      " · " +
      env.GITHUB_REF_NAME;
  const name = event + " · run " + env.GITHUB_RUN_ID + " · attempt " + latest;
  return { name, missing, sources };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [command, ...args] = process.argv.slice(2);
  if (command === "collect") {
    await collect(...args);
  } else if (command === "assemble") {
    const env = process.env;
    const { name, missing, sources } = await assemble(
      args[0],
      args[1],
      {
        go: env.CHECKS_ATTEMPT,
        node: env.CHECKS_ATTEMPT,
        browser: env.CHECKS_ATTEMPT,
        fuzz: env.FUZZ_ATTEMPT,
        amd64: env.AMD64_ATTEMPT,
        arm64: env.ARM64_ATTEMPT,
      },
      env,
    );
    await writeFile(
      env.GITHUB_STEP_SUMMARY,
      ["## Test sources", ...sources, ...missing.map((s) => "Missing · " + s)].join("\n\n") + "\n",
      { flag: "a" },
    );
    if (sources.length) await writeFile(env.GITHUB_OUTPUT, "name=" + name + "\n", { flag: "a" });
    if (missing.length) process.exitCode = 1;
  } else throw new Error("Expected collect or assemble");
}
