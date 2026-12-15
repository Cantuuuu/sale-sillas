import { mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type Frame, type Page, test } from "@playwright/test";
import { openCustomerScreen, openMerchantScreen, openTeamScreen, pay, payAsTeam } from "./sale";

test.skip(!process.env.CAPTURAS, "Solo con make capturas");

const shotsDirectory = fileURLToPath(new URL("../docs/capturas", import.meta.url));

const merchantFrame = (page: Page) => {
  const frame = page.frames().find((item) => new URL(item.url()).pathname === "/settings");
  if (!frame) throw new Error("no frame at /settings");
  return frame;
};

async function seedCatalog(frame: Frame) {
  await frame.evaluate(async () => {
    const { call } = await import(new URL("ui/sale.js", location.href).href);
    await call("POST", "settings/staff", { nickname: "Beto", percent: 50 });
    await call("POST", "settings/staff", { nickname: "Lupita", percent: 45 });
    await call("POST", "settings/staff", { nickname: "Chuy", percent: 40 });
    await call("POST", "settings/services", {
      name: "Corte",
      price_cents: 18_000,
      kind: "service",
    });
    await call("POST", "settings/services", {
      name: "Corte y barba",
      price_cents: 25_000,
      kind: "service",
    });
    await call("POST", "settings/services", {
      name: "Cera",
      price_cents: 4_000,
      kind: "extra",
    });
    await call("PUT", "settings/tips", { amounts_cents: [2_000, 3_000, 5_000] });
  });
}

/** SALE's frame gives the customer and team screens their margin; outside it, add the same one. */
const frameMargin = (page: Page) =>
  page.evaluate(() => {
    if (!document.body.classList.contains("merchant")) document.body.style.padding = "16px 20px";
  });

async function capture(
  page: Page,
  name: string,
  width: number,
  prepare?: (screen: Page) => Promise<void>,
) {
  const url = await page.locator("iframe").getAttribute("src");
  await page.goto(String(url));
  await page.setViewportSize({ width, height: 844 });
  await frameMargin(page);
  await prepare?.(page);
  await page.screenshot({
    path: resolve(shotsDirectory, `${name}-${width}.png`),
    fullPage: true,
    animations: "disabled",
  });
}

test("capturas del módulo", async ({ browser, page }) => {
  await mkdir(shotsDirectory, { recursive: true });

  const owner = await browser.newPage();
  const settings = await openMerchantScreen(owner, "sillas");
  await settings.getByRole("radio", { name: "Configurar", exact: true }).check();
  await expect(settings.getByRole("list", { name: "Personas" })).toHaveAttribute(
    "aria-busy",
    "false",
  );
  await seedCatalog(merchantFrame(owner));
  await owner.reload();
  await expect(settings.getByRole("heading", { name: "Corte semanal" })).toBeVisible();
  await capture(owner, "merchant-configurar", 390, async (screen) => {
    await screen.getByRole("radio", { name: "Configurar", exact: true }).check();
    await expect(screen.getByRole("heading", { name: "Configura tu equipo" })).toBeVisible();
  });
  await owner.close();

  const teamCapture = await browser.newPage();
  await openTeamScreen(teamCapture, "sillas");
  await capture(teamCapture, "team", 390, async (screen) => {
    await screen.getByRole("radio", { name: "Beto", exact: true }).check();
    await screen.getByRole("radio", { name: /^Corte ·/ }).check();
    await screen.getByRole("checkbox", { name: /^Cera ·/ }).check();
    await expect(screen.getByRole("button", { name: "Cobrar $220.00" })).toBeEnabled();
  });
  await teamCapture.close();

  const customerCapture = await browser.newPage();
  await openCustomerScreen(customerCapture, "sillas");
  await capture(customerCapture, "customer", 390, async (screen) => {
    await expect(screen.getByRole("radio", { name: "Sin propina" })).toBeChecked();
    await screen.getByRole("radio", { name: "Lupita", exact: true }).check();
    await screen.getByRole("radio", { name: /^Corte ·/ }).check();
    await screen.getByRole("radio", { name: "$20.00" }).check();
    await expect(screen.getByRole("button", { name: "Pagar $200.00" })).toBeEnabled();
  });
  await customerCapture.close();

  const teamPage = await openTeamScreen(page, "sillas");
  await teamPage.getByRole("radio", { name: "Beto", exact: true }).check();
  await teamPage.getByRole("radio", { name: /^Corte ·/ }).check();
  await teamPage.getByRole("button", { name: "Cobrar $180.00" }).click();
  await payAsTeam(page);

  const customer = await openCustomerScreen(page, "sillas");
  await customer.getByRole("radio", { name: "Lupita", exact: true }).check();
  await customer.getByRole("radio", { name: /^Corte ·/ }).check();
  await customer.getByRole("radio", { name: "$20.00" }).check();
  await customer.getByRole("button", { name: "Pagar $200.00" }).click();
  await pay(page);

  const cashOwner = await browser.newPage();
  const cashScreen = await openMerchantScreen(cashOwner, "sillas");
  await cashScreen.getByRole("button", { name: "Anotar efectivo", exact: true }).click();
  const cashForm = cashScreen.locator("#cash-form");
  await cashForm.getByRole("radio", { name: "Chuy", exact: true }).check();
  await cashForm.getByRole("radio", { name: /^Corte ·/ }).check();
  await cashForm.getByLabel("Propina en pesos").fill("30");
  await cashForm.getByRole("button", { name: "Guardar", exact: true }).click();
  await expect(cashScreen.getByText("$210.00 fuera de SALE", { exact: true })).toBeVisible();
  await cashOwner.close();

  const cutPhone = await browser.newPage();
  await openMerchantScreen(cutPhone, "sillas");
  await capture(cutPhone, "merchant-corte", 390, async (screen) => {
    await expect(screen.getByText("2 cobros · $380.00 con SALE", { exact: true })).toBeVisible();
    await expect(screen.getByText("$210.00 fuera de SALE", { exact: true })).toBeVisible();
  });
  await cutPhone.close();

  const cutWide = await browser.newPage();
  await openMerchantScreen(cutWide, "sillas");
  await capture(cutWide, "merchant-corte", 1280, async (screen) => {
    await expect(screen.getByText("2 cobros · $380.00 con SALE", { exact: true })).toBeVisible();
  });
  await cutWide.close();
});
