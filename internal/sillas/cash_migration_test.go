package sillas_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"modulo/kit/sale"
	"modulo/migrations"
)

func TestCashMigrationDownRequiresNoCashRows(t *testing.T) {
	m := newModule(t)
	db := stdlib.OpenDBFromPool(m.db)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}

	// This test is about 00005; later migrations are rolled back first and reapplied at the end.
	const cashVersion = 5
	if _, err := provider.DownTo(t.Context(), cashVersion); err != nil {
		t.Fatalf("roll back to the cash migration: %v", err)
	}
	if _, err := provider.Down(t.Context()); err != nil {
		t.Fatalf("roll back without cash rows: %v", err)
	}
	if _, err := provider.UpTo(t.Context(), cashVersion); err != nil {
		t.Fatalf("reapply migration without cash rows: %v", err)
	}

	install := uuid.New()
	staffID := m.addStaff(t, install, `{"nickname":"Beto","percent":50}`)
	serviceID := m.addService(t, install, `{"name":"Corte","price_cents":18000,"kind":"service"}`)
	cashID := addCashCharge(t, m, install, staffID, serviceID, nil, 0)

	if _, err := provider.Down(t.Context()); err == nil ||
		!strings.Contains(err.Error(), "charges has cash notes; delete them before rolling back") {
		t.Fatalf("roll back with a cash row: %v", err)
	}
	var cashCount int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM charges WHERE install_id = $1 AND id = $2 AND source = 'cash'`,
		install, cashID,
	).Scan(&cashCount); err != nil {
		t.Fatal(err)
	}
	if cashCount != 1 {
		t.Fatalf("cash rows after refused rollback = %d, want 1", cashCount)
	}

	m.core.SignIn(&sale.Merchant{InstallID: install})
	if w := m.do(http.MethodDelete, "/settings/cash/"+cashID.String(), ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete cash row: %d %s", w.Code, w.Body)
	}
	if _, err := provider.Down(t.Context()); err != nil {
		t.Fatalf("roll back after deleting cash row: %v", err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("reapply migrations after deleting cash row: %v", err)
	}
}
