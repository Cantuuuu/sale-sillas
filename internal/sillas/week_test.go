package sillas_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"modulo/kit/sale"
	"modulo/kit/saletest"
)

type weekReport struct {
	Start      string       `json:"start"`
	End        string       `json:"end"`
	Prev       string       `json:"prev"`
	Next       string       `json:"next"`
	Current    bool         `json:"current"`
	Charges    int          `json:"charges"`
	SalesCents int64        `json:"sales_cents"`
	SaleCents  int64        `json:"sale_cents"`
	CashCents  int64        `json:"cash_cents"`
	TipsCents  int64        `json:"tips_cents"`
	People     []weekPerson `json:"people"`
	Items      []weekItem   `json:"items"`
}

type weekPerson struct {
	StaffID         uuid.UUID   `json:"staff_id"`
	Nickname        string      `json:"nickname"`
	Active          *bool       `json:"active"`
	Charges         int         `json:"charges"`
	CashCharges     int         `json:"cash_charges"`
	SalesCents      int64       `json:"sales_cents"`
	Percents        []int       `json:"percents"`
	CommissionCents int64       `json:"commission_cents"`
	TipsCents       int64       `json:"tips_cents"`
	OwedCents       int64       `json:"owed_cents"`
	PendingCents    int64       `json:"pending_cents"`
	Payout          *weekPayout `json:"payout"`
}

type weekPayout struct {
	AmountCents int64     `json:"amount_cents"`
	PaidAt      time.Time `json:"paid_at"`
}

type weekItem struct {
	ID           uuid.UUID `json:"id"`
	PaidAt       time.Time `json:"paid_at"`
	Concept      string    `json:"concept"`
	StaffID      uuid.UUID `json:"staff_id"`
	Nickname     string    `json:"nickname"`
	ServiceCents int64     `json:"service_cents"`
	TipCents     int64     `json:"tip_cents"`
	Source       string    `json:"source"`
}

func proposeTeamCharge(t *testing.T, m module, install, staffID, serviceID uuid.UUID) (uuid.UUID, map[string]string) {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	before := len(m.core.Proposals())
	w := m.do(http.MethodPost, "/team/charges", teamChargeBody(install, staffID, serviceID, nil, 1))
	if w.Code != http.StatusCreated {
		t.Fatalf("team charge: %d %s", w.Code, w.Body)
	}
	proposals := m.core.Proposals()
	if len(proposals) != before+1 {
		t.Fatalf("proposals = %d, want %d", len(proposals), before+1)
	}
	proposal := proposals[len(proposals)-1]
	id, err := uuid.Parse(proposal.Metadata["charge_id"])
	if err != nil {
		t.Fatal(err)
	}
	return id, proposal.Metadata
}

