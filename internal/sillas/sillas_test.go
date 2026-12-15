package sillas_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"modulo/internal/sillas"
	"modulo/kit/sale"
	"modulo/kit/saletest"
	"modulo/migrations"
)

type module struct {
	core   *saletest.Core
	db     *pgxpool.Pool
	sillas *sillas.Service
	routes *http.ServeMux
	logs   *bytes.Buffer
}

func newModule(t *testing.T) module {
	t.Helper()
	db, core := saletest.DB(t, migrations.FS), saletest.NewCore(t)
	origins := sale.Origins{Customer: "https://sale.example", Team: "https://cobros.example", Merchant: "https://negocio.example"}
	logs := &bytes.Buffer{}
	service := sillas.New(db, core.Client(t, "sillas"), origins, slog.New(slog.NewTextHandler(logs, nil)))
	routes := http.NewServeMux()
	service.Routes(routes)
	return module{core: core, db: db, sillas: service, routes: routes, logs: logs}
}

func (m module) do(method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	m.routes.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func (m module) teamCharge(install uuid.UUID, body string) *httptest.ResponseRecorder {
	m.core.SignInTeam(&sale.Team{InstallID: install})
	return m.do("POST", "/team/charges", body)
}

func (m module) customerCharge(install uuid.UUID, body string) *httptest.ResponseRecorder {
	m.core.OpenAsCustomer(&sale.Customer{InstallID: install})
	return m.do("POST", "/charges", body)
}

func (m module) addStaff(t *testing.T, install uuid.UUID, body string) uuid.UUID {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	w := m.do("POST", "/settings/staff", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("add staff %s: %d %s", body, w.Code, w.Body)
	}
	return createdID(t, w)
}

func (m module) addService(t *testing.T, install uuid.UUID, body string) uuid.UUID {
	t.Helper()
	m.core.SignIn(&sale.Merchant{InstallID: install})
	w := m.do("POST", "/settings/services", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("add service %s: %d %s", body, w.Code, w.Body)
	}
	return createdID(t, w)
}

func createdID(t *testing.T, w *httptest.ResponseRecorder) uuid.UUID {
	t.Helper()
	var created struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func (m module) receiver(t *testing.T) http.Handler {
	t.Helper()
	receiver, err := sale.Receiver(m.db, slog.New(slog.NewTextHandler(io.Discard, nil)), "sillas", saletest.Secret,
		m.sillas.EventHandlers())
	if err != nil {
		t.Fatal(err)
	}
	return receiver
}

func teamChargeBody(install, staff, service uuid.UUID, extras []uuid.UUID, amount int64) string {
	extraJSON, err := json.Marshal(extras)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf(`{"install_id":%q,"staff_id":%q,"service_id":%q,"extra_ids":%s,"amount_cents":%d}`,
		install, staff, service, extraJSON, amount)
}

func TestStaffNicknameDuplicatesAreRejectedWhenActive(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	first := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	second := m.addStaff(t, install, `{"nickname":"Lupita","percent":40}`)

	m.core.SignIn(&sale.Merchant{InstallID: install})
	for _, request := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/settings/staff", `{"nickname":"  beto  ","percent":30}`},
		{http.MethodPut, "/settings/staff/" + second.String(), `{"nickname":" BETO ","percent":30}`},
	} {
		w := m.do(request.method, request.path, request.body)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Ya tienes a alguien con ese apodo.") {
			t.Fatalf("duplicate staff request: %d %s", w.Code, w.Body)
		}
	}

	m.addStaff(t, uuid.New(), `{"nickname":"beto","percent":50}`)
	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do("DELETE", "/settings/staff/"+first.String(), ""); w.Code != http.StatusNoContent {
		t.Fatalf("deactivate staff: %d %s", w.Code, w.Body)
	}
	if w := m.do("POST", "/settings/staff", `{"nickname":" Beto ","percent":50}`); w.Code != http.StatusCreated {
		t.Fatalf("reusing inactive nickname: %d %s", w.Code, w.Body)
	}
}

