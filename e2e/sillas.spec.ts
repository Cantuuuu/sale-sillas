import { mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type FrameLocator, type Locator, type Page, test } from "@playwright/test";
import {
  expectFits,
  openCustomerScreen,
  openMerchantScreen,
  openTeamScreen,
  payAsTeam,
} from "./sale";

const shotsDirectory = fileURLToPath(new URL("../scratch/shots", import.meta.url));

async function keepOneActive(button: Locator) {
  while (await button.count()) {
    const count = await button.count();
    if (count === 1) return;
    await button.last().click();
    await expect(button).toHaveCount(count - 1);
  }
}

async function ensureCatalog(settings: FrameLocator) {
  await ensureStaff(settings);
  await ensureService(settings);
}

async function waitForCatalog(settings: FrameLocator) {
  await expect(settings.getByRole("list", { name: "Personas" })).toHaveAttribute(
    "aria-busy",
    "false",
  );
  await expect(settings.getByRole("list", { name: "Servicios y extras" })).toHaveAttribute(
    "aria-busy",
    "false",
  );
}

async function ensureStaff(settings: FrameLocator) {
  const list = settings.getByRole("list", { name: "Personas" });
  const active = list.getByRole("button", { name: "Desactivar Beto", exact: true });
  await keepOneActive(active);
  if (!(await active.count())) {
    await settings.getByLabel("Apodo", { exact: true }).fill("Beto");
    await settings.getByLabel("Comisión (%)", { exact: true }).fill("50");
    await settings.getByRole("button", { name: "Agregar persona" }).click();
    await expect(active).toHaveCount(1);
    return;
  }
  const row = list
    .locator('li:has(button[data-action="deactivate"])')
    .filter({ hasText: /^Beto ·/ });
  await row.getByRole("button", { name: "Editar Beto", exact: true }).click();
  await row.getByLabel("Apodo de Beto", { exact: true }).fill("Beto");
  await row.getByLabel("Comisión de Beto (%)", { exact: true }).fill("50");
  await row.getByRole("button", { name: "Guardar", exact: true }).click();
  await expect(row).toContainText("Beto · 50%");
}

async function ensureService(settings: FrameLocator) {
  const list = settings.getByRole("list", { name: "Servicios y extras" });
  const active = list.getByRole("button", { name: "Desactivar Corte", exact: true });
  await keepOneActive(active);
  if (!(await active.count())) {
    await settings.getByLabel("Nombre", { exact: true }).fill("Corte");
    await settings.getByLabel("Precio en pesos", { exact: true }).fill("180");
    await settings.getByRole("button", { name: "Agregar opción" }).click();
    await expect(active).toHaveCount(1);
    return;
  }
  const row = list
    .locator('li:has(button[data-action="deactivate"])')
    .filter({ hasText: /^Corte ·/ });
  await row.getByRole("button", { name: "Editar Corte", exact: true }).click();
  await row.getByLabel("Nombre de Corte", { exact: true }).fill("Corte");
  await row.getByLabel("Precio de Corte en pesos", { exact: true }).fill("180");
  await row.getByLabel("Tipo de Corte", { exact: true }).selectOption("service");
  await row.getByRole("button", { name: "Guardar", exact: true }).click();
  await expect(row).toContainText("$180.00");
}

async function captureScreen(page: Page, name: string) {
  const url = await page.locator("iframe").getAttribute("src");
  await page.goto(String(url));
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 844 });
    await page.screenshot({
      path: resolve(shotsDirectory, `${name}-${width}.png`),
      fullPage: true,
    });
  }
}

