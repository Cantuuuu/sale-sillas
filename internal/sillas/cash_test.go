package sillas_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

func cashChargeBody(staffID, serviceID uuid.UUID, extraIDs []uuid.UUID, tipCents int64) string {
	extras, err := json.Marshal(extraIDs)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf(`{"staff_id":%q,"service_id":%q,"extra_ids":%s,"tip_cents":%d}`,
		staffID, serviceID, extras, tipCents)
}

func addCashCharge(t *testing.T, m module, install, staffID, serviceID uuid.UUID, extraIDs []uuid.UUID, tipCents int64) uuid.UUID {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	w := m.do(http.MethodPost, "/settings/cash", cashChargeBody(staffID, serviceID, extraIDs, tipCents))
	if w.Code != http.StatusCreated {
		t.Fatalf("add cash charge: %d %s", w.Code, w.Body)
	}
	return createdID(t, w)
}

func cashWeekStart(t *testing.T, m module, install, chargeID uuid.UUID) string {
	t.Helper()
	var start string
	err := m.db.QueryRow(t.Context(), `
		SELECT date_trunc('week', paid_at AT TIME ZONE 'America/Mexico_City')::date::text
		FROM charges WHERE install_id = $1 AND id = $2`,
		install, chargeID,
	).Scan(&start)
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func TestCashChargeCopiesCatalogAndSeparatesWeeklyTotals(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	extraID := m.addService(t, install, `{"name":"Cera","price_cents":2500,"kind":"extra"}`)

	cashID := addCashCharge(t, m, install, staffID, serviceID, []uuid.UUID{extraID}, 1000)
	week := cashWeekStart(t, m, install, cashID)
	var copiedStaff uuid.UUID
	var percent int
	var serviceCents, tipCents int64
	var source string
	var lines []byte
	var paidAt time.Time
	var paymentIDIsNull bool
	err := m.db.QueryRow(t.Context(), `
		SELECT staff_id, percent, service_cents, tip_cents, source, lines, paid_at, payment_id IS NULL
		FROM charges WHERE install_id = $1 AND id = $2`,
		install, cashID,
	).Scan(&copiedStaff, &percent, &serviceCents, &tipCents, &source, &lines, &paidAt, &paymentIDIsNull)
	if err != nil {
		t.Fatal(err)
	}
	if copiedStaff != staffID || percent != 50 || serviceCents != 20500 || tipCents != 1000 ||
		source != "cash" || paidAt.IsZero() || !paymentIDIsNull {
		t.Errorf("cash row = staff %s, %d%%, %d + %d, source %s, paid_at %s, payment_id_null %t",
			copiedStaff, percent, serviceCents, tipCents, source, paidAt, paymentIDIsNull)
	}
	for _, name := range []string{"Corte", "Cera"} {
		if !strings.Contains(string(lines), name) {
			t.Errorf("cash lines %s do not include %q", lines, name)
		}
	}

	_, metadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, metadata, paidAt)
	report := readWeek(t, m, install, week)
	if report.Charges != 1 || report.SaleCents != 18000 || report.CashCents != 21500 {
		t.Errorf("week totals = %d SALE charges, %d SALE cents, %d cash cents",
			report.Charges, report.SaleCents, report.CashCents)
	}
	person := personInWeek(t, report, "Beto")
	if person.Charges != 2 || person.CashCharges != 1 || person.SalesCents != 38500 ||
		person.CommissionCents != 19250 || person.TipsCents != 1000 || person.OwedCents != 20250 {
		t.Errorf("Beto's cut = %+v", person)
	}
	var cashItem *weekItem
	for i := range report.Items {
		if report.Items[i].ID == cashID {
			cashItem = &report.Items[i]
		}
	}
	if cashItem == nil || cashItem.Source != "cash" || cashItem.ServiceCents != 20500 || cashItem.TipCents != 1000 {
		t.Errorf("cash item = %+v", cashItem)
	}
}