func TestServiceNamesAreUniqueWithinKind(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	otherService := m.addService(t, install, `{"name":"Peinado","price_cents":12000,"kind":"service"}`)
	m.addService(t, install, `{"name":"Cera","price_cents":2500,"kind":"extra"}`)
	otherExtra := m.addService(t, install, `{"name":"Gel","price_cents":1500,"kind":"extra"}`)

	m.core.SignIn(&sale.Merchant{InstallID: install})
	for _, request := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/settings/services", `{"name":" corte ","price_cents":100,"kind":"service"}`},
		{http.MethodPut, "/settings/services/" + otherService.String(), `{"name":" CORTE ","price_cents":100,"kind":"service"}`},
		{http.MethodPost, "/settings/services", `{"name":" cERA ","price_cents":100,"kind":"extra"}`},
		{http.MethodPut, "/settings/services/" + otherExtra.String(), `{"name":" CERA ","price_cents":100,"kind":"extra"}`},
	} {
		w := m.do(request.method, request.path, request.body)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Ya tienes una opción con ese nombre.") {
			t.Fatalf("duplicate service request: %d %s", w.Code, w.Body)
		}
	}
	if w := m.do("POST", "/settings/services", `{"name":"Corte","price_cents":100,"kind":"extra"}`); w.Code != http.StatusCreated {
		t.Fatalf("same name in another kind: %d %s", w.Code, w.Body)
	}
}

func TestTeamChargeUsesServerPricesAndCopiesCommission(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	extraID := m.addService(t, install, `{"name":"Cera","price_cents":2500,"kind":"extra"}`)

	w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, []uuid.UUID{extraID}, 1))
	if w.Code != http.StatusCreated {
		t.Fatalf("charge: %d %s", w.Code, w.Body)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 1 || proposals[0].AmountCents != 20500 || proposals[0].Concept != "Corte · Beto" {
		t.Fatalf("proposal %+v, want 20500 cents for Corte · Beto", proposals)
	}
	if len(proposals[0].Metadata["charge_id"]) == 0 {
		t.Fatalf("proposal metadata %v has no charge_id", proposals[0].Metadata)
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
	if gotStaff != staffID || percent != 50 || serviceCents != 20500 || tipCents != 0 || source != "team" {
		t.Errorf("saved charge = %s %d%%, %d cents + %d tip, source %s", gotStaff, percent, serviceCents, tipCents, source)
	}
	for _, name := range []string{"Corte", "Cera"} {
		if !strings.Contains(string(lines), name) {
			t.Errorf("saved lines %s do not include %q", lines, name)
		}
	}

	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do("PUT", "/settings/staff/"+staffID.String(), `{"nickname":"Beto","percent":80}`); w.Code != http.StatusNoContent {
		t.Fatalf("edit staff: %d %s", w.Code, w.Body)
	}
	if err := m.db.QueryRow(t.Context(), `SELECT percent FROM charges WHERE id = $1`, proposals[0].Metadata["charge_id"]).Scan(&percent); err != nil {
		t.Fatal(err)
	}
	if percent != 50 {
		t.Errorf("saved commission changed to %d%% after editing the person", percent)
	}
}

func TestAnotherMerchantCannotReadOrChangePrivateCatalog(t *testing.T) {
	m := newModule(t)
	owner, other := uuid.New(), uuid.New()
	ownStaff := m.addStaff(t, owner, `{"nickname":"Beto","percent":50}`)
	otherStaff := m.addStaff(t, other, `{"nickname":"Lupita","percent":40}`)
	ownService := m.addService(t, owner, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	m.addService(t, other, `{"name":"Manicure","price_cents":12000,"kind":"service"}`)

	m.core.SignIn(&sale.Merchant{InstallID: other})
	w := m.do("GET", "/settings/staff", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Lupita") || strings.Contains(w.Body.String(), "Beto") {
		t.Errorf("other merchant's staff list: %d %s", w.Code, w.Body)
	}
	w = m.do("GET", "/settings/services", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Manicure") || strings.Contains(w.Body.String(), "Corte") {
		t.Errorf("other merchant's service list: %d %s", w.Code, w.Body)
	}
	if w := m.do("PUT", "/settings/staff/"+ownStaff.String(), `{"nickname":"Ajeno","percent":1}`); w.Code != http.StatusNotFound {
		t.Errorf("changed another merchant's staff: %d %s", w.Code, w.Body)
	}
	if w := m.do("PUT", "/settings/services/"+ownService.String(), `{"name":"Ajeno","price_cents":100,"kind":"service"}`); w.Code != http.StatusNotFound {
		t.Errorf("changed another merchant's service: %d %s", w.Code, w.Body)
	}
	if w := m.do("DELETE", "/settings/services/"+ownService.String(), ""); w.Code != http.StatusNotFound {
		t.Errorf("removed another merchant's service: %d %s", w.Code, w.Body)
	}

	catalog := m.do("GET", "/catalog?install_id="+owner.String(), "")
	if catalog.Code != http.StatusOK || !strings.Contains(catalog.Body.String(), `"nickname":"Beto"`) || strings.Contains(catalog.Body.String(), `"percent"`) {
		t.Errorf("public catalog should only expose names and prices: %d %s", catalog.Code, catalog.Body)
	}

	m.core.SignIn(nil)
	if w := m.do("GET", "/settings/services", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("read catalog without a pass: %d", w.Code)
	}
	if w := m.do("POST", "/settings/staff", `{"nickname":"Sin pase","percent":10}`); w.Code != http.StatusUnauthorized {
		t.Errorf("changed catalog without a pass: %d", w.Code)
	}
	if ownStaff == otherStaff {
		t.Fatal("staff IDs unexpectedly match")
	}
}

func TestPaymentPaidIsIdempotentAndKeepsTheProposedTotal(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, nil, 1))
	if w.Code != http.StatusCreated {
		t.Fatalf("charge: %d %s", w.Code, w.Body)
	}
	proposal := m.core.Proposals()[0]
	chargeID, err := uuid.Parse(proposal.Metadata["charge_id"])
	if err != nil {
		t.Fatal(err)
	}

	receiver := m.receiver(t)
	payment := sale.Payment{InstallID: install, PaymentID: uuid.New(), AmountCents: 1, Metadata: proposal.Metadata}
	firstPaymentID := payment.PaymentID
	if status := saletest.SendEvent(t, receiver, "evt_sillas_paid", sale.PaymentPaid, payment); status != http.StatusNoContent {
		t.Fatalf("payment.paid: %d", status)
	}
	if status := saletest.SendEvent(t, receiver, "evt_sillas_paid", sale.PaymentPaid, payment); status != http.StatusNoContent {
		t.Fatalf("repeated event: %d", status)
	}
	payment.PaymentID = uuid.New()
	if status := saletest.SendEvent(t, receiver, "evt_sillas_paid_again", sale.PaymentPaid, payment); status != http.StatusNoContent {
		t.Fatalf("repeated payment with a new event id: %d", status)
	}

	var gotPayment uuid.UUID
	var paidAt sql.NullString
	var serviceCents int64
	err = m.db.QueryRow(t.Context(), `SELECT payment_id, paid_at::text, service_cents FROM charges WHERE id = $1 AND install_id = $2`,
		chargeID, install).Scan(&gotPayment, &paidAt, &serviceCents)
	if err != nil {
		t.Fatal(err)
	}
	if gotPayment != firstPaymentID {
		t.Errorf("payment ID changed from %s to %s after a repeated event", firstPaymentID, gotPayment)
	}
	if !paidAt.Valid || serviceCents != 18000 {
		t.Errorf("paid_at = %v, saved total = %d; want a paid charge for 18000 cents", paidAt, serviceCents)
	}
}

