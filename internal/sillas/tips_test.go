package sillas_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

func tipsBody(amounts []int64) string {
	body, err := json.Marshal(map[string][]int64{"amounts_cents": amounts})
	if err != nil {
		panic(err)
	}
	return string(body)
}

func setTips(t *testing.T, m module, install uuid.UUID, amounts []int64) {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodPut, "/settings/tips", tipsBody(amounts)); w.Code != http.StatusNoContent {
		t.Fatalf("save tips: %d %s", w.Code, w.Body)
	}
}

func customerChargeBody(install, staff, service uuid.UUID, tip int64, extras []uuid.UUID) string {
	extraJSON, err := json.Marshal(extras)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf(
		`{"install_id":%q,"staff_id":%q,"service_id":%q,"tip_cents":%d,"extra_ids":%s,"amount_cents":1}`,
		install, staff, service, tip, extraJSON,
	)
}

func TestTipSettingsValidation(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	m.core.SignIn(&sale.Merchant{InstallID: install})

	var settings struct {
		Amounts []int64 `json:"amounts_cents"`
	}
	if w := m.do(http.MethodGet, "/settings/tips", ""); w.Code != http.StatusOK {
		t.Fatalf("get empty tips: %d %s", w.Code, w.Body)
	} else if err := json.Unmarshal(w.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Amounts == nil || len(settings.Amounts) != 0 {
		t.Fatalf("default tips = %v, want an empty array", settings.Amounts)
	}

	if w := m.do(http.MethodPut, "/settings/tips", tipsBody([]int64{5000, 2000, 3000})); w.Code != http.StatusNoContent {
		t.Fatalf("save valid tips: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodGet, "/settings/tips", ""); w.Code != http.StatusOK {
		t.Fatalf("get tips: %d %s", w.Code, w.Body)
	} else if err := json.Unmarshal(w.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(settings.Amounts); got != "[2000 3000 5000]" {
		t.Fatalf("tips = %s, want sorted amounts [2000 3000 5000]", got)
	}

	for _, body := range []string{
		tipsBody([]int64{100, 200, 300, 400}),
		tipsBody([]int64{0}),
		tipsBody([]int64{100100}),
		tipsBody([]int64{2000, 2000}),
		tipsBody([]int64{2501}),
	} {
		w := m.do(http.MethodPut, "/settings/tips", body)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Revisa los montos de propina.") {
			t.Errorf("invalid tips %s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := m.do(http.MethodPut, "/settings/tips", tipsBody([]int64{})); w.Code != http.StatusNoContent {
		t.Fatalf("clear tips: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodGet, "/settings/tips", ""); w.Code != http.StatusOK {
		t.Fatalf("get cleared tips: %d %s", w.Code, w.Body)
	} else if err := json.Unmarshal(w.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Amounts) != 0 {
		t.Errorf("cleared tips = %v", settings.Amounts)
	}
}

func TestAnotherMerchantCannotReadOrChangeTipSettings(t *testing.T) {
	m := newModule(t)
	owner, other := uuid.New(), uuid.New()
	setTips(t, m, owner, []int64{2000})

	m.core.SignIn(&sale.Merchant{InstallID: other})
	w := m.do(http.MethodGet, "/settings/tips", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"amounts_cents":[]`) {
		t.Fatalf("other merchant's tips: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPut, "/settings/tips", tipsBody([]int64{3000})); w.Code != http.StatusNoContent {
		t.Fatalf("save other merchant's tips: %d %s", w.Code, w.Body)
	}

	m.core.SignIn(&sale.Merchant{InstallID: owner})
	w = m.do(http.MethodGet, "/settings/tips", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"amounts_cents":[2000]`) {
		t.Fatalf("owner's tips changed by another merchant: %d %s", w.Code, w.Body)
	}
}

func TestCustomerChargeUsesServerPriceAndStoresTipSeparately(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	setTips(t, m, install, []int64{2000, 3000, 5000})

	w := m.do(http.MethodPost, "/charges", customerChargeBody(install, staffID, serviceID, 2000, nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("customer charge: %d %s", w.Code, w.Body)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 1 || proposals[0].AmountCents != 20000 || proposals[0].Concept != "Corte · Lupita" {
		t.Fatalf("proposal %+v, want 20000 cents for Corte · Lupita", proposals)
	}

	var gotStaff uuid.UUID
	var percent int
	var serviceCents, tipCents int64
	var source string
	var lines []byte
	err := m.db.QueryRow(t.Context(), `
		SELECT staff_id, percent, service_cents, tip_cents, source, lines
		FROM charges WHERE id = $1 AND install_id = $2`,
		proposals[0].Metadata["charge_id"], install,
	).Scan(&gotStaff, &percent, &serviceCents, &tipCents, &source, &lines)
	if err != nil {
		t.Fatal(err)
	}
	if gotStaff != staffID || percent != 45 || serviceCents != 18000 || tipCents != 2000 || source != "customer" {
		t.Errorf("saved charge = %s %d%%, %d cents + %d tip, source %s", gotStaff, percent, serviceCents, tipCents, source)
	}
	if !strings.Contains(string(lines), "Corte") || strings.Contains(string(lines), "Lupita") {
		t.Errorf("saved lines = %s, want the selected service only", lines)
	}

	var catalog struct {
		Tips []int64 `json:"tips_cents"`
	}
	w = m.do(http.MethodGet, "/catalog?install_id="+install.String(), "")
	if w.Code != http.StatusOK {
		t.Fatalf("public catalog: %d %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(catalog.Tips); got != "[2000 3000 5000]" {
		t.Errorf("public tips = %s", got)
	}
}

func TestCustomerChargeRejectsInvalidTip(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	setTips(t, m, install, []int64{2000})

	w := m.do(http.MethodPost, "/charges", customerChargeBody(install, staffID, serviceID, 3000, nil))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Revisa la propina.") {
		t.Fatalf("invalid tip: %d %s", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Fatalf("%d invalid customer charges reached SALE", got)
	}
}

func TestCustomerChargeRejectsTipWithoutConfiguredAmounts(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)

	w := m.do(http.MethodPost, "/charges", customerChargeBody(install, staffID, serviceID, 2000, nil))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Revisa la propina.") {
		t.Fatalf("unconfigured tip: %d %s", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Fatalf("%d invalid customer charges reached SALE", got)
	}
	w = m.do(http.MethodPost, "/charges", customerChargeBody(install, staffID, serviceID, 0, nil))
	if w.Code != http.StatusCreated {
		t.Fatalf("no-tip customer charge: %d %s", w.Code, w.Body)
	}
}

func TestCustomerChargeRejectsExtras(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	extraID := m.addService(t, install, `{"name":"Cera","price_cents":2500,"kind":"extra"}`)

	w := m.do(http.MethodPost, "/charges", customerChargeBody(install, staffID, serviceID, 0, []uuid.UUID{extraID}))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("customer extras: %d %s", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Fatalf("%d customer charges with extras reached SALE", got)
	}
}

func TestCustomerChargeRequiresActiveStaffAndService(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	inactiveStaff := m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	activeStaff := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	inactiveService := m.addService(t, install, `{"name":"Cepillado","price_cents":9000,"kind":"service"}`)
	setTips(t, m, install, []int64{2000})

	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodDelete, "/settings/staff/"+inactiveStaff.String(), ""); w.Code != http.StatusNoContent {
		t.Fatalf("deactivate staff: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodDelete, "/settings/services/"+inactiveService.String(), ""); w.Code != http.StatusNoContent {
		t.Fatalf("deactivate service: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPost, "/charges", customerChargeBody(install, inactiveStaff, serviceID, 2000, nil)); w.Code != http.StatusConflict {
		t.Errorf("charged with inactive staff: %d %s", w.Code, w.Body)
	}
	if w := m.do(http.MethodPost, "/charges", customerChargeBody(install, activeStaff, inactiveService, 2000, nil)); w.Code != http.StatusConflict {
		t.Errorf("charged with inactive service: %d %s", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Errorf("%d invalid customer charges reached SALE", got)
	}
}
