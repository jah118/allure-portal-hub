import { randomUUID } from "node:crypto";
import { test as base, expect } from "@playwright/test";

export { expect };

// `page` is the administrator's browser; `visitor` is a second, signed-out one.
export const test = base.extend({
  baseURL: async ({}, use) => use(process.env.HUB_PORTAL_URL),
  storageState: async ({}, use) => use(process.env.HUB_ADMIN_SESSION),

  // Uncaught page errors a test expects.
  allowedErrors: [[], { option: true }],

  // Fails the test on any other uncaught error, or on content the page's security policy blocked.
  watch: async ({ allowedErrors }, use) => {
    const errors = [];
    await use(async (context, run) => {
      context.on("weberror", (event) => {
        const { message } = event.error();
        if (!allowedErrors.includes(message)) errors.push(message);
      });
      context.on("console", (message) => {
        if (message.text().includes("Content Security Policy")) errors.push(message.text());
      });
      await run();
      // Playwright only keeps a trace if the test has failed before that browser context closes,
      // so the first one to close reports the errors of both.
      expect.soft(errors.splice(0), "uncaught page errors and CSP violations").toEqual([]);
    });
  },
  context: async ({ context, watch }, use) => watch(context, () => use(context)),
  visitor: async ({ browser, watch }, use) => {
    const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
    const page = await context.newPage();
    await watch(context, () => use(page));
    await context.close();
  },

  portal: async ({ playwright, baseURL, storageState }, use) => {
    const session = await playwright.request.newContext({ baseURL, storageState });
    const publisher = await playwright.request.newContext({ baseURL: process.env.HUB_REPORTS_URL });
    const { csrf } = await (await session.get("/api/v1/session")).json();
    const admin = async (method, path, data) => {
      const headers = { "X-CSRF-Token": csrf, "Content-Type": "application/json" };
      const response = await session.fetch(`/api/v1/admin/${path}`, { method, data, headers });
      expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBe(true);
      return response.json();
    };

    await use({
      // Tests share one hub, so every test uses its own names.
      unique: (name) => `${name}-${randomUUID().slice(0, 8)}`,

      async createProject(fields = {}) {
        const slug = this.unique("project");
        return admin("POST", "projects", { slug, name: `Name of ${slug}`, ...fields });
      },
      async createToken({ slug }) {
        return (await admin("POST", `projects/${slug}/tokens`, { name: "CI" })).token;
      },
      async createDeveloper(name = "dev") {
        const account = { username: this.unique(name), password: randomUUID() };
        const user = await admin("POST", "users", { ...account, role: "developer", enabled: true });
        return { ...user, ...account };
      },
      deleteReport: ({ slug }, id) => admin("DELETE", `projects/${slug}/reports/${id}`),

      // Publishes a two-page report the way the Allure CLI does and returns its ID.
      async publish(token, { repo, branch = "main", name = "Nightly", stats, ci } = {}) {
        const id = randomUUID();
        const send = async (method, path, data) => {
          const headers = { Authorization: `Bearer ${token}` };
          const response = await publisher.fetch(`/api/reports${path}`, { method, headers, data });
          expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBe(true);
        };
        await send("POST", "", { repo, reportUuid: id, branch, reportName: name });
        const files = {
          "index.html": `<!doctype html><h1>Overview</h1><a href="/${id}/details.html">Details</a>`,
          "details.html": "<!doctype html><h1>Test details</h1>",
          "summary.json": JSON.stringify({ stats: stats ?? { passed: 1, total: 1 }, ci }),
        };
        for (const [path, body] of Object.entries(files))
          await send("PUT", `/${id}/files?path=${path}`, Buffer.from(body));
        const url = `${process.env.HUB_REPORTS_URL}/${id}`;
        const historyPoint = { uuid: id, name, timestamp: Date.now(), known: {}, metrics: {}, url };
        await send("POST", `/${id}/complete`, { historyPoint });
        return id;
      },
      // Whether the hub still accepts a publishing token.
      async accepts(token) {
        const headers = { Authorization: `Bearer ${token}` };
        const response = await publisher.get("/api/history?repo=any&branch=main", { headers });
        expect([200, 401]).toContain(response.status());
        return response.ok();
      },
    });
    await session.dispose();
    await publisher.dispose();
  },
});

export async function signIn(page, { username, password }) {
  await page.getByLabel("Username").fill(username);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
}

// Clicks a button that asks for confirmation and answers it.
export async function confirm(page, button, question, answer = "accept") {
  const asked = page.waitForEvent("dialog", { timeout: 5000 }).then(async (dialog) => {
    await dialog[answer]();
    return dialog.message();
  });
  const [message] = await Promise.all([asked, button.click()]);
  expect(message).toContain(question);
}
