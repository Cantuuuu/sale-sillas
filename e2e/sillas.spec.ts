import { mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type FrameLocator, type Locator, type Page, test } from "@playwright/test";
import {
  expectFits,
  openCustomerScreen,
  openMerchantScreen,
  openTeamScreen,
  pay,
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

async function openConfiguration(settings: FrameLocator) {
  await settings.getByRole("radio", { name: "Configurar", exact: true }).check();
  await waitForCatalog(settings);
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

async function ensureLupita(settings: FrameLocator) {
  const list = settings.getByRole("list", { name: "Personas" });
  const active = list.getByRole("button", { name: "Desactivar Lupita", exact: true });
  await keepOneActive(active);
  if (!(await active.count())) {
    await settings.getByLabel("Apodo", { exact: true }).fill("Lupita");
    await settings.getByLabel("Comisión (%)", { exact: true }).fill("45");
    await settings.getByRole("button", { name: "Agregar persona" }).click();
    await expect(active).toHaveCount(1);
    return;
  }
  const row = list
    .locator('li:has(button[data-action="deactivate"])')
    .filter({ hasText: /^Lupita ·/ });
  await row.getByRole("button", { name: "Editar Lupita", exact: true }).click();
  await row.getByLabel("Apodo de Lupita", { exact: true }).fill("Lupita");
  await row.getByLabel("Comisión de Lupita (%)", { exact: true }).fill("45");
  await row.getByRole("button", { name: "Guardar", exact: true }).click();
  await expect(row).toContainText("Lupita · 45%");
}

async function ensureTips(settings: FrameLocator) {
  await settings.getByLabel("Monto 1 en pesos").fill("20");
  await settings.getByLabel("Monto 2 en pesos").fill("30");
  await settings.getByLabel("Monto 3 en pesos").fill("50");
  await settings.getByRole("button", { name: "Guardar propinas" }).click();
  await expect(settings.getByRole("status")).toHaveText("Guardado.");
}

test("the owner can note and remove a cash payment", async ({ page, browser }) => {
  await mkdir(shotsDirectory, { recursive: true });
  const owner = await browser.newPage();
  const settings = await openMerchantScreen(owner, "sillas");
  await openConfiguration(settings);
  await ensureCatalog(settings);
  await owner.close();

  const cut = await openMerchantScreen(page, "sillas");
  const cashOpen = cut.getByRole("button", { name: "Anotar efectivo", exact: true });
  const cashForm = cut.locator("#cash-form");
  await expect(cashOpen).toBeVisible();
  await cashOpen.click();
  await expect(cashForm).toBeVisible();
  await cut.getByRole("button", { name: "Semana anterior" }).click();
  await expect(cashOpen).toBeHidden();
  await expect(cashForm).toBeHidden();
  await cut.getByRole("button", { name: "Semana siguiente" }).click();
  await expect(cashOpen).toBeVisible();
  await cashOpen.click();
  const form = cut.locator("#cash-form");
  await form.getByRole("radio", { name: "Beto", exact: true }).check();
  await form.getByRole("radio", { name: /Corte/ }).check();
  await form.getByLabel("Propina en pesos").fill("10");
  await form.getByRole("button", { name: "Guardar", exact: true }).click();

  await expect(cut.getByText("0 cobros · $0.00 con SALE", { exact: true })).toBeVisible();
  await expect(cut.getByText("$190.00 anotados en efectivo", { exact: true })).toBeVisible();
  const betoCard = cut.getByRole("article", { name: "Corte de Beto" });
  await expect(betoCard).toContainText("Le toca $100.00");
  await expect(betoCard).toContainText("1 cobro · $180.00");
  await expect(betoCard).toContainText("1 en efectivo");
  const cashItem = cut.locator("#charge-list li").filter({ hasText: "Efectivo" });
  await expect(cashItem).toHaveCount(1);
  await expect(cashItem.getByRole("button", { name: "Borrar", exact: true })).toBeVisible();

  const screenshot = await browser.newPage();
  await openMerchantScreen(screenshot, "sillas");
  await captureScreen(screenshot, "efectivo", async (screen) => {
    await screen.getByRole("button", { name: "Anotar efectivo", exact: true }).click();
    await expect(screen.locator("#cash-form")).toBeVisible();
    await screen.getByLabel("Propina en pesos").fill("10");
  });
  await screenshot.close();

  await cashItem.getByRole("button", { name: "Borrar", exact: true }).click();
  await expect(
    cashItem.getByText("¿Borras este cobro en efectivo?", { exact: true }),
  ).toBeVisible();
  await cashItem.getByRole("button", { name: "Confirmar", exact: true }).click();
  await expect(cut.getByText("$190.00 anotados en efectivo", { exact: true })).toBeHidden();
  await expect(
    cut.getByText("Esta semana todavía no hay cobros pagados.", { exact: true }),
  ).toBeVisible();
});

async function captureScreen(page: Page, name: string, prepare?: (screen: Page) => Promise<void>) {
  const url = await page.locator("iframe").getAttribute("src");
  await page.goto(String(url));
  await prepare?.(page);
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 844 });
    await page.screenshot({
      path: resolve(shotsDirectory, `${name}-${width}.png`),
      fullPage: true,
    });
  }
}

