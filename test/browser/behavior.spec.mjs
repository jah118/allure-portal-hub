// Behavior only a real browser shows, beyond the workflows in smoke.spec.mjs.
import { confirm, expect, signIn, test } from "./fixtures.mjs";

test("an invalid slug shows its hint and blocks submission", async ({ page }, info) => {
  const hint = page.getByText("Use 1–63 lowercase letters");
  const slug = page.getByLabel("Project slug");
  await page.goto("/admin/projects/new");
  await page.getByLabel("Project name").fill("Never created");
  await expect(hint).toBeHidden();
  await slug.fill("Not a slug");
  try {
    await expect(hint).toBeVisible();
  } catch (error) {
    // This form contains only fixed test data. Capture the slug field, never the session or token views.
    const field = slug.locator("..");
    const body = await field.screenshot({ timeout: 2000 }).catch(() => undefined);
    if (body) await info.attach("Public slug field", { body, contentType: "image/png" });
    throw error;
  }

  await page.getByRole("button", { name: "Create project" }).click();
  // A blocked submission focuses the invalid field; a sent one would replace the page.
  await expect(slug).toBeFocused();
  await expect(page).toHaveURL("/admin/projects/new");
  await slug.fill("a-slug");
  await expect(hint).toBeHidden();
});

test("dismissing the confirmation keeps the token", async ({ page, portal }) => {
  const project = await portal.createProject();
  const token = await portal.createToken(project);
  await page.goto(`/admin/projects/${project.slug}`);
  const revoke = page.getByRole("button", { name: "Revoke" });
  await confirm(page, revoke, "Revoke token CI?", "dismiss");
  await page.reload();
  await expect(revoke).toBeVisible();
  expect(await portal.accepts(token)).toBe(true);
});

test("the CI guide starts with the project's forge and copies its step", async ({
  page,
  context,
  portal,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const project = await portal.createProject({ repositoryUrl: "https://gitlab.com/team/app" });
  // Strict locators also prove that only one CI shows at a time.
  const step = page.locator("pre:visible");
  await page.goto(`/p/${project.slug}`);
  await page.getByRole("link", { name: "Set up CI" }).click();
  await expect(page.getByRole("radio", { name: "GitLab" })).toBeChecked();
  await expect(step).toContainText("stage: .post");

  // The corner of the first tab must not reach another tab's hidden radio button.
  await page.getByText("GitHub", { exact: true }).click({ position: { x: 8, y: 8 } });
  await expect(step).toContainText("uses: jah118/allure-portal-hub@");
  await page.getByText("Woodpecker", { exact: true }).click();
  await expect(step).toContainText("from_secret: allure_token");
  await page.getByRole("button", { name: "Copy" }).click();
  await expect(page.getByRole("button", { name: "Copied" })).toBeVisible();
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  // Windows stores copied text with its own line endings.
  expect(copied.replaceAll("\r\n", "\n")).toBe(await step.textContent());
});

test("deleting the last project shows the empty state", async ({ visitor, portal }) => {
  // Administrators see every project, so only a developer can run out of them.
  const developer = await portal.createDeveloper();
  const { name } = await portal.createProject({ ownerId: developer.id });
  const project = visitor.getByRole("article");
  const empty = visitor.getByText("No projects to manage yet.");
  await visitor.goto("/admin");
  await signIn(visitor, developer);
  await expect(project).toContainText(name);
  await expect(empty).toBeHidden();

  await project.getByRole("link", { name: "Manage" }).click();
  await visitor.getByText("Delete project", { exact: true }).click();
  await confirm(visitor, visitor.getByRole("button", { name: `Delete ${name}` }), name);
  // No reload: the page notices when background cleanup has finished.
  await expect(empty).toBeVisible({ timeout: 25_000 });
  await expect(project).toBeHidden();
});

test("the project switcher filters, closes and keeps its filter", async ({ page, portal }) => {
  const current = await portal.createProject();
  const other = await portal.createProject();
  const toggle = page.getByText("Switch project");
  const search = page.getByLabel("Find a project");
  const option = ({ name }) => page.getByRole("link", { name });
  await page.goto(`/p/${current.slug}`);
  await toggle.click();
  await expect(option(current)).toBeVisible();
  await search.fill(other.slug.toUpperCase());
  await expect(option(other)).toBeVisible();
  await expect(option(current)).toBeHidden();

  await search.press("Escape");
  await expect(search).toBeHidden();
  await expect(toggle).toBeFocused();

  await toggle.press("Enter");
  await expect(search).toHaveValue(other.slug.toUpperCase());
  await expect(option(current)).toBeHidden();
  await search.fill("no such project");
  await expect(page.getByText("No projects found.")).toBeVisible();
});

test("Latest opens the newest report of the chosen branch", async ({ page, context, portal }) => {
  const branch = "feature/a&b";
  const project = await portal.createProject();
  const token = await portal.createToken(project);
  await portal.publish(token, { branch });
  const newest = await portal.publish(token, { branch });
  await portal.publish(token);
  const viewer = `${process.env.HUB_REPORTS_URL}/-/view/${newest}`;
  const latest = page.getByRole("link", { name: `Latest on ${branch}` });
  await page.goto(`/p/${project.slug}?branch=${encodeURIComponent(branch)}`);

  // Ctrl or Cmd still opens a new tab, although the page handles ordinary clicks itself.
  const tab = context.waitForEvent("page");
  await latest.click({ modifiers: ["ControlOrMeta"] });
  await expect(await tab).toHaveURL(viewer);

  await latest.click();
  await expect(page).toHaveURL(viewer);
  await expect(
    page.frameLocator("iframe").getByRole("heading", { name: "Overview" }),
  ).toBeVisible();
});

test("a missing latest report opens a modal", async ({ page, portal }) => {
  const project = await portal.createProject();
  const id = await portal.publish(await portal.createToken(project));
  // Only showModal() makes a dialog match :modal and block the page behind it.
  const modal = page.locator("dialog:modal");
  await page.goto(`/p/${project.slug}`);
  await portal.deleteReport(project, id);
  await page.getByRole("link", { name: "Latest on main" }).click();
  await expect(modal).toContainText("no published report for this branch");
  await expect(page).toHaveURL(`/p/${project.slug}`);
  await modal.getByRole("button", { name: "Close" }).click();
  await expect(modal).toBeHidden();

  // A bookmarked link gets the same modal from the server.
  await page.goto(`/p/${project.slug}/latest`);
  await expect(modal).toContainText("no published report for this branch");
});

test("the viewer follows navigation inside the report", async ({ page, portal }) => {
  const branch = "feature/a&b";
  const project = await portal.createProject();
  const id = await portal.publish(await portal.createToken(project), { branch });
  const report = page.frameLocator("iframe");
  const direct = page.getByRole("link", { name: "Open report directly" });
  const reports = process.env.HUB_REPORTS_URL;
  await page.goto(`${reports}/-/view/${id}`);
  await report.getByRole("link", { name: "Details" }).click();
  await expect(report.getByRole("heading", { name: "Test details" })).toBeVisible();
  await expect(direct).toHaveAttribute("href", `${reports}/${id}/details.html`);

  await page.getByRole("link", { name: "Back to project" }).click();
  await expect(page.getByRole("heading", { name: project.name })).toBeVisible();
  await expect(page.getByLabel("Branch name")).toHaveValue(branch);
});
