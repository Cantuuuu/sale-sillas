import { attempt, call, pesos, propose, ready } from "/ui/sale.js";

const form = document.querySelector("#team-charge");
const staffOptions = document.querySelector("#staff");
const serviceOptions = document.querySelector("#services");
const extraOptions = document.querySelector("#extras");
const total = document.querySelector("#total");
const chargeButton = document.querySelector("#charge");
const empty = document.querySelector("#empty");
const problem = document.querySelector("#problem");
const retry = document.querySelector("#retry");
const extraFieldset = document.querySelector("#extras-fieldset");
let staff = [];
let services = [];
let extras = [];

function radioOption(item, name, text, type = "radio") {
  const label = document.createElement("label");
  const input = document.createElement("input");
  input.type = type;
  input.name = name;
  input.value = item.id;
  input.addEventListener("change", updateTotal);
  const caption = document.createElement("span");
  caption.textContent = text;
  label.append(input, caption);
  return label;
}

function selectedService() {
  const id = form.querySelector('input[name="service_id"]:checked')?.value;
  return services.find((item) => item.id === id);
}

function selectedExtras() {
  const ids = new Set(
    [...form.querySelectorAll('input[name="extra_ids"]:checked')].map((input) => input.value),
  );
  return extras.filter((item) => ids.has(item.id));
}

function updateTotal(event) {
  if (event?.target?.name === "extra_ids" && event.target.checked && selectedExtras().length > 5) {
    event.target.checked = false;
    problem.textContent = "Elige hasta cinco extras.";
    problem.hidden = false;
    return;
  }
  problem.hidden = true;
  const service = selectedService();
  const staffID = form.querySelector('input[name="staff_id"]:checked')?.value;
  const cents =
    (service?.price_cents ?? 0) + selectedExtras().reduce((sum, item) => sum + item.price_cents, 0);
  total.textContent = pesos(cents);
  chargeButton.textContent = `Cobrar ${pesos(cents)}`;
  chargeButton.disabled = !staffID || !service;
}

async function loadCatalog() {
  const installID = new URLSearchParams(location.search).get("install_id");
  const catalog = await call("GET", `/catalog?install_id=${encodeURIComponent(installID)}`);
  staff = catalog.staff;
  services = catalog.services;
  extras = catalog.extras;
  extraFieldset.hidden = extras.length === 0;
  if (!staff.length || !services.length) {
    const missing = [];
    if (!staff.length) missing.push("personas");
    if (!services.length) missing.push("servicios");
    empty.textContent = `Pídele al dueño que agregue ${missing.join(" y ")}.`;
    empty.hidden = false;
    return;
  }
  staff.forEach((item, index) => {
    const option = radioOption(item, "staff_id", item.nickname);
    option.querySelector("input").checked = index === 0;
    staffOptions.append(option);
  });
  services.forEach((item, index) => {
    const option = radioOption(item, "service_id", `${item.name} · ${pesos(item.price_cents)}`);
    option.querySelector("input").checked = index === 0;
    serviceOptions.append(option);
  });
  extras.forEach((item) => {
    extraOptions.append(
      radioOption(item, "extra_ids", `${item.name} · ${pesos(item.price_cents)}`, "checkbox"),
    );
  });
  form.hidden = false;
  updateTotal();
  ready();
}

async function refreshCatalog() {
  retry.hidden = true;
  await attempt(loadCatalog);
  retry.hidden = problem.hidden;
}

form.addEventListener("submit", (event) => {
  event.preventDefault();
  const staffID = form.querySelector('input[name="staff_id"]:checked')?.value;
  const serviceID = form.querySelector('input[name="service_id"]:checked')?.value;
  const extraIDs = selectedExtras().map((item) => item.id);
  attempt(() =>
    propose("/team/charges", { staff_id: staffID, service_id: serviceID, extra_ids: extraIDs }),
  );
});

retry.addEventListener("click", refreshCatalog);
refreshCatalog();
