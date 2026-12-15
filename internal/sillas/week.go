package sillas

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidWeek    = errors.New("invalid week")
	ErrPayoutConflict = errors.New("payout blocks reassignment")
	ErrPayoutChanged  = errors.New("payout amount changed")
)

type weeklyReport struct {
	Start      string         `json:"start"`
	End        string         `json:"end"`
	Prev       string         `json:"prev"`
	Next       string         `json:"next"`
	Current    bool           `json:"current"`
	Charges    int            `json:"charges"`
	SalesCents int64          `json:"sales_cents"`
	SaleCents  int64          `json:"sale_cents"`
	CashCents  int64          `json:"cash_cents"`
	TipsCents  int64          `json:"tips_cents"`
	People     []weeklyPerson `json:"people"`
	Items      []weeklyItem   `json:"items"`
}

type weeklyPerson struct {
	StaffID         uuid.UUID     `json:"staff_id"`
	Nickname        string        `json:"nickname"`
	Active          bool          `json:"active"`
	Charges         int           `json:"charges"`
	CashCharges     int           `json:"cash_charges"`
	SalesCents      int64         `json:"sales_cents"`
	Percents        []int         `json:"percents"`
	CommissionCents int64         `json:"commission_cents"`
	TipsCents       int64         `json:"tips_cents"`
	OwedCents       int64         `json:"owed_cents"`
	PendingCents    int64         `json:"pending_cents"`
	Payout          *weeklyPayout `json:"payout"`
}

type weeklyPayout struct {
	AmountCents int64     `json:"amount_cents"`
	PaidAt      time.Time `json:"paid_at"`
}

type weeklyItem struct {
	ID           uuid.UUID `json:"id"`
	PaidAt       time.Time `json:"paid_at"`
	Concept      string    `json:"concept"`
	StaffID      uuid.UUID `json:"staff_id"`
	Nickname     string    `json:"nickname"`
	ServiceCents int64     `json:"service_cents"`
	TipCents     int64     `json:"tip_cents"`
	Source       string    `json:"source"`
}

func parseWeekStart(value string) (time.Time, error) {
	start, err := time.Parse("2006-01-02", value)
	if err != nil || start.Weekday() != time.Monday {
		return time.Time{}, ErrInvalidWeek
	}
	return start, nil
}

func (s *Service) currentWeekStart(ctx context.Context) (time.Time, error) {
	var start time.Time
	if err := s.db.QueryRow(ctx, `
		SELECT date_trunc('week', now() AT TIME ZONE 'America/Mexico_City')::date`).Scan(&start); err != nil {
		return time.Time{}, fmt.Errorf("read current week: %w", err)
	}
	return start, nil
}

