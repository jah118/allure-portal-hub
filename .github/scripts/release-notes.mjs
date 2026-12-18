// Builds release notes in the layout larger projects use (docker/compose, cli/cli, goreleaser):
// hand-written highlights, GitHub's generated change list grouped by Conventional Commit type,
// the container images, then GitHub's contributor and full-changelog footer.
import { pathToFileURL } from "node:url";

const groups = [
  ["breaking", "⚠️ Breaking changes"],
  ["feat", "✨ Features"],
  ["fix", "🐛 Fixes"],
  ["docs", "📚 Documentation"],
  ["internal", "🔧 Internal"],
  ["deps", "⬆️ Dependencies"],
  ["other", "Other changes"],
];
const typeGroups = {
  feat: "feat",
  perf: "feat",
  fix: "fix",
  revert: "fix",
  docs: "docs",
  build: "internal",
  chore: "internal",
  ci: "internal",
  refactor: "internal",
  style: "internal",
  test: "internal",
};

// changeGroup maps one generated "* title by @user in url" line to its group.
export function changeGroup(line) {
  const [, type = "", scope = "", bang] = /^\* (\w+)(?:\(([^)]+)\))?(!)?: /.exec(line) ?? [];
  if (bang) return "breaking";
  if (/^deps(-dev)?$/.test(scope)) return "deps";
  return typeGroups[type.toLowerCase()] ?? "other";
}

export function releaseNotes({ highlights = "", generated = "", images = "" }) {
  const changes = new Map(groups.map(([key]) => [key, []]));
  const contributors = [];
  let fullChangelog = "";
  let section = "";
  for (const line of generated.split("\n")) {
    if (line.startsWith("## ")) section = line;
    if (line.startsWith("**Full Changelog**")) fullChangelog = line;
    else if (section === "## What's Changed" && line.startsWith("* "))
      changes.get(changeGroup(line)).push(line);
    else if (section === "## New Contributors" && line.trim()) contributors.push(line);
  }

  const parts = [];
  if (highlights.trim()) parts.push(`## Highlights\n\n${highlights.trim()}`);
  const grouped = groups
    .filter(([key]) => changes.get(key).length)
    .map(([key, title]) => `### ${title}\n\n${changes.get(key).join("\n")}`);
  if (grouped.length) parts.push(`## What's Changed\n\n${grouped.join("\n\n")}`);
  if (contributors.length) parts.push(contributors.join("\n"));
  if (images.trim()) parts.push(images.trim());
  if (fullChangelog) parts.push(fullChangelog);
  return `${parts.join("\n\n")}\n`;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const { HIGHLIGHTS, GENERATED, IMAGES } = process.env;
  process.stdout.write(
    releaseNotes({ highlights: HIGHLIGHTS, generated: GENERATED, images: IMAGES }),
  );
}