async function captureScreenAt(
  page: Page,
  name: string,
  width: number,
  prepare?: (screen: Page) => Promise<void>,
) {
  const url = await page.locator("iframe").getAttribute("src");
  await page.goto(String(url));
  await prepare?.(page);
  await page.setViewportSize({ width, height: 844 });
  await page.screenshot({
    path: resolve(shotsDirectory, `${name}-${width}.png`),
    fullPage: true,
  });
}

test("team and customer payments appear in the weekly cut and protect paid payouts", async ({
  page,
  browser,
}) => {
  await mkdir(shotsDirectory, { recursive: true });
  const owner = await browser.newPage();
  const settings = await openMerchantScreen(owner, "sillas");
  await openConfiguration(settings);
  const nickname = "Beto";
  const serviceName = "Corte";

  await ensureCatalog(settings);
  await ensureLupita(settings);
  await ensureTips(settings);

  const merchantCapture = await browser.newPage();
  const merchantSettings = await openMerchantScreen(merchantCapture, "sillas");
  await openConfiguration(merchantSettings);
  await expect(
    merchantCapture
      .frameLocator("iframe")
      .getByRole("list", { name: "Servicios y extras" })
      .getByRole("button", { name: "Desactivar Corte", exact: true }),
  ).toBeVisible();
  await captureScreenAt(merchantCapture, "merchant-tips", 1280, async (screen) => {
    await screen.getByRole("radio", { name: "Configurar", exact: true }).check();
  });
  await merchantCapture.close();

  const teamCapture = await browser.newPage();
  const teamScreen = await openTeamScreen(teamCapture, "sillas");
  await expect(teamScreen.locator("#total")).toHaveText("$180.00");
  await captureScreen(teamCapture, "team");
  await teamCapture.close();

  const customerCapture = await browser.newPage();
  const customerScreen = await openCustomerScreen(customerCapture, "sillas");
  await expect(customerScreen.getByRole("radio", { name: "Sin propina" })).toBeChecked();
  await customerScreen.getByRole("radio", { name: "Lupita" }).check();
  await customerScreen.getByRole("radio", { name: /Corte/ }).check();
  await customerScreen.getByRole("radio", { name: "$20.00" }).check();
  await captureScreen(customerCapture, "customer", async (screen) => {
    await expect(screen.getByRole("radio", { name: "Sin propina" })).toBeChecked();
    await screen.getByRole("radio", { name: "Lupita" }).check();
    await screen.getByRole("radio", { name: /Corte/ }).check();
    await screen.getByRole("radio", { name: "$20.00" }).check();
    await expect(screen.locator("#total")).toHaveText("$200.00");
    await expect(screen.getByRole("button", { name: "Pagar $200.00" })).toBeEnabled();
  });
  await customerCapture.close();

  const team = await openTeamScreen(page, "sillas");
  await team.getByRole("radio", { name: nickname }).check();
  await team.getByRole("radio", { name: new RegExp(serviceName) }).check();
  await expect(team.locator("#total")).toHaveText("$180.00");
  await team.getByRole("button", { name: /Cobrar/ }).click();
  await payAsTeam(page);

  const customer = await openCustomerScreen(page, "sillas");
  await expect(customer.getByRole("radio", { name: "Sin propina" })).toBeChecked();
  await customer.getByRole("radio", { name: "Lupita" }).check();
  await customer.getByRole("radio", { name: /Corte/ }).check();
  await customer.getByRole("radio", { name: "$20.00" }).check();
  await expect(customer.getByRole("button", { name: "Pagar $200.00" })).toBeEnabled();
  await customer.getByRole("button", { name: "Pagar $200.00" }).click();
  await pay(page);

  const corteShot = await browser.newPage();
  await openMerchantScreen(corteShot, "sillas");
  await captureScreen(corteShot, "corte", async (screen) => {
    await expect(screen.getByRole("article", { name: "Corte de Beto" })).toContainText(
      "Le toca $90.00",
    );
    await expect(screen.getByRole("article", { name: "Corte de Lupita" })).toContainText(
      "Le toca $101.00",
    );
  });
  await corteShot.close();

  const cutPage = await browser.newPage();
  const cut = await openMerchantScreen(cutPage, "sillas");
  const betoCard = cut.getByRole("article", { name: "Corte de Beto" });
  const lupitaCard = cut.getByRole("article", { name: "Corte de Lupita" });
  await expect(cut.getByText("2 cobros · $380.00 con SALE", { exact: true })).toBeVisible();
  await expect(
    cut.getByText("Solo cuenta los cobros hechos con este módulo.", { exact: true }),
  ).toBeVisible();
  await expect(betoCard).toContainText("1 cobro · $180.00");
  await expect(lupitaCard).toContainText("1 cobro · $180.00");
  await expect(betoCard).toContainText("Le toca $90.00");
  await expect(lupitaCard).toContainText("Le toca $101.00");

  await betoCard.getByRole("button", { name: "Marcar pagado" }).click();
  await expect(betoCard).toContainText("Pagado $90.00");

  const lupitaCharge = cut.locator("#charge-list li").filter({ hasText: /Lupita ·/ });
  await expect(lupitaCharge).toHaveCount(1);
  const chargeID = await lupitaCharge.getAttribute("data-charge-id");
  await lupitaCharge.getByRole("button", { name: "Cambiar" }).click();
  await lupitaCharge.getByRole("combobox", { name: "Quién atendió en Corte" }).selectOption({
    label: "Beto",
  });
  await lupitaCharge.getByRole("button", { name: "Guardar" }).click();
  await expect(cut.getByRole("alert")).toHaveText(
    "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.",
  );

  await betoCard.getByRole("button", { name: "Desmarcar" }).click();
  await lupitaCharge.getByRole("button", { name: "Cambiar" }).click();
  await lupitaCharge.getByRole("combobox", { name: "Quién atendió en Corte" }).selectOption({
    label: "Beto",
  });
  await lupitaCharge.getByRole("button", { name: "Guardar" }).click();
  await expect(cut.locator(`[data-charge-id="${chargeID}"]`)).toContainText("Beto");
  await cut.getByRole("button", { name: "Semana siguiente" }).click();
  await expect(
    cut.getByText("Esta semana todavía no hay cobros pagados.", { exact: true }),
  ).toBeVisible();
  await cutPage.close();
});

