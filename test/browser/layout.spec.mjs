import { expect, signIn, test } from "./fixtures.mjs";

// The longest names the hub accepts, without a space to wrap at.
const name = "LongProjectName".repeat(14).slice(0, 200);
const branch = `feature/${"long-branch-name-".repeat(15)}`.slice(0, 250);
const username = "LongUserName".repeat(5).slice(0, 55);
const height = 800;

// 768 is just above the breakpoint, where the desktop layout has the least room.
for (const width of [320, 375, 768, 1280]) {
  test(`long names fit a ${width}px wide page`, async ({ page, visitor, portal }) => {
    const owner = await portal.createDeveloper(username);
    const project = await portal.createProject({ name, defaultBranch: branch, ownerId: owner.id });
    const id = await portal.publish(await portal.createToken(project), { branch, name });
    const card = (target) => target.getByRole("article").filter({ hasText: project.slug });

    // Opens every collapsed section, then compares the widths of the page and the window.
    // Soft, so one run lists every page that is too wide.
    const fits = (label, content) =>
      test.step(label, async () => {
        await expect(content).toBeVisible();
        const [actual, available] = await content.page().evaluate(() => {
          for (const section of document.querySelectorAll("details")) section.open = true;
          const { scrollWidth, clientWidth } = document.documentElement;
          return [scrollWidth, clientWidth];
        });
        expect.soft(actual, `${label}: content width`).toBeLessThanOrEqual(available);
      });

    for (const target of [page, visitor]) await target.setViewportSize({ width, height });
    await page.goto(`/?q=${project.slug}`);
    await fits("Home", card(page));
    await page.goto(`/p/${project.slug}`);
    await fits("Project", page.getByRole("table"));
    await page.goto(`/p/${project.slug}?branch=${encodeURIComponent(branch)}`);
    await fits("Project filtered by branch", page.getByText("Delete all reports on this branch"));

    await page.goto(`/admin/projects/${project.slug}`);
    await page.getByLabel("Token name").fill("t".repeat(100));
    await page.getByRole("button", { name: "Create token" }).click();
    await fits("New token", page.getByRole("heading", { name: "Your CI token" }));
    await page.getByRole("link", { name: "Back to project settings" }).click();
    await fits("Settings", page.getByText("Delete project", { exact: true }));
    await page.goto("/admin/projects/new");
    await fits("Create a project", page.getByRole("heading", { name: "Create a project" }));
    await page.goto("/admin");
    await fits("Administration", card(page));

    await page.goto(`${process.env.HUB_REPORTS_URL}/-/view/${id}`);
    await fits("Report viewer", page.getByText(branch));
    const report = await page.locator("iframe").boundingBox();
    expect.soft(report.y + report.height, "bottom of the report").toBeCloseTo(height, 0);

    await visitor.goto("/admin");
    await fits("Sign-in", visitor.getByRole("heading", { name: "Welcome back." }));
    await signIn(visitor, owner);
    await fits("Administration of a developer", card(visitor));
  });
}