func (s *Service) loadWeek(ctx context.Context, install uuid.UUID, start time.Time) (weeklyReport, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return weeklyReport{}, fmt.Errorf("begin weekly read: %w", err)
	}
	defer tx.Rollback(ctx)

	date := start.Format("2006-01-02")
	report := weeklyReport{
		Start:  date,
		End:    start.AddDate(0, 0, 6).Format("2006-01-02"),
		Prev:   start.AddDate(0, 0, -7).Format("2006-01-02"),
		Next:   start.AddDate(0, 0, 7).Format("2006-01-02"),
		People: make([]weeklyPerson, 0),
		Items:  make([]weeklyItem, 0),
	}
	var currentStart time.Time
	if err := tx.QueryRow(ctx, `
		SELECT date_trunc('week', now() AT TIME ZONE 'America/Mexico_City')::date`,
	).Scan(&currentStart); err != nil {
		return weeklyReport{}, fmt.Errorf("read current week: %w", err)
	}
	report.Current = currentStart.Format("2006-01-02") == date
	if err := tx.QueryRow(ctx, `
		SELECT
			(count(*) FILTER (WHERE source NOT IN ('cash', 'outside')))::integer,
			COALESCE(sum(service_cents) FILTER (WHERE source NOT IN ('cash', 'outside')), 0)::bigint,
			COALESCE(sum(tip_cents), 0)::bigint,
			COALESCE(sum(service_cents + tip_cents) FILTER (WHERE source NOT IN ('cash', 'outside')), 0)::bigint,
			COALESCE(sum(service_cents + tip_cents) FILTER (WHERE source IN ('cash', 'outside')), 0)::bigint
		FROM charges
		WHERE install_id = $1 AND paid_at IS NOT NULL
			AND paid_at >= ($2::date::timestamp AT TIME ZONE 'America/Mexico_City')
			AND paid_at < (($2::date + 7)::timestamp AT TIME ZONE 'America/Mexico_City')`,
		install, date,
	).Scan(&report.Charges, &report.SalesCents, &report.TipsCents, &report.SaleCents, &report.CashCents); err != nil {
		return weeklyReport{}, fmt.Errorf("read weekly totals: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT s.id, s.nickname, s.active,
			count(c.id)::integer,
			(count(c.id) FILTER (WHERE c.source IN ('cash', 'outside')))::integer,
			COALESCE(sum(c.service_cents), 0)::bigint,
			COALESCE(
				array_agg(DISTINCT c.percent ORDER BY c.percent) FILTER (WHERE c.id IS NOT NULL),
				ARRAY[]::integer[]
			),
			COALESCE(sum((c.service_cents * c.percent + 50) / 100), 0)::bigint,
			COALESCE(sum(c.tip_cents), 0)::bigint,
			COALESCE(sum((c.service_cents * c.percent + 50) / 100 + c.tip_cents), 0)::bigint,
			p.amount_cents, p.paid_at
		FROM staff s
		LEFT JOIN charges c ON c.install_id = s.install_id AND c.staff_id = s.id
			AND c.paid_at IS NOT NULL
			AND c.paid_at >= ($2::date::timestamp AT TIME ZONE 'America/Mexico_City')
			AND c.paid_at < (($2::date + 7)::timestamp AT TIME ZONE 'America/Mexico_City')
		LEFT JOIN payouts p ON p.install_id = s.install_id AND p.staff_id = s.id AND p.week_start = $2::date
		WHERE s.install_id = $1 AND (s.active OR c.id IS NOT NULL)
		GROUP BY s.id, s.nickname, p.amount_cents, p.paid_at
		ORDER BY s.nickname`,
		install, date,
	)
	if err != nil {
		return weeklyReport{}, fmt.Errorf("read weekly people: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var person weeklyPerson
		var payoutAmount sql.NullInt64
		var payoutPaidAt sql.NullTime
		if err := rows.Scan(
			&person.StaffID, &person.Nickname, &person.Active, &person.Charges, &person.CashCharges, &person.SalesCents, &person.Percents,
			&person.CommissionCents, &person.TipsCents, &person.OwedCents, &payoutAmount, &payoutPaidAt,
		); err != nil {
			return weeklyReport{}, fmt.Errorf("scan weekly person: %w", err)
		}
		if person.Percents == nil {
			person.Percents = []int{}
		}
		if payoutAmount.Valid && payoutPaidAt.Valid {
			person.Payout = &weeklyPayout{AmountCents: payoutAmount.Int64, PaidAt: payoutPaidAt.Time}
			if pending := person.OwedCents - payoutAmount.Int64; pending > 0 {
				person.PendingCents = pending
			}
		}
		report.People = append(report.People, person)
	}
	if err := rows.Err(); err != nil {
		return weeklyReport{}, fmt.Errorf("iterate weekly people: %w", err)
	}

	rows, err = tx.Query(ctx, `
		SELECT c.id, c.paid_at,
			COALESCE(string_agg(line.value->>'name', ' + ' ORDER BY line.ordinal), ''),
			c.staff_id, s.nickname, c.service_cents, c.tip_cents, c.source
		FROM charges c
		JOIN staff s ON s.install_id = c.install_id AND s.id = c.staff_id
		LEFT JOIN LATERAL jsonb_array_elements(c.lines) WITH ORDINALITY AS line(value, ordinal) ON true
		WHERE c.install_id = $1 AND c.paid_at IS NOT NULL
			AND c.paid_at >= ($2::date::timestamp AT TIME ZONE 'America/Mexico_City')
			AND c.paid_at < (($2::date + 7)::timestamp AT TIME ZONE 'America/Mexico_City')
		GROUP BY c.id, s.nickname
		ORDER BY c.paid_at DESC, c.id DESC`,
		install, date,
	)
	if err != nil {
		return weeklyReport{}, fmt.Errorf("read weekly charges: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item weeklyItem
		if err := rows.Scan(
			&item.ID, &item.PaidAt, &item.Concept, &item.StaffID, &item.Nickname,
			&item.ServiceCents, &item.TipCents, &item.Source,
		); err != nil {
			return weeklyReport{}, fmt.Errorf("scan weekly charge: %w", err)
		}
		report.Items = append(report.Items, item)
	}
	if err := rows.Err(); err != nil {
		return weeklyReport{}, fmt.Errorf("iterate weekly charges: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return weeklyReport{}, fmt.Errorf("commit weekly read: %w", err)
	}
	return report, nil
}

func (s *Service) deleteCashCharge(ctx context.Context, install, chargeID uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return err
		}
		var staffID uuid.UUID
		var week time.Time
		err := tx.QueryRow(ctx, `
			SELECT staff_id,
				date_trunc('week', paid_at AT TIME ZONE 'America/Mexico_City')::date
			FROM charges
			WHERE install_id = $1 AND id = $2 AND source = 'cash' AND paid_at IS NOT NULL
			FOR UPDATE`,
			install, chargeID,
		).Scan(&staffID, &week)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read cash charge: %w", err)
		}
		var paid bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM payouts
				WHERE install_id = $1 AND staff_id = $2 AND week_start = $3
			)`,
			install, staffID, week,
		).Scan(&paid); err != nil {
			return fmt.Errorf("check cash payout: %w", err)
		}
		if paid {
			return ErrPayoutConflict
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM charges WHERE install_id = $1 AND id = $2 AND source = 'cash'`,
			install, chargeID,
		); err != nil {
			return fmt.Errorf("delete cash charge: %w", err)
		}
		return nil
	})
}

func (s *Service) savePayout(ctx context.Context, install, staffID uuid.UUID, week time.Time, displayedAmount int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM staff WHERE install_id = $1 AND id = $2)`,
			install, staffID,
		).Scan(&exists); err != nil {
			return fmt.Errorf("check payout staff: %w", err)
		}
		if !exists {
			return ErrNotFound
		}
		var amount int64
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(sum((service_cents * percent + 50) / 100 + tip_cents), 0)::bigint
			FROM charges
			WHERE install_id = $1 AND staff_id = $2 AND paid_at IS NOT NULL
				AND paid_at >= ($3::date::timestamp AT TIME ZONE 'America/Mexico_City')
				AND paid_at < (($3::date + 7)::timestamp AT TIME ZONE 'America/Mexico_City')`,
			install, staffID, week.Format("2006-01-02"),
		).Scan(&amount); err != nil {
			return fmt.Errorf("calculate payout: %w", err)
		}
		if amount != displayedAmount {
			return ErrPayoutChanged
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO payouts (install_id, staff_id, week_start, amount_cents)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (install_id, staff_id, week_start)
			DO UPDATE SET amount_cents = EXCLUDED.amount_cents, paid_at = now()`,
			install, staffID, week, amount,
		); err != nil {
			return fmt.Errorf("save payout: %w", err)
		}
		return nil
	})
}

