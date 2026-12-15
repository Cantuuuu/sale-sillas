import { attempt, call, pesos, ready, toCents } from "./ui/sale.js";

const staffForm = document.querySelector("#staff-form");
const serviceForm = document.querySelector("#service-form");
const tipsForm = document.querySelector("#tips-form");
const staffList = document.querySelector("#staff-list");
const serviceList = document.querySelector("#service-list");
const tipsSaved = document.querySelector("#tips-saved");
const retry = document.querySelector("#retry");
const weekView = document.querySelector("#cut-view");
const configurationView = document.querySelector("#configuration-view");
const weekLabel = document.querySelector("#week-label");
const weekSummary = document.querySelector("#week-summary");
const cashSummary = document.querySelector("#cash-summary");
const cashNote = document.querySelector("#cash-note");
const weekLoading = document.querySelector("#week-loading");
const weekEmpty = document.querySelector("#week-empty");
const peopleList = document.querySelector("#people-list");
const chargeList = document.querySelector("#charge-list");
const previousWeek = document.querySelector("#previous-week");
const nextWeek = document.querySelector("#next-week");
const cashOpen = document.querySelector("#cash-open");
const cashForm = document.querySelector("#cash-form");
const cashStaffOptions = document.querySelector("#cash-staff");
const cashServiceOptions = document.querySelector("#cash-services");
const cashExtrasFieldset = document.querySelector("#cash-extras-fieldset");
const cashExtraOptions = document.querySelector("#cash-extras");
const cashCancel = document.querySelector("#cash-cancel");
let staff = [];
let services = [];
let week = null;

function dateParts(value) {
  const date = new Date(`${value}T12:00:00Z`);
  return {
    day: new Intl.DateTimeFormat("es-MX", { day: "numeric", timeZone: "UTC" }).format(date),
    month: new Intl.DateTimeFormat("es-MX", { month: "short", timeZone: "UTC" })
      .format(date)
      .replace(/\.$/, ""),
  };
}

function weekTitle(start, end) {
  const first = dateParts(start);
  const last = dateParts(end);
  if (first.month === last.month) return `Semana del ${first.day} al ${last.day} de ${last.month}`;
  return `Semana del ${first.day} de ${first.month} al ${last.day} de ${last.month}`;
}

function paidAt(value) {
  return new Intl.DateTimeFormat("es-MX", {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: "America/Mexico_City",
  }).format(new Date(value));
}

function renderPerson(person) {
  const card = document.createElement("article");
  card.className = "card stack person-card";
  card.setAttribute("aria-label", `Corte de ${person.nickname}`);
  card.dataset.staffId = person.staff_id;

  const heading = document.createElement("h2");
  heading.textContent = person.nickname;
  if (!person.active) {
    const inactive = document.createElement("span");
    inactive.className = "muted";
    inactive.textContent = " (dado de baja)";
    heading.append(inactive);
  }
  const count = document.createElement("p");
  const chargeWord = person.charges === 1 ? "cobro" : "cobros";
  count.textContent = `${person.charges} ${chargeWord} · ${pesos(person.sales_cents)}`;
  const cashCount = document.createElement("p");
  cashCount.className = "muted";
  cashCount.textContent = `${person.cash_charges} fuera de SALE`;
  cashCount.hidden = person.cash_charges === 0;
  const commission = document.createElement("p");
  const rate =
    person.percents.length === 0
      ? "Sin comisión"
      : person.percents.length === 1
        ? `${person.percents[0]}%`
        : "Varios %";
  commission.textContent = `${rate} · ${pesos(person.commission_cents)}`;
  const tips = document.createElement("p");
  tips.textContent = `Propinas ${pesos(person.tips_cents)}`;
  const owed = document.createElement("strong");
  owed.className = "person-owed";
  owed.textContent = `Le toca ${pesos(person.owed_cents)}`;
  const controls = document.createElement("div");
  controls.className = "payout-controls";
  let payoutNotice;

  if (person.payout) {
    const paid = document.createElement("span");
    paid.className = "payout-status";
    paid.textContent = `Pagado ${pesos(person.payout.amount_cents)}`;
    const unmark = document.createElement("button");
    unmark.type = "button";
    unmark.textContent = "Desmarcar";
    unmark.addEventListener("click", () =>
      attempt(async () => {
        await call("DELETE", `settings/payouts/${person.staff_id}?week=${week.start}`);
        await loadWeek(week.start);
      }),
    );
    controls.append(paid, unmark);
    if (person.pending_cents > 0) {
      const pending = document.createElement("p");
      pending.className = "payout-pending";
      pending.textContent = `Falta pagarle ${pesos(person.pending_cents)}`;
      const hint = document.createElement("p");
      hint.className = "muted";
      hint.textContent = "Desmarca y vuelve a marcar para liquidar todo.";
      payoutNotice = document.createElement("div");
      payoutNotice.className = "stack";
      payoutNotice.append(pending, hint);
    }
  } else {
    const mark = document.createElement("button");
    mark.type = "button";
    mark.textContent = "Marcar pagado";
    mark.addEventListener("click", () =>
      attempt(async () => {
        try {
          await call("PUT", `settings/payouts/${person.staff_id}?week=${week.start}`, {
            amount_cents: person.owed_cents,
          });
        } catch (error) {
          if (error.status !== 409) throw error;
          await loadWeek(week.start);
          throw error;
        }
        await loadWeek(week.start);
      }),
    );
    controls.append(mark);
  }

  card.append(heading, count);
  if (person.cash_charges > 0) card.append(cashCount);
  card.append(commission, tips, owed, controls);
  if (payoutNotice) card.append(payoutNotice);
  return card;
}