func TestMarkPaidDoesNotChangeCashCharge(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	chargeID := addCashCharge(t, m, install, staffID, serviceID, nil, 0)

	var before time.Time
	if err := m.db.QueryRow(t.Context(), `
		SELECT paid_at FROM charges WHERE install_id = $1 AND id = $2`, install, chargeID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	markChargePaid(t, m, install, map[string]string{"charge_id": chargeID.String()}, before.Add(time.Hour))

	var after time.Time
	var paymentIDIsNull bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT paid_at, payment_id IS NULL FROM charges WHERE install_id = $1 AND id = $2`,
		install, chargeID,
	).Scan(&after, &paymentIDIsNull); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) || !paymentIDIsNull {
		t.Errorf("cash row after payment event: paid_at %s, payment_id_is_null %t", after, paymentIDIsNull)
	}
}

func TestCashTipMustBeWholePesosWithinBounds(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	m.core.SignIn(&sale.Merchant{InstallID: install})
	for _, tip := range []int64{-100, 100100, 1050} {
		w := m.do(http.MethodPost, "/settings/cash", cashChargeBody(staffID, serviceID, nil, tip))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Revisa la propina.") {
			t.Errorf("tip %d: %d %s", tip, w.Code, w.Body)
		}
	}
	var count int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM charges WHERE install_id = $1 AND source = 'cash'`, install).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("%d invalid cash charges saved", count)
	}
}

func TestCashDeleteRespectsPayoutAndOnlyDeletesCash(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	cashID := addCashCharge(t, m, install, staffID, serviceID, nil, 1000)
	week := cashWeekStart(t, m, install, cashID)

	_, metadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	var paidAt time.Time
	if err := m.db.QueryRow(t.Context(), `
		SELECT paid_at FROM charges WHERE install_id = $1 AND id = $2`, install, cashID).Scan(&paidAt); err != nil {
		t.Fatal(err)
	}
	markChargePaid(t, m, install, metadata, paidAt)
	report := readWeek(t, m, install, week)
	owed := personInWeek(t, report, "Beto").OwedCents
	payoutPath := "/settings/payouts/" + staffID.String() + "?week=" + week
	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodPut, payoutPath, fmt.Sprintf(`{"amount_cents":%d}`, owed)); w.Code != http.StatusNoContent {
		t.Fatalf("mark payout: %d %s", w.Code, w.Body)
	}
	deletePath := "/settings/cash/" + cashID.String()
	if w := m.do(http.MethodDelete, deletePath, ""); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.") {
		t.Fatalf("delete cash with payout: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, payoutPath, ""); w.Code != http.StatusNoContent {
		t.Fatalf("unmark payout: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, deletePath, ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete cash after unmarking: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, deletePath, ""); w.Code != http.StatusNotFound {
		t.Errorf("delete already deleted cash: %d %s", w.Code, w.Body)
	}

	teamID, teamMetadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, teamMetadata, paidAt)
	if w := m.do(http.MethodDelete, "/settings/cash/"+teamID.String(), ""); w.Code != http.StatusNotFound {
		t.Errorf("delete non-cash charge: %d %s", w.Code, w.Body)
	}
}

func TestCashCannotBeRecordedAfterPayoutMarked(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	_, metadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, metadata, time.Now().UTC())

	report := readWeek(t, m, install, "")
	payoutPath := "/settings/payouts/" + staffID.String() + "?week=" + report.Start
	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodPut, payoutPath, fmt.Sprintf(`{"amount_cents":%d}`, personInWeek(t, report, "Beto").OwedCents)); w.Code != http.StatusNoContent {
		t.Fatalf("mark payout: %d %s", w.Code, w.Body)
	}

	body := cashChargeBody(staffID, serviceID, nil, 0)
	w := m.do(http.MethodPost, "/settings/cash", body)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.") {
		t.Fatalf("record cash after payout: %d %s", w.Code, w.Body)
	}
	var count int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM charges WHERE install_id = $1 AND source = 'cash'`, install).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("recorded %d cash rows after payout", count)
	}
}

func TestAnotherMerchantCannotCreateOrDeleteCash(t *testing.T) {
	m := newModule(t)
	owner, other := uuid.New(), uuid.New()
	ownerStaff := m.addStaff(t, owner, `{"nickname":"Beto","percent":50}`)
	ownerService := m.addService(t, owner, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	ownerCash := addCashCharge(t, m, owner, ownerStaff, ownerService, nil, 0)

	m.core.SignIn(&sale.Merchant{InstallID: other})
	body := cashChargeBody(ownerStaff, ownerService, nil, 0)
	if w := m.do(http.MethodPost, "/settings/cash", body); w.Code == http.StatusCreated {
		t.Errorf("another merchant created a cash row for owner: %s", w.Body)
	}
	if w := m.do(http.MethodDelete, "/settings/cash/"+ownerCash.String(), ""); w.Code != http.StatusNotFound {
		t.Errorf("another merchant deleted owner's cash row: %d %s", w.Code, w.Body)
	}
	var count int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM charges WHERE install_id = $1 AND source = 'cash'`, owner).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("owner cash rows after another merchant's requests = %d, want 1", count)
	}
}