test("catalog refreshes do not discard an unsaved tip draft", async ({ page }) => {
  const settings = await openMerchantScreen(page, "sillas");
  await openConfiguration(settings);
  await expect(settings.locator("#tips-form")).toHaveAttribute("aria-busy", "false");
  await ensureTips(settings);

  const activeDraft = settings.getByRole("button", { name: "Desactivar Draft", exact: true });
  while (await activeDraft.count()) {
    const count = await activeDraft.count();
    await activeDraft.last().click();
    await expect(activeDraft).toHaveCount(count - 1);
  }

  const tipAmount = settings.getByLabel("Monto 1 en pesos");
  await tipAmount.fill("25");
  await settings.getByLabel("Apodo", { exact: true }).fill("Draft");
  await settings.getByLabel("Comisión (%)", { exact: true }).fill("30");
  await settings.getByRole("button", { name: "Agregar persona" }).click();
  await expect(activeDraft).toHaveCount(1);
  await expect(tipAmount).toHaveValue("25");
  await activeDraft.click();
  await expect(activeDraft).toHaveCount(0);
});

test("the customer chooses a $20 tip and pays $200", async ({ page, browser }) => {
  const owner = await browser.newPage();
  const settings = await openMerchantScreen(owner, "sillas");
  await openConfiguration(settings);
  await ensureCatalog(settings);
  await ensureLupita(settings);
  await ensureTips(settings);
  await owner.close();

  const customer = await openCustomerScreen(page, "sillas");
  await expect(customer.getByRole("radio", { name: "Sin propina" })).toBeChecked();
  await customer.getByRole("radio", { name: "Lupita" }).check();
  await customer.getByRole("radio", { name: /Corte/ }).check();
  await customer.getByRole("radio", { name: "$20.00" }).check();
  await expect(customer.getByRole("button", { name: "Pagar $200.00" })).toBeEnabled();
  await customer.getByRole("button", { name: "Pagar $200.00" }).click();
  await pay(page);
});

test("the team hides optional extras when none are active", async ({ page }) => {
  const settings = await openMerchantScreen(page, "sillas");
  await openConfiguration(settings);
  await ensureCatalog(settings);

  const team = await openTeamScreen(page, "sillas");
  await expect(team.getByRole("group", { name: "Extras (opcional)" })).toBeHidden();
  await expect(team.getByRole("heading", { name: "Arma el cobro", level: 1 })).toBeVisible();
});

test("the customer, team, and merchant screens fit narrow and wide widths", async ({ page }) => {
  const settings = await openMerchantScreen(page, "sillas");
  await openConfiguration(settings);
  await ensureCatalog(settings);

  await expectFits(page, "Corte semanal");
  await openTeamScreen(page, "sillas");
  await expectFits(page, "Arma el cobro");
  await openCustomerScreen(page, "sillas");
  await expectFits(page, "Paga tu servicio");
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
