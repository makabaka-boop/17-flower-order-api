package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

const aftersaleSelectCols = `a.id, a.number, a.order_id, o.number, a.customer_id, c.name,
	a.status, a.reason, a.description, a.plan, a.refund_amount, a.operator,
	a.handled_at, a.completed_at, a.version, a.created_at, a.updated_at`

const aftersaleFrom = "aftersales a JOIN orders o ON o.id=a.order_id JOIN customers c ON c.id=a.customer_id"

func scanAftersale(r scanner) (*model.Aftersale, error) {
	a := &model.Aftersale{}
	var plan sql.NullString
	var operator sql.NullString
	var handledAt, completedAt sql.NullTime
	err := r.Scan(&a.ID, &a.Number, &a.OrderID, &a.OrderNumber, &a.CustomerID, &a.CustomerName,
		&a.Status, &a.Reason, &a.Description, &plan, &a.RefundAmount, &operator,
		&handledAt, &completedAt, &a.Version, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, notFoundOrErr(err)
	}
	a.Plan = plan.String
	a.Operator = operator.String
	a.HandledAt = ptrTime(handledAt)
	a.CompletedAt = ptrTime(completedAt)
	return a, nil
}

func (s *pgxStore) NextAftersaleNumber(ctx context.Context, now time.Time) (string, error) {
	var seq int64
	if err := s.q.QueryRowContext(ctx, "SELECT nextval('aftersale_number_seq')").Scan(&seq); err != nil {
		return "", err
	}
	return fmt.Sprintf("AS%s-%06d", now.UTC().Format("20060102"), seq), nil
}

func (s *pgxStore) CreateAftersale(ctx context.Context, a *model.Aftersale, details []model.AftersaleDetail, record *model.AftersaleRecord) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		err := tx.q.QueryRowContext(ctx,
			`INSERT INTO aftersales (number, order_id, customer_id, status, reason, description, plan, refund_amount, operator)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id, version, created_at, updated_at`,
			a.Number, a.OrderID, a.CustomerID, a.Status, a.Reason, a.Description, a.Plan, a.RefundAmount, a.Operator).
			Scan(&a.ID, &a.Version, &a.CreatedAt, &a.UpdatedAt)
		if err != nil {
			return err
		}
		for i := range details {
			d := &details[i]
			d.AftersaleID = a.ID
			if err := tx.q.QueryRowContext(ctx,
				`INSERT INTO aftersale_details (aftersale_id, order_detail_id, product_id, product_name, flower_name, unit_price, quantity)
				 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
				d.AftersaleID, d.OrderDetailID, d.ProductID, d.ProductName, d.FlowerName, d.UnitPrice, d.Quantity).
				Scan(&d.ID, &d.CreatedAt); err != nil {
				return err
			}
		}
		record.AftersaleID = a.ID
		record.CreatedAt = a.CreatedAt
		return tx.CreateAftersaleRecord(ctx, record)
	})
}

func (s *pgxStore) GetAftersale(ctx context.Context, id int64) (*model.Aftersale, error) {
	return scanAftersale(s.q.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE a.id=$1`, aftersaleSelectCols, aftersaleFrom), id))
}

func (s *pgxStore) GetAftersaleByOrder(ctx context.Context, orderID int64) (*model.Aftersale, error) {
	return scanAftersale(s.q.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s WHERE a.order_id=$1 AND a.status IN ('pending_review','processing') ORDER BY a.id DESC LIMIT 1`, aftersaleSelectCols, aftersaleFrom), orderID))
}

func (s *pgxStore) GetAftersaleDetails(ctx context.Context, aftersaleID int64) ([]model.AftersaleDetail, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT id, aftersale_id, order_detail_id, product_id, product_name, flower_name, unit_price, quantity, created_at
		 FROM aftersale_details WHERE aftersale_id=$1 ORDER BY id`, aftersaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.AftersaleDetail, error) {
		var d model.AftersaleDetail
		return d, r.Scan(&d.ID, &d.AftersaleID, &d.OrderDetailID, &d.ProductID, &d.ProductName, &d.FlowerName, &d.UnitPrice, &d.Quantity, &d.CreatedAt)
	})
}

