package sillas

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"modulo/kit/sale"
)

const (
	maxStaff        = 30
	maxServices     = 100
	maxExtras       = 20
	maxChargeExtras = 5
	maxTips         = 3
	minPriceCents   = 100
	maxPriceCents   = 2_000_000
	minTipCents     = 100
	maxTipCents     = 100_000
)

var (
	ErrInvalidStaff     = errors.New("invalid staff")
	ErrInvalidService   = errors.New("invalid service")
	ErrLimitReached     = errors.New("catalog limit reached")
	ErrDuplicateStaff   = errors.New("duplicate staff nickname")
	ErrDuplicateService = errors.New("duplicate service name")
	ErrNotFound         = errors.New("catalog item not found")
	ErrCatalogChanged   = errors.New("catalog item is inactive")
	ErrInvalidCharge    = errors.New("invalid charge")
	ErrInvalidTip       = errors.New("invalid tip")
	ErrInvalidTipConfig = errors.New("invalid tip settings")
)

type Service struct {
	db      *pgxpool.Pool
	sale    *sale.Client
	origins sale.Origins
	log     *slog.Logger
}

func New(db *pgxpool.Pool, client *sale.Client, origins sale.Origins, log *slog.Logger) *Service {
	return &Service{db: db, sale: client, origins: origins, log: log}
}

type Staff struct {
	ID       uuid.UUID `json:"id"`
	Nickname string    `json:"nickname"`
	Percent  int       `json:"percent"`
	Active   bool      `json:"active"`
}

type ServiceItem struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"price_cents"`
	Kind       string    `json:"kind"`
	Active     bool      `json:"active"`
}

type publicStaff struct {
	ID       uuid.UUID `json:"id"`
	Nickname string    `json:"nickname"`
}

type publicService struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PriceCents int64     `json:"price_cents"`
}

type chargeLine struct {
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
}

type TeamCharge struct {
	InstallID uuid.UUID   `json:"install_id"`
	StaffID   uuid.UUID   `json:"staff_id"`
	ServiceID uuid.UUID   `json:"service_id"`
	ExtraIDs  []uuid.UUID `json:"extra_ids"`
}

type CashCharge struct {
	StaffID   uuid.UUID
	ServiceID uuid.UUID
	ExtraIDs  []uuid.UUID
	TipCents  int64
}

type CustomerCharge struct {
	InstallID uuid.UUID
	StaffID   uuid.UUID
	ServiceID uuid.UUID
	TipCents  int64
}

type tipQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Service) ProposeTeam(ctx context.Context, pass string, charge TeamCharge) (string, error) {
	if charge.InstallID == uuid.Nil || charge.StaffID == uuid.Nil || charge.ServiceID == uuid.Nil || len(charge.ExtraIDs) > maxChargeExtras {
		return "", ErrInvalidCharge
	}

	var staff Staff
	var service ServiceItem
	var lines []chargeLine
	var total int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		staff, service, err = loadChargeItems(ctx, tx, charge.InstallID, charge.StaffID, charge.ServiceID)
		if err != nil {
			return err
		}
		lines, total, err = loadChargeLines(ctx, tx, charge.InstallID, service, charge.ExtraIDs)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	id := uuid.New()
	proposalID, err := s.sale.ProposeFrom(ctx, sale.TeamScreen, sale.Proposal{
		SessionToken: pass,
		InstallID:    charge.InstallID,
		AmountCents:  total,
		Concept:      conceptOf(service.Name, staff.Nickname),
		Metadata:     map[string]string{"charge_id": id.String()},
	})
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO charges (id, install_id, staff_id, percent, lines, service_cents, source)
		VALUES ($1, $2, $3, $4, $5, $6, 'team')`,
		id, charge.InstallID, staff.ID, staff.Percent, lines, total,
	); err != nil {
		return "", fmt.Errorf("save charge: %w", err)
	}
	return proposalID, nil
}

