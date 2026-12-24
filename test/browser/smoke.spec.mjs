// Clicks through the main workflows as a user would. The API only prepares accounts and reports.
import { randomUUID } from "node:crypto";
import { confirm, expect, signIn, test } from "./fixtures.mjs";

const step = test.step;

// Saving a form reloads its page. The tests check the `checked` and `selected` attributes, which
// come from the server, because the controls already show the new value before it is saved.

const card = (page, { slug }) => page.getByRole("article").filter({ hasText: slug });

test.describe("Session", () => {
  // The API reference loads Scalar from a CDN; the test must not depend on it.
  test.use({ allowedErrors: ["Scalar is not defined"] });

  test("sign in, look around and sign out", async ({ visitor, portal }) => {
    const account = await portal.createDeveloper();
    const navigation = visitor.getByRole("navigation");
    await visitor.route("https://cdn.jsdelivr.net/**", (route) => route.abort());

    await step("The footer shows the running version", async () => {
      await visitor.goto("/");
      const footer = visitor.getByRole("contentinfo");
      await expect(footer).toContainText(/Allure Portal Hub (v\d|dev)/);
    });
    await step("A wrong password shows an error", async () => {
      await navigation.getByRole("link", { name: "Sign in" }).click();
      await signIn(visitor, { ...account, password: "not the password" });
      await expect(visitor.getByRole("alert")).toHaveText("Incorrect username or password");
    });
    await step("Sign in", async () => {
      await signIn(visitor, account);
      await expect(visitor.getByRole("heading", { name: "Administration" })).toBeVisible();
      await expect(navigation).toContainText(account.username);
    });
    await step("Visit Projects, API and Manage", async () => {
      await navigation.getByRole("link", { name: "Projects" }).click();
      await expect(visitor.getByRole("heading", { name: "Projects", level: 1 })).toBeVisible();
      await navigation.getByRole("link", { name: "API" }).click();
      await expect(visitor).toHaveTitle(/^API reference/);
      await navigation.getByRole("link", { name: "Manage" }).click();
      await expect(visitor.getByRole("heading", { name: "Administration" })).toBeVisible();
    });
    await step("Sign out", async () => {
      await navigation.getByRole("button", { name: "Sign out" }).click();
      await expect(navigation.getByRole("link", { name: "Manage" })).toBeHidden();
    });
    await step("Open a management page, which asks to sign in first", async () => {
      await visitor.goto("/admin/projects/new");
      await expect(visitor.getByRole("heading", { name: "Sign in" })).toBeVisible();
      await signIn(visitor, account);
      await expect(visitor.getByRole("heading", { name: "Create a project" })).toBeVisible();
    });
  });
});

test.describe("Project", () => {
  test("create, find, change, pause and delete", async ({ page, portal }) => {
    const project = { slug: portal.unique("checkout") };
    const name = `Checkout ${project.slug}`;
    const found = card(page, project);
    const search = async () => {
      await page.getByRole("link", { name: "Projects", exact: true }).click();
      await page.getByLabel("Search projects").fill(project.slug);
      await page.getByRole("button", { name: "Search" }).click();
    };
    const openSettings = async () => {
      await found.getByRole("link", { name: "View reports" }).click();
      // A paused project links to its settings twice.
      await page.getByRole("link", { name: "Settings" }).first().click();
    };
    const publishing = page.getByLabel("Allow CI to publish reports");
    const save = page.getByRole("button", { name: "Save settings" });
    let token;

    await step("Create a project", async () => {
      await page.goto("/");
      await page.getByRole("link", { name: "New project" }).click();
      await page.getByLabel("Project name").fill(name);
      await page.getByLabel("Project slug").fill(project.slug);
      await page.getByRole("button", { name: "Create project" }).click();
      await expect(page.getByRole("heading", { level: 1 })).toHaveText(`${name} settings`);
      token = await portal.createToken(project);
    });
    await step("Find it with search", async () => {
      await search();
      await expect(page.getByRole("heading", { level: 1 })).toHaveText("Projects 1");
      await expect(page.getByRole("article")).toHaveCount(1);
      await expect(found).toContainText("No published report on main");
    });
    await step("Change its settings and pause publishing", async () => {
      await openSettings();
      await page.getByLabel("Project name").fill(`Renamed ${project.slug}`);
      await page.getByLabel("Main branch").fill("trunk");
      await publishing.uncheck();
      await save.click();
      await expect(page.getByRole("heading", { name: `Renamed ${project.slug}` })).toBeVisible();
      await expect(publishing).not.toHaveAttribute("checked");
      expect(await portal.accepts(token)).toBe(false);
      await search();
      await expect(found).toContainText("No published report on trunk");
      await expect(found).toContainText("Publishing paused");
    });
    await step("Resume publishing", async () => {
      await openSettings();
      await publishing.check();
      await save.click();
      await expect(publishing).toHaveAttribute("checked");
      expect(await portal.accepts(token)).toBe(true);
      await search();
      await expect(found).not.toContainText("Publishing paused");
    });
    await step("Delete it", async () => {
      await openSettings();
      await page.getByText("Delete project", { exact: true }).click();
      const button = page.getByRole("button", { name: `Delete Renamed ${project.slug}` });
      await confirm(page, button, "and all its reports?");
      await expect(page.getByRole("heading", { name: "Administration" })).toBeVisible();
      await search();
      await expect(page.getByRole("heading", { name: "No matching projects" })).toBeVisible();
    });
  });
});