func proposeCustomerCharge(t *testing.T, m module, install, staffID, serviceID uuid.UUID, tip int64) (uuid.UUID, map[string]string) {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	before := len(m.core.Proposals())
	w := m.do(http.MethodPost, "/charges", customerChargeBody(install, staffID, serviceID, tip, nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("customer charge: %d %s", w.Code, w.Body)
	}
	proposals := m.core.Proposals()
	if len(proposals) != before+1 {
		t.Fatalf("proposals = %d, want %d", len(proposals), before+1)
	}
	proposal := proposals[len(proposals)-1]
	id, err := uuid.Parse(proposal.Metadata["charge_id"])
	if err != nil {
		t.Fatal(err)
	}
	return id, proposal.Metadata
}

func markChargePaid(t *testing.T, m module, install uuid.UUID, metadata map[string]string, paidAt time.Time) {
	t.Helper()
	eventID := uuid.NewString()
	payment := sale.Payment{
		InstallID:   install,
		PaymentID:   uuid.New(),
		AmountCents: 1,
		Metadata:    metadata,
	}
	body, err := json.Marshal(map[string]any{
		"id":         eventID,
		"type":       sale.PaymentPaid,
		"created_at": paidAt,
		"data":       payment,
	})
	if err != nil {
		t.Fatal(err)
	}
	signer, err := standardwebhooks.NewWebhook(saletest.Secret)
	if err != nil {
		t.Fatal(err)
	}
	signedAt := time.Now()
	signature, err := signer.Sign(eventID, signedAt, body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(string(body)))
	request.Header.Set(standardwebhooks.HeaderWebhookID, eventID)
	request.Header.Set(standardwebhooks.HeaderWebhookTimestamp, strconv.FormatInt(signedAt.Unix(), 10))
	request.Header.Set(standardwebhooks.HeaderWebhookSignature, signature)
	response := httptest.NewRecorder()
	m.receiver(t).ServeHTTP(response, request)
	if status := response.Code; status != http.StatusNoContent {
		t.Fatalf("payment.paid: %d", status)
	}
}

func readWeek(t *testing.T, m module, install uuid.UUID, start string) weekReport {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	path := "/settings/week"
	if start != "" {
		path += "?start=" + start
	}
	w := m.do(http.MethodGet, path, "")
	if w.Code != http.StatusOK {
		t.Fatalf("read week %q: %d %s", start, w.Code, w.Body)
	}
	var report weekReport
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func personInWeek(t *testing.T, report weekReport, nickname string) weekPerson {
	t.Helper()
	for _, person := range report.People {
		if person.Nickname == nickname {
			return person
		}
	}
	t.Fatalf("week has no person %q: %+v", nickname, report.People)
	return weekPerson{}
}

func TestWeekAggregationUsesPaidChargesRoundedCopiedPercentAndTips(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	beto := m.addStaff(t, install, `{"nickname":"Beto","percent":45}`)
	lupita := m.addStaff(t, install, `{"nickname":"Lupita","percent":50}`)
	mecha := m.addService(t, install, `{"name":"Mecha","price_cents":18050,"kind":"service"}`)
	mini := m.addService(t, install, `{"name":"Mini","price_cents":125,"kind":"service"}`)
	setTips(t, m, install, []int64{2000})

	betoID, betoMetadata := proposeTeamCharge(t, m, install, beto, mecha)
	markChargePaid(t, m, install, betoMetadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodPut, "/settings/staff/"+beto.String(), `{"nickname":"Beto","percent":90}`); w.Code != http.StatusNoContent {
		t.Fatalf("edit Beto: %d %s", w.Code, w.Body)
	}
	_, _ = proposeTeamCharge(t, m, install, beto, mecha)
	lupitaID, lupitaMetadata := proposeCustomerCharge(t, m, install, lupita, mini, 2000)
	markChargePaid(t, m, install, lupitaMetadata, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))

	report := readWeek(t, m, install, "2026-12-14")
	if report.Start != "2026-12-14" || report.End != "2026-12-20" || report.Prev != "2026-12-07" || report.Next != "2026-12-21" {
		t.Errorf("week dates = %s..%s prev %s next %s", report.Start, report.End, report.Prev, report.Next)
	}
	if report.Charges != 2 || report.SalesCents != 18175 || report.TipsCents != 2000 {
		t.Errorf("summary = %d charges, %d sales, %d tips", report.Charges, report.SalesCents, report.TipsCents)
	}
	if len(report.Items) != 2 || report.Items[0].ID != lupitaID || report.Items[0].Concept != "Mini" || report.Items[0].Source != "customer" {
		t.Errorf("week items = %+v", report.Items)
	}
	if len(report.Items) == 2 && report.Items[1].ID != betoID {
		t.Errorf("older item id = %s, want %s", report.Items[1].ID, betoID)
	}
	betoPerson := personInWeek(t, report, "Beto")
	if betoPerson.StaffID != beto || betoPerson.Charges != 1 || betoPerson.SalesCents != 18050 ||
		fmt.Sprint(betoPerson.Percents) != "[45]" || betoPerson.CommissionCents != 8123 ||
		betoPerson.TipsCents != 0 || betoPerson.OwedCents != 8123 || betoPerson.PendingCents != 0 {
		t.Errorf("Beto's cut = %+v", betoPerson)
	}
	lupitaPerson := personInWeek(t, report, "Lupita")
	if lupitaPerson.StaffID != lupita || lupitaPerson.Charges != 1 || lupitaPerson.SalesCents != 125 ||
		fmt.Sprint(lupitaPerson.Percents) != "[50]" || lupitaPerson.CommissionCents != 63 ||
		lupitaPerson.TipsCents != 2000 || lupitaPerson.OwedCents != 2063 || lupitaPerson.PendingCents != 0 {
		t.Errorf("Lupita's cut = %+v", lupitaPerson)
	}
}

func TestWeekIncludesInactiveStaffWithChargesAsInactive(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	_, metadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, metadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))

	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodDelete, "/settings/staff/"+staffID.String(), ""); w.Code != http.StatusNoContent {
		t.Fatalf("deactivate Beto: %d %s", w.Code, w.Body)
	}

	person := personInWeek(t, readWeek(t, m, install, "2026-12-14"), "Beto")
	if person.Active == nil || *person.Active {
		t.Errorf("inactive Beto state = %v, want false", person.Active)
	}
}