function renderCharge(item) {
  const row = document.createElement("li");
  row.className = "card charge-item";
  row.dataset.chargeId = item.id;

  const details = document.createElement("div");
  details.className = "stack charge-details";
  const concept = document.createElement("strong");
  concept.textContent = item.concept;
  const byline = document.createElement("p");
  byline.className = "muted";
  byline.textContent = `${item.nickname} · ${paidAt(item.paid_at)}`;
  const amount = document.createElement("strong");
  amount.textContent = pesos(item.service_cents + item.tip_cents);
  details.append(concept, byline);
  if (item.source === "cash" || item.source === "outside") {
    const cashLabel = document.createElement("p");
    cashLabel.className = "cash-charge-label";
    cashLabel.textContent = item.source === "cash" ? "Efectivo" : "Cobrado fuera de SALE";
    details.append(cashLabel);
  }
  details.append(amount);

  const actions = document.createElement("div");
  actions.className = "charge-actions";
  const change = actionButton("Cambiar", "change");
  const form = document.createElement("form");
  form.className = "stack";
  form.hidden = true;
  const label = document.createElement("label");
  label.textContent = "Quién atendió";
  const select = document.createElement("select");
  select.name = "staff_id";
  select.required = true;
  select.setAttribute("aria-label", `Quién atendió en ${item.concept}`);
  const placeholder = document.createElement("option");
  placeholder.value = "";
  placeholder.disabled = true;
  placeholder.textContent = "Elige a alguien";
  select.append(placeholder);
  const activeStaff = staff.filter((person) => person.active);
  for (const person of activeStaff) {
    const option = document.createElement("option");
    option.value = person.id;
    option.textContent = person.nickname;
    select.append(option);
  }
  select.value = activeStaff.some((person) => person.id === item.staff_id) ? item.staff_id : "";
  label.append(select);
  const save = document.createElement("button");
  save.type = "submit";
  save.textContent = "Guardar";
  save.disabled = activeStaff.length === 0;
  form.append(label, save);
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    attempt(async () => {
      await call("PUT", `settings/charges/${item.id}/staff`, {
        staff_id: form.elements.staff_id.value,
      });
      await loadWeek(week.start);
    });
  });
  change.addEventListener("click", () => {
    form.hidden = !form.hidden;
    if (!form.hidden) select.focus();
  });
  actions.append(change);
  if (item.source === "cash") {
    const remove = actionButton("Borrar", "delete");
    const confirmation = document.createElement("div");
    confirmation.className = "stack";
    confirmation.setAttribute("role", "group");
    confirmation.setAttribute("aria-label", "Confirmar borrado");
    confirmation.hidden = true;
    const question = document.createElement("p");
    question.textContent = "¿Borras este cobro en efectivo?";
    const confirmDelete = actionButton("Confirmar", "confirm-delete");
    const cancelDelete = actionButton("Cancelar", "cancel-delete");
    remove.addEventListener("click", () => {
      remove.hidden = true;
      confirmation.hidden = false;
      confirmDelete.focus();
    });
    confirmDelete.addEventListener("click", () =>
      attempt(async () => {
        await call("DELETE", `settings/cash/${item.id}`);
        await loadWeek(week.start);
      }),
    );
    cancelDelete.addEventListener("click", () => {
      confirmation.hidden = true;
      remove.hidden = false;
      remove.focus();
    });
    confirmation.append(question, confirmDelete, cancelDelete);
    actions.append(remove, confirmation);
  }
  actions.append(form);
  row.append(details, actions);
  return row;
}

function renderWeek() {
  weekLabel.textContent = weekTitle(week.start, week.end);
  weekSummary.textContent = `${week.charges} cobros · ${pesos(week.sale_cents)} con SALE`;
  cashSummary.textContent = `${pesos(week.cash_cents)} fuera de SALE`;
  cashSummary.hidden = week.cash_cents === 0;
  cashNote.hidden = week.cash_cents === 0;
  weekEmpty.hidden = week.items.length !== 0;
  peopleList.replaceChildren(...week.people.map(renderPerson));
  chargeList.replaceChildren(...week.items.map(renderCharge));
  updateCashAvailability();
}