test.describe("Tokens", () => {
  test("create, publish, rotate and revoke", async ({ page, portal }) => {
    const project = await portal.createProject();
    const secret = page.getByRole("textbox", { name: "Token", exact: true });
    let first, second;

    await step("Create a token and see it once", async () => {
      await page.goto(`/admin/projects/${project.slug}`);
      await page.getByLabel("Token name").fill("Pipeline");
      await page.getByRole("button", { name: "Create token" }).click();
      first = await secret.inputValue();
      await page.getByRole("link", { name: "Back to project settings" }).click();
      await expect(page.getByText("Pipeline", { exact: true })).toBeVisible();
      expect(await page.content()).not.toContain(first);
    });
    await step("Publish a report with it", async () => {
      await portal.publish(first, { name: "First run" });
      await page.goto(`/p/${project.slug}`);
      await expect(page.getByRole("link", { name: "First run" })).toBeVisible();
    });
    await step("Rotate it; only the new token works", async () => {
      await page.getByRole("link", { name: "Settings" }).click();
      const rotate = page.getByRole("button", { name: "Rotate token Pipeline" });
      await confirm(page, rotate, "The current token will stop working.");
      second = await secret.inputValue();
      expect(await portal.accepts(second)).toBe(true);
      expect(await portal.accepts(first)).toBe(false);
    });
    await step("Revoke it; no token works", async () => {
      await page.getByRole("link", { name: "Back to project settings" }).click();
      await confirm(page, page.getByRole("button", { name: "Revoke" }), "Revoke token Pipeline?");
      await expect(page.getByText("No credentials yet.")).toBeVisible();
      expect(await portal.accepts(second)).toBe(false);
    });
  });
});

test.describe("Reports", () => {
  test("filter, open and delete", async ({ page, portal }) => {
    const branch = "feature/cart";
    const project = await portal.createProject();
    const token = await portal.createToken(project);
    await portal.publish(token, { name: "Main run" });
    for (const name of ["Cart run 1", "Cart run 2", "Cart run 3"])
      await portal.publish(token, { name, branch });
    const run = (name) => page.getByRole("row").filter({ hasText: name });

    await step("Filter by branch", async () => {
      await page.goto(`/p/${project.slug}`);
      await expect(run("Main run")).toBeVisible();
      await page.getByLabel("Branch name").selectOption(branch);
      await page.getByRole("button", { name: "Filter" }).click();
      await expect(run("Cart run")).toHaveCount(3);
      await expect(run("Main run")).toBeHidden();
    });
    await step("Open a report and go back", async () => {
      await page.getByRole("link", { name: "Cart run 1" }).click();
      const report = page.frameLocator("iframe");
      await expect(report.getByRole("heading", { name: "Overview" })).toBeVisible();
      await page.getByRole("link", { name: "Back to project" }).click();
      await expect(run("Cart run")).toHaveCount(3);
    });
    await step("Delete one report", async () => {
      const button = run("Cart run 1").getByRole("button", { name: "Delete" });
      await confirm(page, button, "Delete this report?");
      await expect(run("Cart run 1")).toContainText("Deleted");
      await expect(run("Cart run 2")).toContainText("1 passed");
      await expect(run("Cart run 2")).not.toContainText("Deleted");
    });
    await step("Delete all reports on the branch", async () => {
      await page.getByText("Delete all reports on this branch").click();
      const button = page.getByRole("button", { name: "Delete branch reports" });
      await confirm(page, button, `Delete all reports for branch ${branch}?`);
      await expect(run("Cart run").filter({ hasText: "Deleted" })).toHaveCount(3);
      await expect(run("Main run")).not.toContainText("Deleted");
    });
  });
});

