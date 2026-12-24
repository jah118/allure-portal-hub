import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { runInNewContext as runInContext } from "node:vm";

const script = new URL("../../internal/portal/web/static/page.js", import.meta.url);
const source = await readFile(script, "utf8");
// A filename lets coverage attribute the script to its file.
const runInNewContext = (code, context) =>
  runInContext(code, context, { filename: fileURLToPath(script) });

test("project switcher filters name and slug and Escape returns focus", () => {
  const options = [
    { textContent: "Payments payments-api" },
    { textContent: "Checkout checkout-web" },
  ];
  const handlers = {};
  const search = {
    hidden: true,
    value: "",
    addEventListener: (event, fn) => {
      handlers[event] = fn;
    },
  };
  const empty = { hidden: true };
  let focused = false;
  const switcher = {
    open: true,
    querySelector: (selector) =>
      selector === "[data-project-search]"
        ? search
        : selector === "[data-project-empty]"
          ? empty
          : {
              focus: () => {
                focused = true;
              },
            },
    querySelectorAll: () => options,
    addEventListener: (event, fn) => {
      handlers[event] = fn;
    },
  };
  runInNewContext(source, {
    document: {
      addEventListener: () => {},
      getElementById: () => null,
      querySelectorAll: (selector) => (selector === "[data-project-switcher]" ? [switcher] : []),
    },
  });
  assert.equal(search.hidden, false);
  for (const query of ["PAYMENTS", "payments-api"]) {
    search.value = query;
    handlers.input();
    assert.equal(options[0].hidden, false);
    assert.equal(options[1].hidden, true);
    assert.equal(empty.hidden, true);
  }
  search.value = "missing";
  handlers.input();
  assert.equal(empty.hidden, false);
  search.value = "";
  handlers.input();
  assert.ok(options.every((option) => !option.hidden));
  assert.equal(empty.hidden, true);
  search.value = "payments";
  handlers.input();
  let prevented = false;
  handlers.keydown({
    key: "Escape",
    preventDefault: () => {
      prevented = true;
    },
  });
  // Simulate the browser clearing a search input unless the key's default was prevented.
  if (!prevented) search.value = "";
  assert.equal(switcher.open, false);
  switcher.open = true;
  assert.equal(search.value, "payments");
  assert.equal(options[0].hidden, false);
  assert.equal(options[1].hidden, true);
  assert.equal(focused, true);
});

test("muted text and badges have readable contrast on their backgrounds", async () => {
  const css = await readFile(
    new URL("../../internal/portal/web/static/style.css", import.meta.url),
    "utf8",
  );
  const color = (name) => css.match(new RegExp(`--${name}:\\s*(#[a-f0-9]+)`, "i"))[1];
  const luminance = (hex) => {
    if (hex.length === 4) hex = "#" + [...hex.slice(1)].map((v) => v + v).join("");
    const channels = hex
      .slice(1)
      .match(/../g)
      .map((v) => parseInt(v, 16) / 255)
      .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
    return channels.reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i], 0);
  };
  const readable = (label, text, background) => {
    const a = luminance(text),
      b = luminance(background);
    const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    assert.ok(ratio >= 4.5, `${label} on ${background}: ${ratio.toFixed(2)}:1`);
  };
  for (const background of [color("bg"), color("paper"), "#fafbfe"])
    readable("Muted text", color("muted"), background);
  const badges = [
    ...css.matchAll(/^(\.badge[^{:]*) \{[^}]*background: ([^;]+);\s*color: ([^;]+);/gm),
  ];
  assert.equal(badges.length, 4, "every badge style is checked");
  for (const [, selector, background, text] of badges)
    readable(
      selector,
      text.replace(/var\(--(\w+)\)/, (_, name) => color(name)),
      background,
    );
});

test("destructive forms submit only after confirmation; ordinary saves need none", () => {
  for (const [message, accepted, prevented] of [
    ["Revoke token?", false, true],
    ["Delete project?", true, false],
    ["", false, false],
  ]) {
    let handler,
      cancelled = false,
      prompts = 0;
    runInNewContext(source, {
      document: {
        addEventListener: (type, fn) => {
          if (type === "submit") handler = fn;
        },
        getElementById: () => null,
        querySelectorAll: () => [],
      },
      window: {
        confirm: (text) => {
          assert.equal(text, message);
          prompts++;
          return accepted;
        },
      },
    });
    handler({
      target: { dataset: { confirm: message } },
      preventDefault: () => {
        cancelled = true;
      },
    });
    assert.equal(cancelled, prevented);
    assert.equal(prompts, message ? 1 : 0);
  }
});