func (s *Service) RecordCash(ctx context.Context, install uuid.UUID, charge CashCharge) (uuid.UUID, error) {
	if install == uuid.Nil || charge.StaffID == uuid.Nil || charge.ServiceID == uuid.Nil || len(charge.ExtraIDs) > maxChargeExtras {
		return uuid.Nil, ErrInvalidCharge
	}
	if charge.TipCents < 0 || charge.TipCents > maxTipCents || charge.TipCents%100 != 0 {
		return uuid.Nil, ErrInvalidTip
	}

	id := uuid.New()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return fmt.Errorf("lock cash charge: %w", err)
		}
		staff, service, err := loadChargeItems(ctx, tx, install, charge.StaffID, charge.ServiceID)
		if err != nil {
			return err
		}
		var payoutExists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM payouts
				WHERE install_id = $1 AND staff_id = $2
					AND week_start = date_trunc('week', now() AT TIME ZONE 'America/Mexico_City')::date
			)`,
			install, staff.ID,
		).Scan(&payoutExists); err != nil {
			return fmt.Errorf("check cash payout: %w", err)
		}
		if payoutExists {
			return ErrPayoutConflict
		}
		lines, total, err := loadChargeLines(ctx, tx, install, service, charge.ExtraIDs)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO charges (id, install_id, staff_id, percent, lines, service_cents, tip_cents, source, paid_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'cash', now())`,
			id, install, staff.ID, staff.Percent, lines, total, charge.TipCents,
		); err != nil {
			return fmt.Errorf("save cash charge: %w", err)
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (s *Service) ProposeCustomer(ctx context.Context, pass string, charge CustomerCharge) (string, error) {
	if charge.InstallID == uuid.Nil || charge.StaffID == uuid.Nil || charge.ServiceID == uuid.Nil {
		return "", ErrInvalidCharge
	}

	var staff Staff
	var service ServiceItem
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		staff, service, err = loadChargeItems(ctx, tx, charge.InstallID, charge.StaffID, charge.ServiceID)
		if err != nil {
			return err
		}
		amounts, err := readTipAmounts(ctx, tx, charge.InstallID)
		if err != nil {
			return err
		}
		if !validTip(charge.TipCents, amounts) {
			return ErrInvalidTip
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	id := uuid.New()
	lines := []chargeLine{{Name: service.Name, PriceCents: service.PriceCents}}
	proposalID, err := s.sale.ProposeFrom(ctx, sale.CustomerScreen, sale.Proposal{
		SessionToken: pass,
		InstallID:    charge.InstallID,
		AmountCents:  service.PriceCents + charge.TipCents,
		Concept:      conceptOf(service.Name, staff.Nickname),
		Metadata:     map[string]string{"charge_id": id.String()},
	})
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO charges (id, install_id, staff_id, percent, lines, service_cents, tip_cents, source)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'customer')`,
		id, charge.InstallID, staff.ID, staff.Percent, lines, service.PriceCents, charge.TipCents,
	); err != nil {
		return "", fmt.Errorf("save customer charge: %w", err)
	}
	return proposalID, nil
}

func loadChargeItems(ctx context.Context, tx pgx.Tx, install, staffID, serviceID uuid.UUID) (Staff, ServiceItem, error) {
	var staff Staff
	err := tx.QueryRow(ctx, `
		SELECT id, nickname, percent FROM staff
		WHERE install_id = $1 AND id = $2 AND active`,
		install, staffID,
	).Scan(&staff.ID, &staff.Nickname, &staff.Percent)
	if errors.Is(err, pgx.ErrNoRows) {
		return Staff{}, ServiceItem{}, ErrCatalogChanged
	}
	if err != nil {
		return Staff{}, ServiceItem{}, fmt.Errorf("read staff: %w", err)
	}

	var service ServiceItem
	err = tx.QueryRow(ctx, `
		SELECT id, name, price_cents, kind FROM services
		WHERE install_id = $1 AND id = $2 AND kind = 'service' AND active`,
		install, serviceID,
	).Scan(&service.ID, &service.Name, &service.PriceCents, &service.Kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return Staff{}, ServiceItem{}, ErrCatalogChanged
	}
	if err != nil {
		return Staff{}, ServiceItem{}, fmt.Errorf("read service: %w", err)
	}
	return staff, service, nil
}

func loadChargeLines(ctx context.Context, tx pgx.Tx, install uuid.UUID, service ServiceItem, extraIDs []uuid.UUID) ([]chargeLine, int64, error) {
	if len(extraIDs) > maxChargeExtras {
		return nil, 0, ErrInvalidCharge
	}

	lines := make([]chargeLine, 0, 1+len(extraIDs))
	lines = append(lines, chargeLine{Name: service.Name, PriceCents: service.PriceCents})
	total := service.PriceCents
	seen := make(map[uuid.UUID]struct{}, len(extraIDs))
	for _, id := range extraIDs {
		if id == uuid.Nil {
			return nil, 0, ErrInvalidCharge
		}
		if _, exists := seen[id]; exists {
			return nil, 0, ErrInvalidCharge
		}
		seen[id] = struct{}{}
		var extra chargeLine
		err := tx.QueryRow(ctx, `
			SELECT name, price_cents FROM services
			WHERE install_id = $1 AND id = $2 AND kind = 'extra' AND active`,
			install, id,
		).Scan(&extra.Name, &extra.PriceCents)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, ErrCatalogChanged
		}
		if err != nil {
			return nil, 0, fmt.Errorf("read extra: %w", err)
		}
		lines = append(lines, extra)
		total += extra.PriceCents
	}
	return lines, total, nil
}

func readTipAmounts(ctx context.Context, queryer tipQueryer, install uuid.UUID) ([]int64, error) {
	var amounts []int64
	err := queryer.QueryRow(ctx, `
		SELECT amounts_cents FROM tip_settings WHERE install_id = $1`, install,
	).Scan(&amounts)
	if errors.Is(err, pgx.ErrNoRows) {
		return []int64{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read tip settings: %w", err)
	}
	if amounts == nil {
		amounts = []int64{}
	}
	return amounts, nil
}

func normalizeTipAmounts(amounts []int64) ([]int64, error) {
	if len(amounts) > maxTips {
		return nil, ErrInvalidTipConfig
	}
	normalized := make([]int64, len(amounts))
	copy(normalized, amounts)
	seen := make(map[int64]struct{}, len(normalized))
	for _, amount := range normalized {
		if amount < minTipCents || amount > maxTipCents || amount%100 != 0 {
			return nil, ErrInvalidTipConfig
		}
		if _, exists := seen[amount]; exists {
			return nil, ErrInvalidTipConfig
		}
		seen[amount] = struct{}{}
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i] < normalized[j] })
	return normalized, nil
}

func validTip(tipCents int64, amounts []int64) bool {
	if tipCents == 0 {
		return true
	}
	for _, amount := range amounts {
		if tipCents == amount {
			return true
		}
	}
	return false
}

func (s *Service) saveTipAmounts(ctx context.Context, install uuid.UUID, amounts []int64) error {
	normalized, err := normalizeTipAmounts(amounts)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO tip_settings (install_id, amounts_cents)
		VALUES ($1, $2)
		ON CONFLICT (install_id) DO UPDATE SET amounts_cents = EXCLUDED.amounts_cents`,
		install, normalized,
	); err != nil {
		return fmt.Errorf("save tip settings: %w", err)
	}
	return nil
}