test.describe("CI details", () => {
  test("show the results and links of a build", async ({ page, portal }) => {
    const repositoryUrl = "https://github.com/team/app";
    const build = "https://ci.example/build/7";
    const pull = `${repositoryUrl}/pull/12`;
    const project = await portal.createProject({ repositoryUrl });
    await portal.publish(await portal.createToken(project), {
      stats: { passed: 2, failed: 1, broken: 1, skipped: 1, total: 5 },
      ci: {
        pipelineRunUrl: build,
        pullRequest: { id: "12", url: pull },
        targetBranch: "release",
      },
    });
    const run = page.getByRole("row").filter({ hasText: "Nightly" });

    await step("The project card shows the latest results", async () => {
      await page.goto(`/?q=${project.slug}`);
      const found = card(page, project);
      await expect(found.getByText("failures", { exact: true })).toBeVisible();
      for (const text of ["5 tests", "2 passed", "1 failed · 1 broken", "1 skipped"])
        await expect(found).toContainText(text);
      await found.getByRole("link", { name: "View reports" }).click();
    });
    await step("The report history links to the build, pull request and branch", async () => {
      const links = {
        "CI build": build,
        "PR #12": pull,
        "View branch": `${repositoryUrl}/tree/main`,
      };
      for (const [name, url] of Object.entries(links))
        await expect(run.getByRole("link", { name })).toHaveAttribute("href", url);
      await expect(run).toContainText("→ release");
    });
  });
});

test.describe("People", () => {
  test("add, reset, promote and disable a person", async ({ page, visitor, portal }) => {
    const account = { username: portal.unique("dev"), password: randomUUID() };
    const people = visitor.getByRole("heading", { name: "People" });
    const signInForm = visitor.getByRole("heading", { name: "Sign in" });
    const user = page.locator("form", {
      has: page.locator(`input[name=username][value="${account.username}"]`),
    });
    const save = user.getByRole("button", { name: "Save user" });

    await step("Add a developer, who sees no People section", async () => {
      await page.goto("/admin");
      await page.getByText("Add a person").click();
      const form = page
        .locator("form")
        .filter({ has: page.getByRole("button", { name: "Add person" }) });
      await form.getByLabel("Username").fill(account.username);
      await form.getByLabel("Password").fill(account.password);
      await form.getByRole("button", { name: "Add person" }).click();
      await expect(user).toBeVisible();

      await visitor.goto("/admin");
      await signIn(visitor, account);
      await expect(visitor.getByRole("heading", { name: "Administration" })).toBeVisible();
      await expect(people).toBeHidden();
    });
    await step("Give them a project, which they can then manage", async () => {
      const project = await portal.createProject();
      const owner = page.getByLabel("Owner");
      await page.goto(`/admin/projects/${project.slug}`);
      await owner.selectOption(account.username);
      await page.getByRole("button", { name: "Save settings" }).click();
      const selected = owner.getByRole("option", { name: account.username });
      await expect(selected).toHaveAttribute("selected");
      await visitor.reload();
      await expect(card(visitor, project).getByRole("link", { name: "Manage" })).toBeVisible();
      await page.goto("/admin");
    });
    await step("Reset their password, which ends their session", async () => {
      account.password = randomUUID();
      await user.getByLabel("Reset password").fill(account.password);
      await save.click();
      await expect(user.getByLabel("Reset password")).toHaveValue("");
      await visitor.reload();
      await expect(signInForm).toBeVisible();
      await signIn(visitor, account);
      await expect(visitor.getByRole("heading", { name: "Administration" })).toBeVisible();
    });
    await step("Make them an administrator, who sees People", async () => {
      await user.getByLabel("Role").selectOption("Administrator");
      await save.click();
      const administrator = user.getByRole("option", { name: "Administrator" });
      await expect(administrator).toHaveAttribute("selected");
      await visitor.reload();
      await signIn(visitor, account);
      await expect(people).toBeVisible();
    });
    await step("Disable them; they are signed out and cannot sign in", async () => {
      await user.getByLabel("Enabled").uncheck();
      await save.click();
      await expect(user.getByLabel("Enabled")).not.toHaveAttribute("checked");
      await visitor.reload();
      await expect(signInForm).toBeVisible();
      await signIn(visitor, account);
      await expect(visitor.getByRole("alert")).toHaveText("Incorrect username or password");
    });
  });
});

