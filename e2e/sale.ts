// What people do in SALE before and after a module screen.
import { expect, type Page } from "@playwright/test";

const BOARD = "http://localhost:8780";
let counter = 0;

/** Waits for SALE to register the module. */
async function waitForModule(page: Page, module: string) {
  const qr = `ejemploqr${module}`;
  const isRegistered = async () => {
    const response = await page.request.get(`/api/q/${qr}`);
    return response.ok() && (await response.json()).module !== "";
  };
  await expect.poll(isRegistered, { timeout: 30_000 }).toBe(true);
  return qr;
}

/** Opens the example merchant's customer QR. */
export async function openCustomerScreen(page: Page, module: string) {
  const qr = await waitForModule(page, module);
  await page.goto(`/p/q/${qr}`);
  await useInBrowser(page);
  counter += 1;
  const phone = `55${String(Date.now()).slice(-5)}${String(counter).padStart(3, "0")}`;
  await page.getByLabel("Tu número de celular").fill(phone);
  await page.getByRole("button", { name: "Continuar" }).click();
  return page.frameLocator("iframe");
}

/** Accepts the module's proposal in the simulated bank. */
export async function pay(page: Page) {
  await page.getByRole("button", { name: "Mandar el cobro a mi banco" }).click();
  await expect(page.getByRole("heading", { name: "Acepta en la app de tu banco" })).toBeVisible();
  const response = await page.request.post(`${BOARD}/pagar-push`);
  expect(response.ok()).toBe(true);
  await expect(page.getByRole("heading", { name: /Ya pagaste/ })).toBeVisible({ timeout: 15_000 });
}

async function signInAsOwner(page: Page) {
  const response = await page.request.post("/api/merchant/login", {
    data: { email: "dueno@ejemplo.mx", password: "desarrollo" },
  });
  expect(response.ok()).toBe(true);
}

async function useInBrowser(page: Page) {
  const button = page.getByRole("button", { name: "Usarla aquí, en el navegador" });
  if (await button.isVisible()) await button.click();
}

async function teamPoint(page: Page, module: string) {
  const response = await page.request.get("/api/merchant/qrs");
  if (!response.ok()) return "";
  const { qrs } = (await response.json()) as { qrs: { id: string; team_modules: string[] }[] };
  return qrs.find((qr) => qr.team_modules.includes(module))?.id ?? "";
}

async function waitForTeamModule(page: Page, module: string) {
  let point = "";
  const offersIt = async () => {
    point = await teamPoint(page, module);
    return point !== "";
  };
  await expect.poll(offersIt, { timeout: 30_000 }).toBe(true);
  return point;
}

/** Opens the module settings as the example merchant owner. */
export async function openMerchantScreen(page: Page, module: string) {
  await signInAsOwner(page);
  await waitForModule(page, module);
  await page.goto(`/panel/modulos/${module}`);
  return page.frameLocator("iframe");
}

/** Opens the current module screen directly and checks narrow and wide layouts. */
export async function expectFits(page: Page, loaded: string) {
  const url = await page.locator("iframe").getAttribute("src");
  await page.goto(String(url));
  await expect(page.getByText(loaded, { exact: true }).first()).toBeVisible();
  for (const width of [320, 360, 820, 1280, 1440]) {
    await page.setViewportSize({ width, height: 800 });
    const content = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(content, `a ${width} px`).toBeLessThanOrEqual(width);
  }
}

/** Opens the team screen in SALE Cobros for the example merchant. */
export async function openTeamScreen(page: Page, module: string) {
  await signInAsOwner(page);
  const point = await waitForTeamModule(page, module);
  await page.goto(`/comercio/cobrar/modulo/${module}?qr=${point}`);
  await useInBrowser(page);
  await expect(page.locator("iframe")).toBeVisible();
  return page.frameLocator("iframe");
}

/** Submits the team charge and accepts it in the simulated bank. */
export async function payAsTeam(page: Page) {
  counter += 1;
  const phone = `56${String(Date.now()).slice(-5)}${String(counter).padStart(3, "0")}`;
  await page.getByLabel("Celular de tu cliente").fill(phone);
  await page.getByRole("checkbox", { name: /aceptó recibir este cobro/ }).check();
  await page.getByRole("button", { name: "Mandar a su banco" }).click();
  await expect(page.getByRole("heading", { name: "Esperando el pago" })).toBeVisible();
  const response = await page.request.post(`${BOARD}/pagar-push`);
  expect(response.ok()).toBe(true);
  await expect(page.getByRole("heading", { name: "Ya te pagaron" })).toBeVisible({
    timeout: 15_000,
  });
}
