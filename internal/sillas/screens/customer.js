import { attempt, call, pesos, propose, ready } from "./ui/sale.js";

const form = document.querySelector("#customer-charge");
const staffOptions = document.querySelector("#staff");
const serviceOptions = document.querySelector("#services");
const tipOptions = document.querySelector("#tips");
const tipsFieldset = document.querySelector("#tips-fieldset");
const total = document.querySelector("#total");
const chargeButton = document.querySelector("#charge");
const empty = document.querySelector("#empty");
const problem = document.querySelector("#problem");
const retry = document.querySelector("#retry");
let staff = [];
let services = [];
let tips = [];
let readySent = false;

function radioOption(name, value, text) {
  const label = document.createElement("label");
  const input = document.createElement("input");
  input.type = "radio";
  input.name = name;
  input.value = value;
  input.addEventListener("change", updateTotal);
  const caption = document.createElement("span");
  caption.textContent = text;
  label.append(input, caption);
  return label;
}

function selectedStaffID() {
  return form.querySelector('input[name="staff_id"]:checked')?.value;
}

function selectedService() {
  const id = form.querySelector('input[name="service_id"]:checked')?.value;
  return services.find((item) => item.id === id);
}

function selectedTip() {
  return Number(form.querySelector('input[name="tip_cents"]:checked')?.value ?? 0);
}

function updateTotal() {
  const service = selectedService();
  const cents = (service?.price_cents ?? 0) + selectedTip();
  total.textContent = pesos(cents);
  chargeButton.textContent = `Pagar ${pesos(cents)}`;
  chargeButton.disabled = !selectedStaffID() || !service;
}

function renderOptions() {
  staffOptions.replaceChildren(
    ...staff.map((item) => radioOption("staff_id", item.id, item.nickname)),
  );
  serviceOptions.replaceChildren(
    ...services.map((item) =>
      radioOption("service_id", item.id, `${item.name} · ${pesos(item.price_cents)}`),
    ),
  );
  tipOptions.replaceChildren();
  if (tips.length) {
    tipOptions.append(radioOption("tip_cents", "0", "Sin propina"));
    form.querySelector('input[name="tip_cents"]').checked = true;
    tips.forEach((amount) => {
      tipOptions.append(radioOption("tip_cents", String(amount), pesos(amount)));
    });
  }
  tipsFieldset.hidden = tips.length === 0;
}

async function loadCatalog() {
  const installID = new URLSearchParams(location.search).get("install_id");
  const catalog = await call("GET", `catalog?install_id=${encodeURIComponent(installID)}`);
  staff = catalog.staff;
  services = catalog.services;
  tips = catalog.tips_cents ?? [];
  if (!staff.length || !services.length) {
    form.hidden = true;
    empty.hidden = false;
    return;
  }
  renderOptions();
  empty.hidden = true;
  form.hidden = false;
  updateTotal();
  if (!readySent) {
    ready();
    readySent = true;
  }
}

async function refreshCatalog() {
  retry.hidden = true;
  await attempt(loadCatalog);
  retry.hidden = problem.hidden;
}

form.addEventListener("submit", (event) => {
  event.preventDefault();
  const staffID = selectedStaffID();
  const service = selectedService();
  if (!staffID || !service) return;
  attempt(() =>
    propose("charges", {
      staff_id: staffID,
      service_id: service.id,
      tip_cents: selectedTip(),
    }),
  );
});

retry.addEventListener("click", refreshCatalog);
refreshCatalog();
