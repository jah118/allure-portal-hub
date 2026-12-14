import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { runInNewContext as runInContext } from "node:vm";

const script = new URL("../../internal/gateway/web/viewer.js", import.meta.url);
const source = await readFile(script, "utf8");
// A filename lets coverage attribute the script to its file.
const runInNewContext = (code, context) =>
  runInContext(code, context, { filename: fileURLToPath(script) });

test("direct report follows history navigation and current test for normal and middle clicks", () => {
  const events = {};
  const location = { href: "https://reports.example/first/awesome/index.html" };
  const report = {
    contentWindow: { location },
    addEventListener: (name, fn) => {
      events[name] = fn;
    },
  };
  const direct = {
    href: "/first",
    addEventListener: (name, fn) => {
      events[name] = fn;
    },
  };
  runInNewContext(source, {
    URL,
    window: { location: { origin: "https://reports.example" } },
    document: { getElementById: (id) => (id === "report" ? report : direct) },
  });
  events.load();
  assert.equal(direct.href, location.href);
  location.href = "https://reports.example/older/awesome/index.html#test-one";
  events.load();
  assert.equal(direct.href, location.href);
  for (const event of ["click", "auxclick", "contextmenu"]) {
    location.href = `https://reports.example/older/awesome/index.html#${event}`;
    events[event]();
    assert.equal(direct.href, location.href);
  }
  const previous = direct.href;
  location.href = "https://other.example/report";
  events.load();
  assert.equal(direct.href, previous);
  Object.defineProperty(report, "contentWindow", {
    get: () => {
      throw new Error("frame unavailable");
    },
  });
  assert.doesNotThrow(events.click);
  assert.equal(direct.href, previous);
});