func (s *pgxStore) GetAftersaleRecords(ctx context.Context, aftersaleID int64) ([]model.AftersaleRecord, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT id, aftersale_id, action, from_status, to_status, amount, plan, reason, note, operator, created_at
		 FROM aftersale_records WHERE aftersale_id=$1 ORDER BY id`, aftersaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.AftersaleRecord, error) {
		var rec model.AftersaleRecord
		return rec, r.Scan(&rec.ID, &rec.AftersaleID, &rec.Action, &rec.FromStatus, &rec.ToStatus, &rec.Amount, &rec.Plan, &rec.Reason, &rec.Note, &rec.Operator, &rec.CreatedAt)
	})
}

func (s *pgxStore) GetAftersaleRefunds(ctx context.Context, aftersaleID int64) ([]model.AftersaleRefund, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT id, aftersale_id, order_id, amount, reason, operator, created_at
		 FROM aftersale_refunds WHERE aftersale_id=$1 ORDER BY id`, aftersaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.AftersaleRefund, error) {
		var rf model.AftersaleRefund
		return rf, r.Scan(&rf.ID, &rf.AftersaleID, &rf.OrderID, &rf.Amount, &rf.Reason, &rf.Operator, &rf.CreatedAt)
	})
}

func (s *pgxStore) ListAftersales(ctx context.Context, f AftersaleFilter) ([]model.Aftersale, int, error) {
	var conds []string
	var args []any
	add := func(cond string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.Number != "" {
		add("a.number ILIKE $%d", "%"+f.Number+"%")
	}
	if f.OrderID != 0 {
		add("a.order_id = $%d", f.OrderID)
	}
	if f.CustomerID != 0 {
		add("a.customer_id = $%d", f.CustomerID)
	}
	if f.Status != "" {
		add("a.status = $%d", f.Status)
	}
	if f.Reason != "" {
		add("a.reason = $%d", f.Reason)
	}
	if f.Plan != "" {
		add("a.plan = $%d", f.Plan)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM aftersales a"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY a.id DESC LIMIT $%d OFFSET $%d`, aftersaleSelectCols, aftersaleFrom, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, func(r *sql.Rows) (model.Aftersale, error) {
		a, err := scanAftersale(r)
		if err != nil {
			return model.Aftersale{}, err
		}
		return *a, nil
	})
}

