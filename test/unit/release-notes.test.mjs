import assert from "node:assert/strict";
import { test } from "node:test";
import { changeGroup, releaseNotes } from "../../.github/scripts/release-notes.mjs";

const pr = (title) => `* ${title} by @someone in https://github.com/o/r/pull/1`;

test("changes are grouped by Conventional Commit type", () => {
  assert.equal(changeGroup(pr("feat: add X")), "feat");
  assert.equal(changeGroup(pr("perf(hub): faster Y")), "feat");
  assert.equal(changeGroup(pr("fix(publish): retry")), "fix");
  assert.equal(changeGroup(pr("docs: explain Z")), "docs");
  assert.equal(changeGroup(pr("ci(dependabot): ignore majors")), "internal");
  assert.equal(changeGroup(pr("build(deps-dev): bump a from 1 to 2")), "deps");
  assert.equal(changeGroup(pr("chore(deps): update b")), "deps");
  assert.equal(changeGroup(pr("feat(api)!: drop v1 routes")), "breaking");
  assert.equal(changeGroup(pr("Update README")), "other");
  assert.equal(changeGroup(pr("release: v1")), "other");
});

test("release notes put highlights first and the full changelog last", () => {
  const generated = [
    "## What's Changed",
    pr("build(deps): bump c"),
    pr("fix: repair B"),
    pr("feat: add A"),
    "",
    "## New Contributors",
    "* @someone made their first contribution in https://github.com/o/r/pull/1",
    "",
    "**Full Changelog**: https://github.com/o/r/compare/v1.0.0...v1.1.0",
  ].join("\n");
  const notes = releaseNotes({
    highlights: "Adds A.\n",
    generated,
    images: "## Container images\n\ndocker pull x",
  });
  assert.equal(
    notes,
    [
      "## Highlights\n\nAdds A.",
      `## What's Changed\n\n### ✨ Features\n\n${pr("feat: add A")}\n\n### 🐛 Fixes\n\n${pr("fix: repair B")}\n\n### ⬆️ Dependencies\n\n${pr("build(deps): bump c")}`,
      "## New Contributors\n* @someone made their first contribution in https://github.com/o/r/pull/1",
      "## Container images\n\ndocker pull x",
      "**Full Changelog**: https://github.com/o/r/compare/v1.0.0...v1.1.0\n",
    ].join("\n\n"),
  );
});

test("release notes skip empty sections", () => {
  const notes = releaseNotes({
    generated: "**Full Changelog**: https://github.com/o/r/compare/v1...v2",
    images: "## Container images",
  });
  assert.equal(
    notes,
    "## Container images\n\n**Full Changelog**: https://github.com/o/r/compare/v1...v2\n",
  );
});