test("the owner adds Beto and Corte, then the team gets paid", async ({ page, browser }) => {
  await mkdir(shotsDirectory, { recursive: true });
  const owner = await browser.newPage();
  const settings = await openMerchantScreen(owner, "sillas");
  await waitForCatalog(settings);
  const nickname = "Beto";
  const serviceName = "Corte";

  await ensureCatalog(settings);

  const merchantCapture = await browser.newPage();
  const merchantSettings = await openMerchantScreen(merchantCapture, "sillas");
  await waitForCatalog(merchantSettings);
  await expect(
    merchantCapture
      .frameLocator("iframe")
      .getByRole("list", { name: "Servicios y extras" })
      .getByRole("button", { name: "Desactivar Corte", exact: true }),
  ).toBeVisible();
  await captureScreen(merchantCapture, "merchant");
  await merchantCapture.close();

  const teamCapture = await browser.newPage();
  const teamScreen = await openTeamScreen(teamCapture, "sillas");
  await expect(teamScreen.locator("#total")).toHaveText("$180.00");
  await captureScreen(teamCapture, "team");
  await teamCapture.close();

  const customerCapture = await browser.newPage();
  const customerScreen = await openCustomerScreen(customerCapture, "sillas");
  await expect(
    customerScreen.getByText("Esta pantalla todavía no está lista para quien paga."),
  ).toBeVisible();
  await captureScreen(customerCapture, "customer");
  await customerCapture.close();

  const team = await openTeamScreen(page, "sillas");
  await team.getByRole("radio", { name: nickname }).check();
  await team.getByRole("radio", { name: new RegExp(serviceName) }).check();
  await expect(team.locator("#total")).toHaveText("$180.00");
  await team.getByRole("button", { name: /Cobrar/ }).click();
  await payAsTeam(page);
});

test("the team hides optional extras when none are active", async ({ page }) => {
  const settings = await openMerchantScreen(page, "sillas");
  await waitForCatalog(settings);
  await ensureCatalog(settings);

  const team = await openTeamScreen(page, "sillas");
  await expect(team.getByRole("group", { name: "Extras (opcional)" })).toBeHidden();
  await expect(team.getByRole("heading", { name: "Arma el cobro", level: 1 })).toBeVisible();
});

test("the customer, team, and merchant screens fit narrow and wide widths", async ({ page }) => {
  const settings = await openMerchantScreen(page, "sillas");
  await waitForCatalog(settings);
  await ensureCatalog(settings);

  await expectFits(page, "Personas");
  await openTeamScreen(page, "sillas");
  await expectFits(page, "Arma el cobro");
  await openCustomerScreen(page, "sillas");
  await expectFits(page, "Esta pantalla todavía no está lista para quien paga.");
});

test("the owner can retry after a catalog request fails", async ({ page }) => {
  let staffRequests = 0;
  await page.route("**/settings/staff", async (route) => {
    staffRequests += 1;
    await route.fulfill({
      status: staffRequests === 1 ? 503 : 200,
      contentType: "application/json",
      body: JSON.stringify(staffRequests === 1 ? { error: "Fallo temporal" } : { staff: [] }),
    });
  });
  await page.route("**/settings/services", (route) =>
    route.fulfill({
      contentType: "application/json",
      body: JSON.stringify({ services: [] }),
    }),
  );

  const settings = await openMerchantScreen(page, "sillas");
  const problem = settings.getByRole("alert");
  await expect(problem).toHaveText("Fallo temporal");
  const retry = settings.getByRole("button", { name: "Intentar otra vez", exact: true });
  await expect(retry).toBeVisible();
  await retry.click();
  await expect(problem).toBeHidden();
  await expect(retry).toBeHidden();
  expect(staffRequests).toBe(2);
});

test("the team can retry its catalog and sees which options are missing", async ({ page }) => {
  let requests = 0;
  await page.route("**/catalog*", async (route) => {
    requests += 1;
    await route.fulfill({
      status: requests === 1 ? 503 : 200,
      contentType: "application/json",
      body: JSON.stringify(
        requests === 1
          ? { error: "Fallo temporal" }
          : {
              staff: [],
              services: [{ id: "corte", name: "Corte", price_cents: 18000 }],
              extras: [],
            },
      ),
    });
  });

  const team = await openTeamScreen(page, "sillas");
  const problem = team.getByRole("alert");
  await expect(problem).toHaveText("Fallo temporal");
  const retry = team.getByRole("button", { name: "Intentar otra vez", exact: true });
  await expect(retry).toBeVisible();
  await retry.click();
  await expect(problem).toBeHidden();
  await expect(retry).toBeHidden();
  await expect(team.locator("#empty")).toHaveText("Pídele al dueño que agregue personas.");
  expect(requests).toBe(2);
});