// UpdateAftersaleStatus performs a guarded transition from fromStatus to
// toStatus, stamping handled_at (on processing/rejected) and completed_at (on
// completed). When moving to processing the chosen plan is persisted. A zero
// affected-row count means the ticket was not in the expected status.
func (s *pgxStore) UpdateAftersaleStatus(ctx context.Context, id int64, fromStatus, toStatus, plan string, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE aftersales SET status=$1,
		 plan=CASE WHEN $1='processing' THEN $2 ELSE plan END,
		 handled_at=CASE WHEN $1 IN ('processing','rejected') THEN $3 ELSE handled_at END,
		 completed_at=CASE WHEN $1='completed' THEN $3 ELSE completed_at END,
		 version=version+1, updated_at=$3
		 WHERE id=$4 AND status=$5`,
		toStatus, plan, now, id, fromStatus)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.aftersaleConflict(ctx, id, "aftersale is not in the expected status")
	}
	return nil
}

// AddAftersaleRefund inserts a refund ledger row and bumps the ticket's
// accumulated refund_amount, but only while the new order-wide refund total
// stays within the order's paid amount. The guarded UPDATE makes the cap
// race-safe; a zero affected-row count means the cap would be exceeded.
func (s *pgxStore) AddAftersaleRefund(ctx context.Context, aftersaleID, orderID int64, amount int64, reason string, now time.Time) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		if _, err := tx.q.ExecContext(ctx,
			`INSERT INTO aftersale_refunds (aftersale_id, order_id, amount, reason, created_at)
			 VALUES ($1,$2,$3,$4,$5)`, aftersaleID, orderID, amount, reason, now); err != nil {
			return err
		}
		res, err := tx.q.ExecContext(ctx,
			`UPDATE aftersales SET refund_amount = refund_amount + $1, updated_at=$2
			 WHERE id=$3 AND
			   (SELECT COALESCE(SUM(amount),0) FROM aftersale_refunds WHERE order_id=$4) <=
			   (SELECT paid_amount FROM orders WHERE id=$4)`,
			amount, now, aftersaleID, orderID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errs.FailedPrecondition("cumulative refund would exceed the order's paid amount")
		}
		return nil
	})
}

func (s *pgxStore) SumOrderRefunds(ctx context.Context, orderID int64) (int64, error) {
	var sum sql.NullInt64
	if err := s.q.QueryRowContext(ctx, "SELECT COALESCE(SUM(amount),0) FROM aftersale_refunds WHERE order_id=$1", orderID).Scan(&sum); err != nil {
		return 0, err
	}
	return sum.Int64, nil
}

func (s *pgxStore) CreateAftersaleRecord(ctx context.Context, r *model.AftersaleRecord) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO aftersale_records (aftersale_id, action, from_status, to_status, amount, plan, reason, note, operator, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		r.AftersaleID, r.Action, r.FromStatus, r.ToStatus, r.Amount, r.Plan, r.Reason, r.Note, r.Operator, r.CreatedAt).Scan(&r.ID))
}

// CreateAftersaleRemake serializes remake requests on the aftersale row so
// checking the processing record and creating tasks form one atomic operation.
func (s *pgxStore) CreateAftersaleRemake(ctx context.Context, aftersaleID int64, tasks []model.ProductionTask, record *model.AftersaleRecord) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		var status, plan string
		err := tx.q.QueryRowContext(ctx,
			"SELECT status, plan FROM aftersales WHERE id=$1 FOR UPDATE", aftersaleID).
			Scan(&status, &plan)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NotFound("aftersale not found")
		}
		if err != nil {
			return err
		}
		if status != model.AftersaleProcessing {
			return errs.FailedPrecondition("only a processing aftersale can be remade")
		}
		if plan != model.AftersalePlanRemake {
			return errs.FailedPrecondition("aftersale plan does not allow remake")
		}

		var exists bool
		if err := tx.q.QueryRowContext(ctx,
			"SELECT EXISTS(SELECT 1 FROM aftersale_records WHERE aftersale_id=$1 AND action='remake')", aftersaleID).
			Scan(&exists); err != nil {
			return err
		}
		if exists {
			return errs.Conflict("remake tasks have already been created for this aftersale")
		}
		if err := tx.CreateTasks(ctx, tasks); err != nil {
			return err
		}
		record.AftersaleID = aftersaleID
		return tx.CreateAftersaleRecord(ctx, record)
	})
}

func (s *pgxStore) aftersaleConflict(ctx context.Context, id int64, msg string) error {
	var aid int64
	err := s.q.QueryRowContext(ctx, "SELECT id FROM aftersales WHERE id=$1", id).Scan(&aid)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.NotFound("aftersale not found")
	}
	if err != nil {
		return err
	}
	return errs.Conflict(msg)
}

func (s *pgxStore) StatsAftersaleRate(ctx context.Context) (*model.AftersaleRateStat, error) {
	stat := &model.AftersaleRateStat{}
	err := s.q.QueryRowContext(ctx,
		`SELECT
		   (SELECT count(*) FROM orders WHERE process_status IN ('confirmed','completed')),
		   (SELECT count(DISTINCT order_id) FROM aftersales),
		   (SELECT count(*) FROM aftersales)`).Scan(&stat.EligibleOrders, &stat.AftersaleOrders, &stat.AftersaleCount)
	if err != nil {
		return nil, err
	}
	if stat.EligibleOrders > 0 {
		stat.Rate = float64(stat.AftersaleOrders) / float64(stat.EligibleOrders)
	}
	return stat, nil
}

func (s *pgxStore) StatsRefundAmount(ctx context.Context) (*model.RefundStat, error) {
	stat := &model.RefundStat{}
	err := s.q.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount),0), count(*) FROM aftersale_refunds`).Scan(&stat.TotalRefund, &stat.RefundCount)
	if err != nil {
		return nil, err
	}
	return stat, nil
}

func (s *pgxStore) StatsProblemProducts(ctx context.Context, limit int) ([]model.ProblemProductStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx,
		`SELECT ad.product_id, MAX(ad.product_name), MAX(ad.flower_name), SUM(ad.quantity), COUNT(DISTINCT a.id)
		 FROM aftersale_details ad JOIN aftersales a ON a.id=ad.aftersale_id
		 GROUP BY ad.product_id ORDER BY SUM(ad.quantity) DESC, COUNT(DISTINCT a.id) DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ProblemProductStat, error) {
		var ps model.ProblemProductStat
		return ps, r.Scan(&ps.ProductID, &ps.ProductName, &ps.FlowerName, &ps.AftersaleQuantity, &ps.AftersaleCount)
	})
}