func (s *Service) deletePayout(ctx context.Context, install, staffID uuid.UUID, week time.Time) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM staff WHERE install_id = $1 AND id = $2)`,
			install, staffID,
		).Scan(&exists); err != nil {
			return fmt.Errorf("check payout staff: %w", err)
		}
		if !exists {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM payouts WHERE install_id = $1 AND staff_id = $2 AND week_start = $3`,
			install, staffID, week,
		); err != nil {
			return fmt.Errorf("delete payout: %w", err)
		}
		return nil
	})
}

func (s *Service) reassignPaidCharge(ctx context.Context, install, chargeID, staffID uuid.UUID) error {
	if staffID == uuid.Nil {
		return ErrInvalidStaff
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockInstall(ctx, tx, install); err != nil {
			return err
		}
		var oldStaffID uuid.UUID
		var week time.Time
		err := tx.QueryRow(ctx, `
			SELECT staff_id,
				date_trunc('week', paid_at AT TIME ZONE 'America/Mexico_City')::date
			FROM charges
			WHERE install_id = $1 AND id = $2 AND paid_at IS NOT NULL
			FOR UPDATE`,
			install, chargeID,
		).Scan(&oldStaffID, &week)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock charge for reassignment: %w", err)
		}
		if oldStaffID == staffID {
			return nil
		}
		var percent int
		err = tx.QueryRow(ctx, `
			SELECT percent FROM staff WHERE install_id = $1 AND id = $2 AND active`,
			install, staffID,
		).Scan(&percent)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read reassignment staff: %w", err)
		}
		var paid bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM payouts
				WHERE install_id = $1 AND week_start = $2
					AND staff_id IN ($3, $4)
			)`,
			install, week, oldStaffID, staffID,
		).Scan(&paid); err != nil {
			return fmt.Errorf("check weekly payouts: %w", err)
		}
		if paid {
			return ErrPayoutConflict
		}
		if _, err := tx.Exec(ctx, `
			UPDATE charges SET staff_id = $3, percent = $4
			WHERE install_id = $1 AND id = $2`,
			install, chargeID, staffID, percent,
		); err != nil {
			return fmt.Errorf("reassign charge: %w", err)
		}
		return nil
	})
}
