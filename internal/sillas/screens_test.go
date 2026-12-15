package sillas_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"modulo/internal/sillas"
	"modulo/kit/sale"
	"modulo/kit/saletest"
)

func TestCustomerPassIsRejectedOnTheTeamRoute(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)

	// SALE only knows this pass as a customer one: it has no team session.
	m.core.SignInTeam(nil)
	m.core.OpenAsCustomer(&sale.Customer{InstallID: install})
	w := m.do("POST", "/team/charges", teamChargeBody(install, staffID, serviceID, nil, 0))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("customer pass on the team route: %d %s, want 401", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Errorf("%d charges reached SALE with a customer pass", got)
	}
	var saved int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM charges WHERE install_id = $1`, install).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved != 0 {
		t.Errorf("%d charges saved with a customer pass", saved)
	}
}

func TestTeamPassIsRejectedOnTheCustomerRoute(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)

	m.core.OpenAsCustomer(nil)
	m.core.SignInTeam(&sale.Team{InstallID: install})
	w := m.do("POST", "/charges", customerChargeBody(install, staffID, serviceID, 0, nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("team pass on the customer route: %d %s, want 401", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Errorf("%d charges reached SALE with a team pass", got)
	}
}

func TestChargesProposeFromTheirOwnScreen(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)

	if w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, nil, 0)); w.Code != http.StatusCreated {
		t.Fatalf("team charge: %d %s", w.Code, w.Body)
	}
	setTips(t, m, install, []int64{2000})
	if w := m.customerCharge(install, customerChargeBody(install, staffID, serviceID, 2000, nil)); w.Code != http.StatusCreated {
		t.Fatalf("customer charge: %d %s", w.Code, w.Body)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 2 || proposals[0].Screen != sale.TeamScreen || proposals[1].Screen != sale.CustomerScreen {
		t.Fatalf("proposal screens = %+v, want team then customer", proposals)
	}
}

func TestTeamChargeUsesTheInstallOfThePassNotTheBody(t *testing.T) {
	m := newModule(t)
	install, other := uuid.New(), uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)

	// The pass belongs to another business: the catalog of the install in the body must not be reachable.
	w := m.teamCharge(other, teamChargeBody(install, staffID, serviceID, nil, 0))
	if w.Code != http.StatusConflict {
		t.Fatalf("charge for another business's catalog: %d %s, want 409", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Errorf("%d charges reached SALE", got)
	}
}

func TestPaymentForAMissingChargeIsLogged(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	missing := uuid.New()
	payment := sale.Payment{
		InstallID: install, PaymentID: uuid.New(), AmountCents: 20000, PayerRef: "payer-secret-ref",
		Metadata: map[string]string{"charge_id": missing.String()},
	}
	if status := saletest.SendEvent(t, m.receiver(t), "evt_missing_charge", sale.PaymentPaid, payment); status != http.StatusNoContent {
		t.Fatalf("payment.paid: %d", status)
	}
	logs := m.logs.String()
	if !strings.Contains(logs, "level=ERROR") || !strings.Contains(logs, missing.String()) {
		t.Errorf("a payment for a charge with no row was not logged as an error: %q", logs)
	}
	if strings.Contains(logs, "payer-secret-ref") {
		t.Errorf("payer data leaked into the logs: %q", logs)
	}
}

func TestRepeatedPaymentIsNotLoggedAsMissing(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	if w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, nil, 0)); w.Code != http.StatusCreated {
		t.Fatalf("charge: %d %s", w.Code, w.Body)
	}
	metadata := m.core.Proposals()[0].Metadata
	receiver := m.receiver(t)
	for _, event := range []string{"evt_first", "evt_second"} {
		payment := sale.Payment{InstallID: install, PaymentID: uuid.New(), AmountCents: 18000, Metadata: metadata}
		if status := saletest.SendEvent(t, receiver, event, sale.PaymentPaid, payment); status != http.StatusNoContent {
			t.Fatalf("%s: %d", event, status)
		}
	}
	if logs := m.logs.String(); strings.Contains(logs, "level=ERROR") {
		t.Errorf("a repeated payment was logged as an error: %q", logs)
	}
}

func TestClosedOutsideCountsApartFromSALEAndCannotBeDeletedAsCash(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	if w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, nil, 0)); w.Code != http.StatusCreated {
		t.Fatalf("charge: %d %s", w.Code, w.Body)
	}
	metadata := m.core.Proposals()[0].Metadata
	closed := sale.Payment{InstallID: install, PaymentID: uuid.New(), AmountCents: 18000, Metadata: metadata}
	if status := saletest.SendEvent(t, m.receiver(t), "evt_closed", sillas.EventClosedOutside, closed); status != http.StatusNoContent {
		t.Fatalf("payment.closed_outside: %d", status)
	}

	var source string
	var paid, noPayment bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT source, paid_at IS NOT NULL, payment_id IS NULL FROM charges WHERE id = $1 AND install_id = $2`,
		metadata["charge_id"], install,
	).Scan(&source, &paid, &noPayment); err != nil {
		t.Fatal(err)
	}
	if source != "outside" || !paid || !noPayment {
		t.Errorf("closed charge: source %q, paid %t, no payment %t; want an outside charge with no SALE payment", source, paid, noPayment)
	}

	report := readWeek(t, m, install, "")
	if report.CashCents != 18000 || report.SaleCents != 0 || len(report.Items) != 1 || report.Items[0].Source != "outside" {
		t.Errorf("week: cash %d, SALE %d, items %+v; want it counted apart from SALE as outside", report.CashCents, report.SaleCents, report.Items)
	}
	if person := personInWeek(t, report, "Beto"); person.OwedCents != 9000 {
		t.Errorf("owed %d, want 9000", person.OwedCents)
	}
	if w := m.do(http.MethodDelete, "/settings/cash/"+metadata["charge_id"], ""); w.Code != http.StatusNotFound {
		t.Errorf("deleting a charge closed outside SALE as cash: %d %s", w.Code, w.Body)
	}
}
