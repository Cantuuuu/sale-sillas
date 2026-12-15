import { attempt, call, pesos, toCents } from "./ui/sale.js";

const staffForm = document.querySelector("#staff-form");
const serviceForm = document.querySelector("#service-form");
const tipsForm = document.querySelector("#tips-form");
const staffList = document.querySelector("#staff-list");
const serviceList = document.querySelector("#service-list");
const tipsSaved = document.querySelector("#tips-saved");
const retry = document.querySelector("#retry");
let staff = [];
let services = [];

function input(labelText, name, value, options = {}) {
  const label = document.createElement("label");
  label.textContent = labelText;
  const field = document.createElement("input");
  field.name = name;
  field.value = value;
  field.required = true;
  Object.assign(field, options);
  label.append(field);
  return label;
}

function actionButton(text, action) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = text;
  button.dataset.action = action;
  return button;
}

function renderStaff() {
  staffList.replaceChildren();
  staff.forEach((item) => {
    const row = document.createElement("li");
    row.className = "card stack";
    const heading = document.createElement("div");
    const name = document.createElement("strong");
    name.textContent = item.nickname;
    const percent = document.createElement("span");
    percent.textContent = ` · ${item.percent}%`;
    const status = document.createElement("span");
    status.textContent = item.active ? "" : " · Inactiva";
    heading.append(name, percent, status);

    const actions = document.createElement("div");
    actions.className = "stack";
    const edit = actionButton(`Editar ${item.nickname}`, "edit");
    actions.append(edit);
    if (item.active) actions.append(actionButton(`Desactivar ${item.nickname}`, "deactivate"));

    const form = document.createElement("form");
    form.className = "stack";
    form.hidden = true;
    form.append(
      input(`Apodo de ${item.nickname}`, "nickname", item.nickname, { maxLength: 20 }),
      input(`Comisión de ${item.nickname} (%)`, "percent", item.percent, {
        type: "number",
        min: 0,
        max: 100,
        step: 1,
      }),
    );
    const save = document.createElement("button");
    save.type = "submit";
    save.textContent = "Guardar";
    form.append(save);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      attempt(async () => {
        await call("PUT", `settings/staff/${item.id}`, {
          nickname: form.elements.nickname.value,
          percent: Number(form.elements.percent.value),
        });
        await refreshCatalog();
      });
    });
    edit.addEventListener("click", () => {
      form.hidden = !form.hidden;
    });
    actions.addEventListener("click", (event) => {
      if (event.target.dataset.action === "deactivate") {
        attempt(async () => {
          await call("DELETE", `settings/staff/${item.id}`);
          await refreshCatalog();
        });
      }
    });
    row.append(heading, actions, form);
    staffList.append(row);
  });
}

function renderServices() {
  serviceList.replaceChildren();
  services.forEach((item) => {
    const row = document.createElement("li");
    row.className = "card stack";
    const heading = document.createElement("div");
    const name = document.createElement("strong");
    name.textContent = item.name;
    const details = document.createElement("span");
    details.textContent = ` · ${pesos(item.price_cents)} · ${item.kind === "extra" ? "Extra" : "Servicio"}`;
    const status = document.createElement("span");
    status.textContent = item.active ? "" : " · Inactivo";
    heading.append(name, details, status);

    const actions = document.createElement("div");
    actions.className = "stack";
    const edit = actionButton(`Editar ${item.name}`, "edit");
    actions.append(edit);
    if (item.active) actions.append(actionButton(`Desactivar ${item.name}`, "deactivate"));

    const form = document.createElement("form");
    form.className = "stack";
    form.hidden = true;
    form.append(
      input(`Nombre de ${item.name}`, "name", item.name, { maxLength: 40 }),
      input(`Precio de ${item.name} en pesos`, "price", (item.price_cents / 100).toFixed(2), {
        type: "number",
        min: 1,
        max: 20000,
        step: 0.01,
      }),
    );
    const kind = document.createElement("select");
    kind.name = "kind";
    kind.setAttribute("aria-label", `Tipo de ${item.name}`);
    for (const [value, text] of [
      ["service", "Servicio"],
      ["extra", "Extra"],
    ]) {
      const option = document.createElement("option");
      option.value = value;
      option.textContent = text;
      kind.append(option);
    }
    kind.value = item.kind;
    form.append(kind);
    const save = document.createElement("button");
    save.type = "submit";
    save.textContent = "Guardar";
    form.append(save);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      attempt(async () => {
        await call("PUT", `settings/services/${item.id}`, {
          name: form.elements.name.value,
          price_cents: toCents(form.elements.price.value),
          kind: form.elements.kind.value,
        });
        await refreshCatalog();
      });
    });
    edit.addEventListener("click", () => {
      form.hidden = !form.hidden;
    });
    actions.addEventListener("click", (event) => {
      if (event.target.dataset.action === "deactivate") {
        attempt(async () => {
          await call("DELETE", `settings/services/${item.id}`);
          await refreshCatalog();
        });
      }
    });
    row.append(heading, actions, form);
    serviceList.append(row);
  });
}

async function load() {
  staffList.setAttribute("aria-busy", "true");
  serviceList.setAttribute("aria-busy", "true");
  try {
    const [staffResult, servicesResult] = await Promise.all([
      call("GET", "settings/staff"),
      call("GET", "settings/services"),
    ]);
    staff = staffResult.staff;
    services = servicesResult.services;
    renderStaff();
    renderServices();
  } finally {
    staffList.setAttribute("aria-busy", "false");
    serviceList.setAttribute("aria-busy", "false");
  }
}

async function loadTips() {
  tipsSaved.hidden = true;
  tipsForm.setAttribute("aria-busy", "true");
  try {
    const tipsResult = await call("GET", "settings/tips");
    for (const [index, input] of [
      tipsForm.elements.amount1,
      tipsForm.elements.amount2,
      tipsForm.elements.amount3,
    ].entries()) {
      const amount = tipsResult.amounts_cents[index];
      input.value = amount === undefined ? "" : String(amount / 100);
    }
  } finally {
    tipsForm.setAttribute("aria-busy", "false");
  }
}

async function refresh() {
  retry.hidden = true;
  try {
    await Promise.all([load(), loadTips()]);
  } catch (error) {
    retry.hidden = false;
    throw error;
  }
}

async function refreshCatalog() {
  retry.hidden = true;
  try {
    await load();
  } catch (error) {
    retry.hidden = false;
    throw error;
  }
}

staffForm.addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    await call("POST", "settings/staff", {
      nickname: staffForm.elements.nickname.value,
      percent: Number(staffForm.elements.percent.value),
    });
    staffForm.reset();
    staffForm.elements.percent.value = "0";
    await refreshCatalog();
  });
});

serviceForm.addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    await call("POST", "settings/services", {
      name: serviceForm.elements.name.value,
      price_cents: toCents(serviceForm.elements.price.value),
      kind: serviceForm.elements.kind.value,
    });
    serviceForm.reset();
    serviceForm.elements.kind.value = "service";
    await refreshCatalog();
  });
});

tipsForm.addEventListener("input", () => {
  tipsSaved.hidden = true;
});

tipsForm.addEventListener("submit", (event) => {
  event.preventDefault();
  attempt(async () => {
    const amountsCents = [
      tipsForm.elements.amount1.value,
      tipsForm.elements.amount2.value,
      tipsForm.elements.amount3.value,
    ]
      .filter((amount) => amount !== "")
      .map(toCents);
    await call("PUT", "settings/tips", { amounts_cents: amountsCents });
    tipsSaved.hidden = false;
  });
});

retry.addEventListener("click", () => attempt(refresh));
attempt(refresh);
