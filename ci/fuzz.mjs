import { execFileSync, spawnSync } from "node:child_process";
import { readFileSync, mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { randomUUID } from "node:crypto";

const duration = process.argv[2] || "30s";
const output = process.env.ALLURE_RESULTS_DIR;
const files = execFileSync("git", ["grep", "-l", "^func Fuzz", "--", "*_test.go"], {
  encoding: "utf8",
});
const targets = files
  .trim()
  .split(/\r?\n/)
  .flatMap((file) =>
    [...readFileSync(file, "utf8").matchAll(/^func (Fuzz\w+)\(/gm)].map(([, name]) => ({
      name,
      pkg: dirname(file),
    })),
  );
if (!targets.length) throw new Error("No Go fuzz targets found");
if (output) mkdirSync(output, { recursive: true });

for (const { name, pkg } of targets) {
  const start = Date.now();
  let status = "skipped";
  if (!process.exitCode) {
    console.log("Fuzzing", name, "in", pkg);
    const result = spawnSync(
      "go",
      ["test", "-run", "^$", "-fuzz", "^" + name + "$", "-fuzztime", duration, "./" + pkg],
      { stdio: "inherit" },
    );
    status = result.status === 0 ? "passed" : result.error || result.signal ? "broken" : "failed";
    if (status !== "passed") process.exitCode = 1;
  }
  if (output) {
    const test = {
      name,
      uuid: randomUUID(),
      stage: "finished",
      fullName: pkg + "#" + name,
      labels: [
        { name: "parentSuite", value: "Go fuzzing" },
        { name: "suite", value: pkg },
      ],
      start,
      stop: Date.now(),
      status,
    };
    writeFileSync(join(output, test.uuid + "-result.json"), JSON.stringify(test));
  }
}
