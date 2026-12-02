import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";
test("manager adds equipment and edits borrowing policy", async ({
  page,
}, info) => {
  await page.goto("/");
  await page.getByLabel("Demo identity").selectOption("manager");
  await expect(
    page.getByText("Equipment manager", { exact: true }),
  ).toBeAttached();
  const navigate = async (name: string) => {
    if (info.project.name === "mobile")
      await page.getByRole("button", { name: "Open navigation" }).click();
    await page.getByRole("button", { name, exact: true }).click();
  };
  await navigate("Inventory");
  await page.getByRole("button", { name: "Add item", exact: true }).click();
  const tag = "TEST-" + crypto.randomUUID().slice(0, 8);
  await page.getByLabel("Name", { exact: true }).fill("Browser test reflector");
  await page.getByLabel("Category", { exact: true }).fill("Accessories");
  await page.getByLabel("Tag", { exact: true }).fill(tag);
  await page
    .getByLabel("Location", { exact: true })
    .fill("Test equipment desk");
  await page
    .getByRole("button", { name: "Save equipment", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText("Inventory updated");
  const row = page.locator(".inventory-list article").filter({ hasText: tag });
  await row.getByRole("button", { name: "Edit", exact: true }).click();
  await page.getByLabel("Available for borrowing").uncheck();
  await page
    .getByRole("button", { name: "Save equipment", exact: true })
    .click();
  await expect(row.locator(".status")).toHaveText("Paused");
  await navigate("Settings");
  await expect(
    page.getByRole("heading", { name: "Borrowing rules" }),
  ).toBeVisible();
  const scan = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21aa"])
    .analyze();
  expect(scan.violations.map((v) => v.id)).toEqual([]);
  await page
    .getByRole("button", { name: "Save settings", exact: true })
    .click();
  await expect(page.getByRole("status")).toContainText(
    "Organization settings saved",
  );
});

test("manager approves, checks out and returns a real reservation", async ({
  page,
  request,
}, info) => {
  const org = "10000000-0000-0000-0000-000000000002";
  const result = await request.post(
    "http://127.0.0.1:8080/api/orgs/" + org + "/reservations",
    {
      headers: {
        "X-Demo-User": "borrower",
        "Idempotency-Key": crypto.randomUUID(),
      },
      data: {
        asset_id: "20000000-0000-0000-0000-000000000005",
        start: new Date(Date.now() - 15000).toISOString(),
        end: new Date(Date.now() + 1800000).toISOString(),
      },
    },
  );
  expect(result.status()).toBe(201);
  const reservation = await result.json();
  await page.goto("/");
  await page.getByLabel("Demo identity").selectOption("manager");
  if (info.project.name === "mobile")
    await page.getByRole("button", { name: "Open navigation" }).click();
  await page.getByLabel("Your organization").selectOption(org);
  await page.getByRole("button", { name: "Manage loans", exact: true }).click();
  const row = page.getByTestId("reservation-" + reservation.id);
  await expect(row).toBeVisible();
  await row.getByRole("button", { name: "Approve", exact: true }).click();
  await expect(row.locator(".status")).toHaveText("confirmed");
  await row.getByRole("button", { name: "Check out", exact: true }).click();
  await expect(row.locator(".status")).toHaveText("checked out");
  await row.getByRole("button", { name: "Record return", exact: true }).click();
  await expect(row.locator(".status")).toHaveText("returned");
});
