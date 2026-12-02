import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
test("catalog, booking, cancellation and accessible detail panel", async ({
  page,
}, testInfo) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "Make something happen." }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Mirrorless camera kit" }),
  ).toBeVisible();
  await page.screenshot({
    path: `test-results/catalog-${testInfo.project.name}.png`,
    fullPage: true,
  });
  const scan = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"])
    .analyze();
  expect(
    scan.violations.map((v) => ({
      id: v.id,
      nodes: v.nodes.map((n) => n.target),
    })),
  ).toEqual([]);
  await page
    .getByRole("button", { name: "View Mirrorless camera kit", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  const drawerScan = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
    .analyze();
  expect(
    drawerScan.violations.map((v) => ({
      id: v.id,
      nodes: v.nodes.map((n) => n.target),
    })),
  ).toEqual([]);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).not.toBeVisible();
  await page
    .getByRole("button", { name: "View Mirrorless camera kit", exact: true })
    .click();
  await page
    .getByRole("button", { name: "Confirm reservation", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText("Reserved.");
  const row = page
    .locator(".reservation")
    .filter({
      has: page.getByRole("heading", { name: "Mirrorless camera kit" }),
    })
    .first();
  await row.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(row.locator(".status")).toHaveText("cancelled");
  expect(errors).toEqual([]);
});
test("organizations share the UI with different approval rules", async ({
  page,
}, testInfo) => {
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "Mirrorless camera kit" }),
  ).toBeVisible();
  if (testInfo.project.name === "mobile")
    await page.getByRole("button", { name: "Open navigation" }).click();
  await page
    .getByLabel("Your organization")
    .selectOption("10000000-0000-0000-0000-000000000002");
  if (testInfo.project.name === "mobile")
    await page.getByRole("button", { name: "Close navigation" }).click();
  await expect(
    page.getByRole("heading", { name: "Backpacking tent" }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Mirrorless camera kit" }),
  ).not.toBeVisible();
  await page
    .getByRole("button", { name: "View Backpacking tent", exact: true })
    .click();
  await expect(page.getByText("Manager review", { exact: true })).toBeVisible();
  await page
    .getByRole("button", { name: "Confirm reservation", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText("Request sent.");
  await page
    .locator(".reservation")
    .filter({ has: page.getByRole("heading", { name: "Backpacking tent" }) })
    .first()
    .getByRole("button", { name: "Cancel", exact: true })
    .click();
});