func TestInactiveStaffAndServicesCannotBeCharged(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	inactiveServiceID := m.addService(t, install, `{"name":"Cepillado","price_cents":9000,"kind":"service"}`)
	extraID := m.addService(t, install, `{"name":"Cera","price_cents":2500,"kind":"extra"}`)

	m.core.SignIn(&sale.Merchant{InstallID: install})
	for _, path := range []string{
		"/settings/staff/" + staffID.String(),
		"/settings/services/" + inactiveServiceID.String(),
		"/settings/services/" + extraID.String(),
	} {
		if w := m.do("DELETE", path, ""); w.Code != http.StatusNoContent {
			t.Fatalf("deactivate %s: %d %s", path, w.Code, w.Body)
		}
	}
	catalog := m.do("GET", "/catalog?install_id="+install.String(), "")
	for _, inactive := range []string{`"nickname":"Beto"`, `"name":"Cepillado"`, `"name":"Cera"`} {
		if strings.Contains(catalog.Body.String(), inactive) {
			t.Errorf("inactive item appears in public catalog: %s", catalog.Body)
		}
	}
	if w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, nil, 0)); w.Code != http.StatusConflict {
		t.Errorf("inactive staff was charged: %d %s", w.Code, w.Body)
	}

	staffID = m.addStaff(t, install, `{"nickname":"Lupita","percent":45}`)
	if w := m.teamCharge(install, teamChargeBody(install, staffID, inactiveServiceID, nil, 0)); w.Code != http.StatusConflict {
		t.Errorf("inactive service was charged: %d %s", w.Code, w.Body)
	}
	if w := m.teamCharge(install, teamChargeBody(install, staffID, serviceID, []uuid.UUID{extraID}, 0)); w.Code != http.StatusConflict {
		t.Errorf("inactive extra was charged: %d %s", w.Code, w.Body)
	}
	if got := len(m.core.Proposals()); got != 0 {
		t.Errorf("%d invalid charges reached SALE", got)
	}
}