func conceptOf(service, staff string) string {
	suffix := " · " + staff
	serviceRunes := []rune(service)
	maxServiceRunes := 40 - utf8.RuneCountInString(suffix)
	if len(serviceRunes) > maxServiceRunes {
		serviceRunes = serviceRunes[:maxServiceRunes]
	}
	return string(serviceRunes) + suffix
}

// EventClosedOutside is the event SALE sends when the merchant closes a proposed charge as paid outside SALE.
const EventClosedOutside = "payment.closed_outside"

// EventHandlers is what this module does with each SALE event.
func (s *Service) EventHandlers() sale.Handlers {
	return sale.Handlers{sale.PaymentPaid: s.MarkPaid, EventClosedOutside: s.MarkClosedOutside}
}

// MarkPaid records the SALE payment on the charge it was proposed for.
func (s *Service) MarkPaid(ctx context.Context, tx pgx.Tx, paid sale.Payment) error {
	id, ok := s.chargeOf(ctx, paid)
	if !ok {
		return nil
	}
	tag, err := tx.Exec(ctx, `
		UPDATE charges SET payment_id = $3, paid_at = $4
		WHERE id = $1 AND install_id = $2 AND paid_at IS NULL`,
		id, paid.InstallID, paid.PaymentID, paid.PaidAt,
	)
	if err != nil {
		return fmt.Errorf("mark charge paid: %w", err)
	}
	if tag.RowsAffected() == 0 {
		s.reportUnknownCharge(ctx, tx, id, paid)
	}
	return nil
}