func TestWeekUsesMexicoCityBoundariesAndValidatesStart(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	for _, paidAt := range []time.Time{
		time.Date(2026, 12, 21, 5, 59, 59, 0, time.UTC),
		time.Date(2026, 12, 21, 6, 0, 0, 0, time.UTC),
	} {
		_, metadata := proposeTeamCharge(t, m, install, staffID, serviceID)
		markChargePaid(t, m, install, metadata, paidAt)
	}

	before := readWeek(t, m, install, "2026-12-14")
	after := readWeek(t, m, install, "2026-12-21")
	if before.Charges != 1 || after.Charges != 1 {
		t.Errorf("Mexico City boundary charges = %d before, %d after", before.Charges, after.Charges)
	}

	m.core.SignIn(&sale.Merchant{InstallID: install})
	for _, start := range []string{"2026-12-15", "not-a-date", "2026-02-30"} {
		w := m.do(http.MethodGet, "/settings/week?start="+start, "")
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Revisa la semana.") {
			t.Errorf("invalid week %q: %d %s", start, w.Code, w.Body)
		}
	}

	var current string
	if err := m.db.QueryRow(t.Context(), `
		SELECT date_trunc('week', now() AT TIME ZONE 'America/Mexico_City')::date::text`).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if report := readWeek(t, m, install, ""); report.Start != current {
		t.Errorf("default week = %s, want %s", report.Start, current)
	}
}

func TestWeekMarksOnlyCurrentWeek(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	current := readWeek(t, m, install, "")
	if !current.Current {
		t.Fatal("current week was not marked current")
	}
	previous := readWeek(t, m, install, current.Prev)
	if previous.Current {
		t.Fatal("previous week was marked current")
	}
}

func TestPayoutStoresCurrentOwedAmountAndCanBeDeleted(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	chargeID, metadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, metadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))

	m.core.SignIn(&sale.Merchant{InstallID: install})
	path := "/settings/payouts/" + staffID.String() + "?week=2026-12-14"
	if w := m.do(http.MethodPut, path, `{"amount_cents":9000}`); w.Code != http.StatusNoContent {
		t.Fatalf("mark payout: %d %s", w.Code, w.Body)
	}
	report := readWeek(t, m, install, "2026-12-14")
	payout := personInWeek(t, report, "Beto").Payout
	if payout == nil || payout.AmountCents != 9000 || payout.PaidAt.IsZero() {
		t.Errorf("payout = %+v, want 9000 cents with a paid timestamp", payout)
	}
	if chargeID == uuid.Nil {
		t.Fatal("paid charge has a nil id")
	}

	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodDelete, path, ""); w.Code != http.StatusNoContent {
		t.Fatalf("unmark payout: %d %s", w.Code, w.Body)
	}
	if payout := personInWeek(t, readWeek(t, m, install, "2026-12-14"), "Beto").Payout; payout != nil {
		t.Errorf("payout after delete = %+v, want nil", payout)
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		body := ""
		if method == http.MethodPut {
			body = `{"amount_cents":9000}`
		}
		w := m.do(method, "/settings/payouts/"+uuid.NewString()+"?week=2026-12-14", body)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s unknown staff: %d %s", method, w.Code, w.Body)
		}
	}
}