func TestCatalogLimitsAndChargeExtraLimit(t *testing.T) {
	m := newModule(t)
	install := uuid.New()
	m.core.SignIn(&sale.Merchant{InstallID: install})

	for body, want := range map[string]int{
		`{"nickname":"B"}`:             http.StatusBadRequest,
		`{"nickname":"","percent":50}`: http.StatusBadRequest,
		`{"nickname":"` + strings.Repeat("ñ", 21) + `","percent":50}`: http.StatusBadRequest,
		`{"nickname":"B","percent":-1}`:                               http.StatusBadRequest,
		`{"nickname":"B","percent":101}`:                              http.StatusBadRequest,
		`{"nickname":"` + strings.Repeat("ñ", 20) + `","percent":0}`:  http.StatusCreated,
		`{"nickname":"Chuy","percent":100}`:                           http.StatusCreated,
	} {
		w := m.do("POST", "/settings/staff", body)
		if w.Code != want {
			t.Errorf("staff %s: %d, want %d (%s)", body, w.Code, want, w.Body)
		}
	}

	for body, want := range map[string]int{
		`{"name":"","price_cents":100,"kind":"service"}`:                                    http.StatusBadRequest,
		`{"name":"` + strings.Repeat("ñ", 41) + `","price_cents":100,"kind":"service"}`:     http.StatusBadRequest,
		`{"name":"X","price_cents":99,"kind":"service"}`:                                    http.StatusBadRequest,
		`{"name":"X","price_cents":2000001,"kind":"service"}`:                               http.StatusBadRequest,
		`{"name":"X","price_cents":100,"kind":"unknown"}`:                                   http.StatusBadRequest,
		`{"name":"` + strings.Repeat("ñ", 40) + `","price_cents":2000000,"kind":"service"}`: http.StatusCreated,
		`{"name":"X","price_cents":100,"kind":"extra"}`:                                     http.StatusCreated,
	} {
		w := m.do("POST", "/settings/services", body)
		if w.Code != want {
			t.Errorf("service %s: %d, want %d (%s)", body, w.Code, want, w.Body)
		}
	}

	for i := range 28 {
		if _, err := m.db.Exec(t.Context(), `
			INSERT INTO staff (id, install_id, nickname, percent) VALUES ($1, $2, $3, 50)`,
			uuid.New(), install, fmt.Sprintf("Persona %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if w := m.do("POST", "/settings/staff", `{"nickname":"Límite","percent":50}`); w.Code != http.StatusBadRequest {
		t.Errorf("more than 30 active staff: %d %s", w.Code, w.Body)
	}

	for i := range 99 {
		if _, err := m.db.Exec(t.Context(), `
			INSERT INTO services (id, install_id, name, price_cents, kind) VALUES ($1, $2, $3, 100, 'service')`,
			uuid.New(), install, fmt.Sprintf("Servicio %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if w := m.do("POST", "/settings/services", `{"name":"Límite","price_cents":100,"kind":"service"}`); w.Code != http.StatusBadRequest {
		t.Errorf("more than 100 active services: %d %s", w.Code, w.Body)
	}

	for i := range 19 {
		if _, err := m.db.Exec(t.Context(), `
			INSERT INTO services (id, install_id, name, price_cents, kind) VALUES ($1, $2, $3, 100, 'extra')`,
			uuid.New(), install, fmt.Sprintf("Extra %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if w := m.do("POST", "/settings/services", `{"name":"Límite","price_cents":100,"kind":"extra"}`); w.Code != http.StatusBadRequest {
		t.Errorf("more than 20 active extras: %d %s", w.Code, w.Body)
	}

	extras := make([]uuid.UUID, 6)
	for i := range extras {
		extras[i] = m.addService(t, uuid.New(), `{"name":"Extra","price_cents":100,"kind":"extra"}`)
	}
	otherInstall := uuid.New()
	staffID := m.addStaff(t, otherInstall, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, otherInstall, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	for _, extra := range extras {
		if _, err := m.db.Exec(t.Context(), `
			UPDATE services SET install_id = $2 WHERE id = $1`, extra, otherInstall); err != nil {
			t.Fatal(err)
		}
	}
	if w := m.teamCharge(otherInstall, teamChargeBody(otherInstall, staffID, serviceID, extras[:5], 0)); w.Code != http.StatusCreated {
		t.Errorf("five extras should be allowed: %d %s", w.Code, w.Body)
	}
	if w := m.teamCharge(otherInstall, teamChargeBody(otherInstall, staffID, serviceID, extras, 0)); w.Code != http.StatusBadRequest {
		t.Errorf("six extras should be rejected: %d %s", w.Code, w.Body)
	}
}