// MarkClosedOutside turns a proposed charge into a cash note when the merchant says they were paid outside
// SALE, so the commission still counts in the weekly cut. SALE does not verify this, just like the cash notes
// the merchant writes by hand.
func (s *Service) MarkClosedOutside(ctx context.Context, tx pgx.Tx, closed sale.Payment) error {
	id, ok := s.chargeOf(ctx, closed)
	if !ok {
		return nil
	}
	tag, err := tx.Exec(ctx, `
		UPDATE charges SET source = 'outside', paid_at = $3
		WHERE id = $1 AND install_id = $2 AND paid_at IS NULL`,
		id, closed.InstallID, closed.PaidAt,
	)
	if err != nil {
		return fmt.Errorf("close charge outside SALE: %w", err)
	}
	if tag.RowsAffected() == 0 {
		s.reportUnknownCharge(ctx, tx, id, closed)
	}
	return nil
}

// chargeOf reads the charge ID the module put in the proposal metadata. A payment without it is not ours to track.
func (s *Service) chargeOf(ctx context.Context, paid sale.Payment) (uuid.UUID, bool) {
	raw, present := paid.Metadata["charge_id"]
	if !present {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		s.log.ErrorContext(ctx, "SALE event with an unreadable charge_id", "install_id", paid.InstallID, "payment_id", paid.PaymentID)
		return uuid.Nil, false
	}
	return id, true
}

// reportUnknownCharge makes a lost commission visible: the proposal reached SALE but its row was never saved.
// A row that is already paid is a repeated event and is fine. Nothing about the payer is logged.
func (s *Service) reportUnknownCharge(ctx context.Context, tx pgx.Tx, id uuid.UUID, paid sale.Payment) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM charges WHERE id = $1 AND install_id = $2)`,
		id, paid.InstallID).Scan(&exists)
	if err == nil && exists {
		return
	}
	s.log.ErrorContext(ctx, "SALE event for a charge this module has no row for: its commission is not counted",
		"charge_id", id, "install_id", paid.InstallID, "payment_id", paid.PaymentID, "lookup_error", err)
}

func normalizeNickname(value string) (string, error) {
	value = strings.TrimSpace(value)
	if n := utf8.RuneCountInString(value); n < 1 || n > 20 {
		return "", ErrInvalidStaff
	}
	return value, nil
}

func normalizeService(item ServiceItem) (ServiceItem, error) {
	item.Name = strings.TrimSpace(item.Name)
	if n := utf8.RuneCountInString(item.Name); n < 1 || n > 40 || item.PriceCents < minPriceCents || item.PriceCents > maxPriceCents {
		return ServiceItem{}, ErrInvalidService
	}
	if item.Kind != "service" && item.Kind != "extra" {
		return ServiceItem{}, ErrInvalidService
	}
	return item, nil
}

func lockInstall(ctx context.Context, tx pgx.Tx, install uuid.UUID) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))", install.String())
	return err
}

func staffNicknameTaken(ctx context.Context, tx pgx.Tx, install, except uuid.UUID, nickname string) (bool, error) {
	var taken bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM staff
			WHERE install_id = $1 AND id <> $2 AND active
				AND lower(btrim(nickname)) = lower(btrim($3))
		)`, install, except, nickname).Scan(&taken)
	return taken, err
}