test.describe("Shared token", () => {
  // The hub has one shared token, so repeat this test with --workers=1.
  test("create, replace and revoke", async ({ page, portal }) => {
    const secret = page.getByRole("textbox", { name: "Token", exact: true });
    const back = page.getByRole("link", { name: "Back to administration" });
    let first, second;

    await step("Create it", async () => {
      await page.goto("/admin");
      await page.getByRole("button", { name: "Create shared token" }).click();
      first = await secret.inputValue();
      expect(await portal.accepts(first)).toBe(true);
    });
    await step("Replace it; only the new token works", async () => {
      await back.click();
      await expect(page.getByText("A token is active.")).toBeVisible();
      const replace = page.getByRole("button", { name: "Replace shared token" });
      await confirm(page, replace, "Replace the shared token?");
      second = await secret.inputValue();
      expect(await portal.accepts(second)).toBe(true);
      expect(await portal.accepts(first)).toBe(false);
    });
    await step("Publish with it, which creates the project", async () => {
      const project = { slug: portal.unique("team-app") };
      await portal.publish(second, { repo: project.slug });
      await back.click();
      await expect(card(page, project)).toContainText("1 report · Unclaimed");
    });
    await step("Revoke it; no token works", async () => {
      const revoke = page.getByRole("button", { name: "Revoke" });
      await confirm(page, revoke, "Revoke the shared token?");
      await expect(page.getByText("No token is active.")).toBeVisible();
      expect(await portal.accepts(second)).toBe(false);
    });
  });
});

test.describe("Visitor", () => {
  // The hub allows five such projects a minute, so repeat this test at most five times.
  test("create a project that an administrator adopts", async ({ page, visitor, portal }) => {
    const project = { slug: portal.unique("open") };

    await step("A visitor creates a project and sees its token", async () => {
      await visitor.goto("/");
      await visitor.getByRole("link", { name: "New project" }).click();
      await visitor.getByLabel("Project name").fill(`Open ${project.slug}`);
      await visitor.getByLabel("Project slug").fill(project.slug);
      await visitor.getByRole("button", { name: "Create project" }).click();
      const token = await visitor.getByRole("textbox", { name: "Token", exact: true }).inputValue();
      expect(await portal.accepts(token)).toBe(true);
      await expect(visitor.getByRole("heading", { name: "Set up CI" })).toBeVisible();
      await visitor.getByRole("link", { name: "Open project" }).click();
      await expect(visitor.getByText("Created without an account")).toBeVisible();
    });
    await step("An administrator adopts it", async () => {
      await page.goto("/admin");
      await expect(card(page, project)).toContainText("Unclaimed");
      await card(page, project).getByRole("button", { name: "Adopt" }).click();
      await expect(page.getByRole("heading", { name: `Open ${project.slug}` })).toBeVisible();
      await visitor.reload();
      await expect(visitor.getByText("Owned by admin")).toBeVisible();
    });
  });
});
