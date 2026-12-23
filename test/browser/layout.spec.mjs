import { expect, test } from "./fixtures.mjs";

// The longest names the hub accepts, without a space to wrap at.
const name = "LongProjectName".repeat(14).slice(0, 200);
const branch = `feature/${"long-branch-name-".repeat(15)}`.slice(0, 250);

for (const width of [375, 1280]) {
  test(`long names fit a ${width}px wide page`, async ({ page, visitor, portal }) => {
    const project = await portal.createProject({ name, defaultBranch: branch });
    const id = await portal.publish(await portal.createToken(project), { branch, name });
    // Soft, so one run lists every page that is too wide.
    const fits = (target, label) =>
      test.step(label, async () => {
        const [content, viewport] = await target.evaluate(() => {
          const { scrollWidth, clientWidth } = document.documentElement;
          return [scrollWidth, clientWidth];
        });
        expect.soft(content, `${label}: content width`).toBeLessThanOrEqual(viewport);
      });

    for (const target of [page, visitor]) await target.setViewportSize({ width, height: 800 });
    await page.goto(`/?q=${project.slug}`);
    await expect(page.getByRole("article")).toHaveCount(1);
    await fits(page, "Home");

    await page.goto(`/p/${project.slug}`);
    await fits(page, "Project");
    await page.getByText("Switch project").click();
    await expect(page.getByLabel("Find a project")).toBeVisible();
    await fits(page, "Project switcher");
    await page.goto(`/p/${project.slug}?branch=${encodeURIComponent(branch)}`);
    await page.getByText("Delete all reports on this branch").click();
    await expect(page.getByRole("button", { name: "Delete branch reports" })).toBeVisible();
    await fits(page, "Project filtered by branch");

    await page.goto(`/admin/projects/${project.slug}`);
    await page.getByText("Delete project", { exact: true }).click();
    await expect(page.getByRole("button", { name: `Delete ${name}` })).toBeVisible();
    await fits(page, "Settings");

    await page.goto("/admin");
    await expect(page.getByRole("article").filter({ hasText: project.slug })).toBeVisible();
    await fits(page, "Administration");

    await page.goto(`${process.env.HUB_REPORTS_URL}/-/view/${id}`);
    await expect(page.getByText(branch)).toBeVisible();
    await fits(page, "Report viewer");

    await visitor.goto("/login");
    await expect(visitor.getByRole("heading", { name: "Welcome back." })).toBeVisible();
    await fits(visitor, "Sign-in");
  });
}