async function loadWeek(start) {
  retry.hidden = true;
  weekLoading.hidden = false;
  peopleList.setAttribute("aria-busy", "true");
  chargeList.setAttribute("aria-busy", "true");
  try {
    const path = start ? `settings/week?start=${encodeURIComponent(start)}` : "settings/week";
    week = await call("GET", path);
    renderWeek();
    previousWeek.disabled = false;
    nextWeek.disabled = false;
  } catch (error) {
    retry.hidden = false;
    throw error;
  } finally {
    weekLoading.hidden = true;
    peopleList.setAttribute("aria-busy", "false");
    chargeList.setAttribute("aria-busy", "false");
  }
}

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

function cashOption(item, name, text, type = "radio", checked = false) {
  const label = document.createElement("label");
  const option = document.createElement("input");
  option.type = type;
  option.name = name;
  option.value = item.id;
  option.checked = checked;
  option.defaultChecked = checked;
  const caption = document.createElement("span");
  caption.textContent = text;
  label.append(option, caption);
  return label;
}

function renderCashOptions() {
  const activeStaff = staff.filter((person) => person.active);
  const activeServices = services.filter((item) => item.active && item.kind === "service");
  const activeExtras = services.filter((item) => item.active && item.kind === "extra");
  updateCashAvailability();
  cashStaffOptions.replaceChildren(
    ...activeStaff.map((person, index) =>
      cashOption(person, "cash_staff_id", person.nickname, "radio", index === 0),
    ),
  );
  cashServiceOptions.replaceChildren(
    ...activeServices.map((item, index) =>
      cashOption(
        item,
        "cash_service_id",
        `${item.name} · ${pesos(item.price_cents)}`,
        "radio",
        index === 0,
      ),
    ),
  );
  cashExtrasFieldset.hidden = activeExtras.length === 0;
  cashExtraOptions.replaceChildren(
    ...activeExtras.map((item) =>
      cashOption(item, "cash_extra_ids", `${item.name} · ${pesos(item.price_cents)}`, "checkbox"),
    ),
  );
}

function closeCashForm() {
  cashForm.hidden = true;
  cashOpen.setAttribute("aria-expanded", "false");
}

function updateCashAvailability() {
  const hasActiveStaff = staff.some((person) => person.active);
  const hasActiveService = services.some((item) => item.active && item.kind === "service");
  cashOpen.hidden = !week?.current || !hasActiveStaff || !hasActiveService;
  if (cashOpen.hidden) closeCashForm();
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
    renderCashOptions();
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
    await loadWeek();
  } catch (error) {
    retry.hidden = false;
    throw error;
  }
}

async function refreshCatalog() {
  retry.hidden = true;
  try {
    await load();
    if (week) await loadWeek(week.start);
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

cashOpen.addEventListener("click", () => {
  cashForm.hidden = !cashForm.hidden;
  cashOpen.setAttribute("aria-expanded", String(!cashForm.hidden));
  if (!cashForm.hidden) cashForm.querySelector("input")?.focus();
});

cashCancel.addEventListener("click", () => {
  cashForm.hidden = true;
  cashOpen.setAttribute("aria-expanded", "false");
});

cashForm.addEventListener("change", (event) => {
  if (event.target?.name !== "cash_extra_ids" || !event.target.checked) return;
  const selected = cashForm.querySelectorAll('input[name="cash_extra_ids"]:checked');
  if (selected.length > 5) {
    event.target.checked = false;
    const problem = document.querySelector("#problem");
    problem.textContent = "Elige hasta cinco extras.";
    problem.hidden = false;
    return;
  }
  document.querySelector("#problem").hidden = true;
});

cashForm.addEventListener("submit", (event) => {
  event.preventDefault();
  const staffID = cashForm.querySelector('input[name="cash_staff_id"]:checked')?.value;
  const serviceID = cashForm.querySelector('input[name="cash_service_id"]:checked')?.value;
  const extraIDs = [...cashForm.querySelectorAll('input[name="cash_extra_ids"]:checked')].map(
    (input) => input.value,
  );
  attempt(async () => {
    await call("POST", "settings/cash", {
      staff_id: staffID,
      service_id: serviceID,
      extra_ids: extraIDs,
      tip_cents: cashForm.elements.tip.value === "" ? 0 : toCents(cashForm.elements.tip.value),
    });
    cashForm.reset();
    cashForm.hidden = true;
    cashOpen.setAttribute("aria-expanded", "false");
    await loadWeek(week.start);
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

document.querySelectorAll('input[name="merchant-view"]').forEach((radio) => {
  radio.addEventListener("change", () => {
    const isCut = radio.value === "cut";
    weekView.hidden = !isCut;
    configurationView.hidden = isCut;
  });
});

previousWeek.addEventListener("click", () => {
  closeCashForm();
  attempt(() => loadWeek(week.prev));
});
nextWeek.addEventListener("click", () => {
  closeCashForm();
  attempt(() => loadWeek(week.next));
});
retry.addEventListener("click", () => attempt(refresh));
previousWeek.disabled = true;
nextWeek.disabled = true;
ready();
attempt(refresh);