func TestLatePaymentAfterPayoutShowsPendingAmount(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	weekStart := "2026-12-14"

	_, firstMetadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, firstMetadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	person := personInWeek(t, readWeek(t, m, install, weekStart), "Beto")

	m.core.SignIn(&sale.Merchant{InstallID: install})
	path := "/settings/payouts/" + staffID.String() + "?week=" + weekStart
	body := fmt.Sprintf(`{"amount_cents":%d}`, person.OwedCents)
	if w := m.do(http.MethodPut, path, body); w.Code != http.StatusNoContent {
		t.Fatalf("mark payout: %d %s", w.Code, w.Body)
	}

	_, lateMetadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, lateMetadata, time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	person = personInWeek(t, readWeek(t, m, install, weekStart), "Beto")

	if person.Payout == nil || person.Payout.AmountCents != 9000 {
		t.Fatalf("payout = %+v, want 9000 cents", person.Payout)
	}
	if person.OwedCents != 18000 || person.PendingCents != 9000 {
		t.Errorf("owed = %d, pending = %d, want 18000 and 9000 cents", person.OwedCents, person.PendingCents)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE charges SET service_cents = 100 WHERE install_id = $1 AND staff_id = $2`,
		install, staffID,
	); err != nil {
		t.Fatal(err)
	}
	person = personInWeek(t, readWeek(t, m, install, weekStart), "Beto")
	if person.OwedCents >= person.Payout.AmountCents || person.PendingCents != 0 {
		t.Errorf("owed = %d, pending = %d, want less than payout %d and zero pending",
			person.OwedCents, person.PendingCents, person.Payout.AmountCents)
	}
}

func TestPayoutRequiresDisplayedAmountAndRejectsStaleCut(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	weekStart := "2026-12-14"
	path := "/settings/payouts/" + staffID.String() + "?week=" + weekStart

	_, firstMetadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, firstMetadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	displayed := personInWeek(t, readWeek(t, m, install, weekStart), "Beto").OwedCents

	m.core.SignIn(&sale.Merchant{InstallID: install})
	for _, body := range []string{"", `{}`} {
		if w := m.do(http.MethodPut, path, body); w.Code != http.StatusBadRequest {
			t.Errorf("mark payout with missing amount %q: %d %s", body, w.Code, w.Body)
		}
	}

	_, secondMetadata := proposeTeamCharge(t, m, install, staffID, serviceID)
	markChargePaid(t, m, install, secondMetadata, time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC))
	staleBody := fmt.Sprintf(`{"amount_cents":%d}`, displayed)
	if w := m.do(http.MethodPut, path, staleBody); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "El corte cambió. Revísalo y vuelve a marcar.") {
		t.Fatalf("mark with stale amount: %d %s", w.Code, w.Body)
	}
	if payout := personInWeek(t, readWeek(t, m, install, weekStart), "Beto").Payout; payout != nil {
		t.Fatalf("stale amount created payout: %+v", payout)
	}

	current := personInWeek(t, readWeek(t, m, install, weekStart), "Beto").OwedCents
	currentBody := fmt.Sprintf(`{"amount_cents":%d}`, current)
	if w := m.do(http.MethodPut, path, currentBody); w.Code != http.StatusNoContent {
		t.Fatalf("mark with current amount: %d %s", w.Code, w.Body)
	}
	if payout := personInWeek(t, readWeek(t, m, install, weekStart), "Beto").Payout; payout == nil ||
		payout.AmountCents != current {
		t.Errorf("payout = %+v, want %d cents", payout, current)
	}
}

func TestReassignUsesNewPercentAndRequiresBothPeopleUnpaid(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	beto := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	lupita := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	inactive := m.addStaff(t, install, `{"nickname":"Chuy","percent":30}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	chargeID, metadata := proposeTeamCharge(t, m, install, beto, serviceID)
	markChargePaid(t, m, install, metadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))

	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodDelete, "/settings/staff/"+inactive.String(), ""); w.Code != http.StatusNoContent {
		t.Fatalf("deactivate Chuy: %d %s", w.Code, w.Body)
	}
	path := "/settings/charges/" + chargeID.String() + "/staff"
	body := fmt.Sprintf(`{"staff_id":%q}`, beto)
	if w := m.do(http.MethodPut, path, body); w.Code != http.StatusNoContent {
		t.Fatalf("same-person reassignment: %d %s", w.Code, w.Body)
	}
	body = fmt.Sprintf(`{"staff_id":%q}`, inactive)
	if w := m.do(http.MethodPut, path, body); w.Code != http.StatusNotFound {
		t.Fatalf("reassign to inactive staff: %d %s", w.Code, w.Body)
	}

	if w := m.do(http.MethodPut, "/settings/payouts/"+beto.String()+"?week=2026-12-14", `{"amount_cents":9000}`); w.Code != http.StatusNoContent {
		t.Fatalf("mark Beto paid: %d %s", w.Code, w.Body)
	}
	body = fmt.Sprintf(`{"staff_id":%q}`, lupita)
	w := m.do(http.MethodPut, path, body)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.") {
		t.Fatalf("reassign with old payout: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, "/settings/payouts/"+beto.String()+"?week=2026-12-14", ""); w.Code != http.StatusNoContent {
		t.Fatalf("unmark Beto: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPut, "/settings/payouts/"+lupita.String()+"?week=2026-12-14", `{"amount_cents":0}`); w.Code != http.StatusNoContent {
		t.Fatalf("mark Lupita paid: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPut, path, body); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Ya marcaste pagada esa semana. Desmárcala para cambiarlo.") {
		t.Fatalf("reassign with new payout: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, "/settings/payouts/"+lupita.String()+"?week=2026-12-14", ""); w.Code != http.StatusNoContent {
		t.Fatalf("unmark Lupita: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPut, path, body); w.Code != http.StatusNoContent {
		t.Fatalf("reassign: %d %s", w.Code, w.Body)
	}

	var gotStaff uuid.UUID
	var percent int
	if err := m.db.QueryRow(t.Context(), `SELECT staff_id, percent FROM charges WHERE id = $1 AND install_id = $2`,
		chargeID, install).Scan(&gotStaff, &percent); err != nil {
		t.Fatal(err)
	}
	if gotStaff != lupita || percent != 45 {
		t.Errorf("reassigned charge = %s %d%%, want Lupita at 45%%", gotStaff, percent)
	}
	report := readWeek(t, m, install, "2026-12-14")
	if report.People[0].Nickname != "Beto" || report.People[1].Nickname != "Lupita" {
		t.Errorf("people are not ordered by nickname: %+v", report.People)
	}
	if report.Items[0].StaffID != lupita || report.Items[0].Nickname != "Lupita" {
		t.Errorf("reassigned item = %+v", report.Items[0])
	}
	if personInWeek(t, report, "Lupita").CommissionCents != 8100 {
		t.Errorf("reassigned commission = %d, want 8100", personInWeek(t, report, "Lupita").CommissionCents)
	}
}

func TestAnotherMerchantCannotReadOrChangeWeeklyCut(t *testing.T) {
	m := newModule(t)
	owner, other := uuid.New(), uuid.New()
	ownerStaff := m.addStaff(t, owner, `{"nickname":"Beto","percent":50}`)
	otherStaff := m.addStaff(t, other, `{"nickname":"Lupita","percent":45}`)
	serviceID := m.addService(t, owner, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	chargeID, metadata := proposeTeamCharge(t, m, owner, ownerStaff, serviceID)
	markChargePaid(t, m, owner, metadata, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))

	report := readWeek(t, m, other, "2026-12-14")
	if report.Charges != 0 || report.SalesCents != 0 || len(report.Items) != 0 {
		t.Errorf("other merchant sees owner's week: %+v", report)
	}
	if len(report.People) != 1 || report.People[0].Nickname != "Lupita" {
		t.Errorf("other merchant sees owner's people: %+v", report.People)
	}
	m.core.SignIn(&sale.Merchant{InstallID: other})
	if w := m.do(http.MethodPut, "/settings/payouts/"+ownerStaff.String()+"?week=2026-12-14", `{"amount_cents":0}`); w.Code != http.StatusNotFound {
		t.Errorf("marked another merchant's payout: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, "/settings/payouts/"+ownerStaff.String()+"?week=2026-12-14", ""); w.Code != http.StatusNotFound {
		t.Errorf("unmarked another merchant's payout: %d %s", w.Code, w.Body)
	}
	body := fmt.Sprintf(`{"staff_id":%q}`, otherStaff)
	if w := m.do(http.MethodPut, "/settings/charges/"+chargeID.String()+"/staff", body); w.Code != http.StatusNotFound {
		t.Errorf("reassigned another merchant's charge: %d %s", w.Code, w.Body)
	}
	m.core.SignIn(nil)
	if w := m.do(http.MethodGet, "/settings/week?start=2026-12-14", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("read week without merchant access: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPut, "/settings/payouts/"+ownerStaff.String()+"?week=2026-12-14", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("mark payout without merchant access: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, "/settings/payouts/"+ownerStaff.String()+"?week=2026-12-14", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("unmark payout without merchant access: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPut, "/settings/charges/"+chargeID.String()+"/staff", body); w.Code != http.StatusUnauthorized {
		t.Errorf("reassign charge without merchant access: %d %s", w.Code, w.Body)
	}
}