func serviceNameTaken(ctx context.Context, tx pgx.Tx, install, except uuid.UUID, kind, name string) (bool, error) {
	var taken bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM services
			WHERE install_id = $1 AND id <> $2 AND kind = $3 AND active
				AND lower(btrim(name)) = lower(btrim($4))
		)`, install, except, kind, name).Scan(&taken)
	return taken, err
}

func (s *Service) insertStaff(ctx context.Context, install uuid.UUID, nickname string, percent int) (Staff, error) {
	nickname, err := normalizeNickname(nickname)
	if err != nil || percent < 0 || percent > 100 {
		return Staff{}, ErrInvalidStaff
	}
	staff := Staff{ID: uuid.New(), Nickname: nickname, Percent: percent, Active: true}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return fmt.Errorf("lock staff catalog: %w", err)
		}
		taken, err := staffNicknameTaken(ctx, tx, install, staff.ID, staff.Nickname)
		if err != nil {
			return fmt.Errorf("check staff nickname: %w", err)
		}
		if taken {
			return ErrDuplicateStaff
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM staff WHERE install_id = $1 AND active`, install).Scan(&count); err != nil {
			return fmt.Errorf("count staff: %w", err)
		}
		if count >= maxStaff {
			return ErrLimitReached
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO staff (id, install_id, nickname, percent) VALUES ($1, $2, $3, $4)`,
			staff.ID, install, staff.Nickname, staff.Percent,
		)
		return err
	})
	if err != nil {
		return Staff{}, err
	}
	return staff, nil
}

func (s *Service) editStaffCatalog(ctx context.Context, install, id uuid.UUID, nickname string, percent int) error {
	nickname, err := normalizeNickname(nickname)
	if err != nil || percent < 0 || percent > 100 {
		return ErrInvalidStaff
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return fmt.Errorf("lock staff catalog: %w", err)
		}
		var active bool
		if err := tx.QueryRow(ctx, `
			SELECT active FROM staff WHERE install_id = $1 AND id = $2 FOR UPDATE`,
			install, id,
		).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("read staff: %w", err)
		}
		if active {
			taken, err := staffNicknameTaken(ctx, tx, install, id, nickname)
			if err != nil {
				return fmt.Errorf("check staff nickname: %w", err)
			}
			if taken {
				return ErrDuplicateStaff
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE staff SET nickname = $3, percent = $4
			WHERE install_id = $1 AND id = $2`,
			install, id, nickname, percent,
		)
		if err != nil {
			return fmt.Errorf("update staff: %w", err)
		}
		return nil
	})
}

func (s *Service) softDeleteStaff(ctx context.Context, install, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `UPDATE staff SET active = false WHERE install_id = $1 AND id = $2`, install, id)
	if err != nil {
		return fmt.Errorf("deactivate staff: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) insertService(ctx context.Context, install uuid.UUID, item ServiceItem) (ServiceItem, error) {
	item, err := normalizeService(item)
	if err != nil {
		return ServiceItem{}, err
	}
	item.ID, item.Active = uuid.New(), true
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return fmt.Errorf("lock service catalog: %w", err)
		}
		taken, err := serviceNameTaken(ctx, tx, install, item.ID, item.Kind, item.Name)
		if err != nil {
			return fmt.Errorf("check service name: %w", err)
		}
		if taken {
			return ErrDuplicateService
		}
		var count int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM services WHERE install_id = $1 AND kind = $2 AND active`,
			install, item.Kind,
		).Scan(&count); err != nil {
			return fmt.Errorf("count services: %w", err)
		}
		if count >= limitForKind(item.Kind) {
			return ErrLimitReached
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO services (id, install_id, name, price_cents, kind)
			VALUES ($1, $2, $3, $4, $5)`,
			item.ID, install, item.Name, item.PriceCents, item.Kind,
		)
		return err
	})
	if err != nil {
		return ServiceItem{}, err
	}
	return item, nil
}