test("pending project cards retry failures and disappear only after deletion completes", async () => {
  const replies = [new Error("offline"), { status: 500 }, { status: 200 }, { status: 404 }];
  const timers = [];
  let removed = false;
  const card = {
    dataset: { deleting: "sample" },
    remove: () => {
      removed = true;
    },
  };
  runInNewContext(source, {
    document: {
      addEventListener: () => {},
      getElementById: () => null,
      querySelectorAll: (selector) => (selector === "[data-deleting]" ? [card] : []),
    },
    setTimeout: (fn, delay) => {
      assert.equal(delay, 3000);
      timers.push(fn);
    },
    fetch: async (url) => {
      assert.equal(url, "/api/v1/projects/sample");
      const response = replies.shift();
      if (response instanceof Error) throw response;
      return response;
    },
  });
  for (let i = 0; i < 4; i++) {
    assert.equal(timers.length, 1);
    await timers.shift()();
    assert.equal(removed, i === 3);
  }
  assert.equal(timers.length, 0);
});

test("Latest opens an error dialog without leaving the page, and navigates on success", async () => {
  const href = "http://portal.example/p/one/latest?branch=feature%2Fplus%2Band%26equals%3D1";
  const api = "/api/v1/projects/one/latest?branch=feature%2Fplus%2Band%26equals%3D1";
  for (const scenario of ["missing", "available", "network failure", "invalid response"]) {
    const handlers = {};
    const paragraph = { textContent: "" };
    let opens = 0,
      navigated,
      prevented = false;
    const dialog = {
      open: false,
      querySelector: () => paragraph,
      showModal: () => {
        opens++;
      },
    };
    runInNewContext(source, {
      document: {
        addEventListener: (type, fn) => {
          handlers[type] = fn;
        },
        getElementById: () => dialog,
        querySelectorAll: () => [],
      },
      window: {
        location: {
          assign: (url) => {
            navigated = url;
          },
        },
      },
      fetch: async (url, options) => {
        assert.equal(url, api);
        assert.equal(options.headers.Accept, "application/json");
        if (scenario === "network failure") throw new Error("offline");
        return {
          ok: scenario === "available",
          json: async () => {
            if (scenario === "invalid response") throw new SyntaxError("not JSON");
            return scenario === "available"
              ? { url: "http://reports.example/report-one" }
              : { error: "no published report for this branch" };
          },
        };
      },
    });
    await handlers.click({
      target: { closest: () => ({ href, dataset: { latest: api } }) },
      button: 0,
      preventDefault: () => {
        prevented = true;
      },
    });
    assert.ok(prevented);
    assert.equal(opens, scenario === "available" ? 0 : 1);
    assert.equal(
      navigated,
      scenario === "available" ? "http://reports.example/report-one" : undefined,
    );
    if (scenario !== "available")
      assert.equal(
        paragraph.textContent,
        scenario === "missing"
          ? "no published report for this branch"
          : "Could not open the latest report. Please try again.",
      );
  }
});

test("direct HTML error feedback becomes a modal; modified link clicks keep browser behavior", async () => {
  let closes = 0,
    opens = 0,
    handler;
  runInNewContext(source, {
    document: {
      addEventListener: (type, fn) => {
        if (type === "click") handler = fn;
      },
      getElementById: () => ({
        open: true,
        close: () => {
          closes++;
        },
        showModal: () => {
          opens++;
        },
      }),
      querySelectorAll: () => [],
    },
    fetch: () => assert.fail("modified clicks should not fetch"),
  });
  assert.equal(closes, 1);
  assert.equal(opens, 1);
  for (const modifier of [
    { ctrlKey: true },
    { metaKey: true },
    { shiftKey: true },
    { altKey: true },
    { button: 1 },
  ]) {
    await handler({
      target: { closest: () => ({ href: "/p/one/latest" }) },
      button: 0,
      ...modifier,
      preventDefault: () => assert.fail("modified clicks should keep browser behavior"),
    });
  }
});

test("project slug pattern rejects invalid input with HTML Unicode-set semantics", async () => {
  const html = await readFile(
    new URL("../../internal/portal/web/templates/edit.html", import.meta.url),
    "utf8",
  );
  const input = html.match(/<input [^>]*name="slug"[^>]*>/)[0];
  assert.match(input, /aria-describedby="slug-help"/);
  assert.match(html, /id="slug-help" aria-live="polite"/);
  const pattern = new RegExp(`^(?:${input.match(/pattern="([^"]+)"/)[1]})$`, "v");
  for (const value of ["checkout-api", "a", "a".repeat(63)]) assert.ok(pattern.test(value));
  for (const value of ["INVALID slug!", "-first", "a".repeat(64), ""])
    assert.equal(pattern.test(value), false);
});