func (s *Service) editServiceCatalog(ctx context.Context, install, id uuid.UUID, item ServiceItem) error {
	item, err := normalizeService(item)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return fmt.Errorf("lock service catalog: %w", err)
		}
		var oldKind string
		var active bool
		if err := tx.QueryRow(ctx, `
			SELECT kind, active FROM services WHERE install_id = $1 AND id = $2 FOR UPDATE`,
			install, id,
		).Scan(&oldKind, &active); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("read service: %w", err)
		}
		if active {
			taken, err := serviceNameTaken(ctx, tx, install, id, item.Kind, item.Name)
			if err != nil {
				return fmt.Errorf("check service name: %w", err)
			}
			if taken {
				return ErrDuplicateService
			}
		}
		if active && oldKind != item.Kind {
			var count int
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM services
				WHERE install_id = $1 AND kind = $2 AND active AND id <> $3`,
				install, item.Kind, id,
			).Scan(&count); err != nil {
				return fmt.Errorf("count services: %w", err)
			}
			if count >= limitForKind(item.Kind) {
				return ErrLimitReached
			}
		}
		_, err := tx.Exec(ctx, `
			UPDATE services SET name = $3, price_cents = $4, kind = $5
			WHERE install_id = $1 AND id = $2`,
			install, id, item.Name, item.PriceCents, item.Kind,
		)
		return err
	})
}

func limitForKind(kind string) int {
	if kind == "extra" {
		return maxExtras
	}
	return maxServices
}

func (s *Service) softDeleteService(ctx context.Context, install, id uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `UPDATE services SET active = false WHERE install_id = $1 AND id = $2`, install, id)
	if err != nil {
		return fmt.Errorf("deactivate service: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) listStaff(ctx context.Context, install uuid.UUID) ([]Staff, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, nickname, percent, active FROM staff
		WHERE install_id = $1 ORDER BY active DESC, nickname, id`, install)
	if err != nil {
		return nil, fmt.Errorf("list staff: %w", err)
	}
	defer rows.Close()
	staff := make([]Staff, 0)
	for rows.Next() {
		var item Staff
		if err := rows.Scan(&item.ID, &item.Nickname, &item.Percent, &item.Active); err != nil {
			return nil, fmt.Errorf("scan staff: %w", err)
		}
		staff = append(staff, item)
	}
	return staff, rows.Err()
}

func (s *Service) listServices(ctx context.Context, install uuid.UUID) ([]ServiceItem, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, name, price_cents, kind, active FROM services
		WHERE install_id = $1 ORDER BY active DESC, kind, name, id`, install)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	defer rows.Close()
	services := make([]ServiceItem, 0)
	for rows.Next() {
		var item ServiceItem
		if err := rows.Scan(&item.ID, &item.Name, &item.PriceCents, &item.Kind, &item.Active); err != nil {
			return nil, fmt.Errorf("scan services: %w", err)
		}
		services = append(services, item)
	}
	return services, rows.Err()
}

func (s *Service) publicCatalog(ctx context.Context, install uuid.UUID) ([]publicStaff, []publicService, []publicService, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, nickname FROM staff
		WHERE install_id = $1 AND active ORDER BY nickname, id`, install)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list public staff: %w", err)
	}
	staff := make([]publicStaff, 0)
	for rows.Next() {
		var item publicStaff
		if err := rows.Scan(&item.ID, &item.Nickname); err != nil {
			rows.Close()
			return nil, nil, nil, fmt.Errorf("scan public staff: %w", err)
		}
		staff = append(staff, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, nil, fmt.Errorf("read public staff: %w", err)
	}
	rows.Close()

	rows, err = s.db.Query(ctx, `
		SELECT id, name, price_cents, kind FROM services
		WHERE install_id = $1 AND active ORDER BY kind, name, id`, install)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list public services: %w", err)
	}
	defer rows.Close()
	services, extras := make([]publicService, 0), make([]publicService, 0)
	for rows.Next() {
		var item publicService
		var kind string
		if err := rows.Scan(&item.ID, &item.Name, &item.PriceCents, &kind); err != nil {
			return nil, nil, nil, fmt.Errorf("scan public services: %w", err)
		}
		if kind == "extra" {
			extras = append(extras, item)
		} else {
			services = append(services, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("read public services: %w", err)
	}
	return staff, services, extras, nil
}
