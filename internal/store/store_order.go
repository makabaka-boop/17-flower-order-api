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

func (s *pgxStore) NextOrderNumber(ctx context.Context, now time.Time) (string, error) {
	var seq int64
	if err := s.q.QueryRowContext(ctx, "SELECT nextval('order_number_seq')").Scan(&seq); err != nil {
		return "", err
	}
	return fmt.Sprintf("FD%s-%06d", now.UTC().Format("20060102"), seq), nil
}

func (s *pgxStore) CreateOrder(ctx context.Context, o *model.Order, details []model.OrderDetail, record *model.StatusRecord) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		err := tx.q.QueryRowContext(ctx,
			`INSERT INTO orders (number, customer_id, florist_id, delivery_at, process_status, payment_status, total_amount, gross_amount, discount_amount, note)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id, version, created_at, updated_at`,
			o.Number, o.CustomerID, nullInt(o.FloristID), o.DeliveryAt, o.ProcessStatus, o.PaymentStatus, o.TotalAmount, o.GrossAmount, o.DiscountAmount, o.Note).
			Scan(&o.ID, &o.Version, &o.CreatedAt, &o.UpdatedAt)
		if err != nil {
			return err
		}
		for i := range details {
			d := &details[i]
			d.OrderID = o.ID
			if err := tx.q.QueryRowContext(ctx,
				`INSERT INTO order_details (order_id, product_id, product_name, flower_name, unit_price, quantity, subtotal)
				 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
				d.OrderID, d.ProductID, d.ProductName, d.FlowerName, d.UnitPrice, d.Quantity, d.Subtotal).
				Scan(&d.ID, &d.CreatedAt); err != nil {
				return err
			}
		}
		record.OrderID = o.ID
		record.CreatedAt = o.CreatedAt
		return tx.CreateStatusRecord(ctx, record)
	})
}

const orderSelectCols = `o.id, o.number, o.customer_id, c.name, o.florist_id, f.name,
	o.delivery_at, o.process_status, o.payment_status, o.total_amount, o.paid_amount, o.gross_amount, o.discount_amount,
	o.cancel_reason, o.note, o.confirmed_at, o.version, o.created_at, o.updated_at`

const orderFrom = "orders o JOIN customers c ON c.id=o.customer_id LEFT JOIN florists f ON f.id=o.florist_id"

func scanOrder(r scanner) (*model.Order, error) {
	o := &model.Order{}
	var floristID sql.NullInt64
	var floristName sql.NullString
	var confirmedAt sql.NullTime
	err := r.Scan(&o.ID, &o.Number, &o.CustomerID, &o.CustomerName, &floristID, &floristName,
		&o.DeliveryAt, &o.ProcessStatus, &o.PaymentStatus, &o.TotalAmount, &o.PaidAmount, &o.GrossAmount, &o.DiscountAmount,
		&o.CancelReason, &o.Note, &confirmedAt, &o.Version, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		return nil, notFoundOrErr(err)
	}
	o.FloristID = ptrInt64(floristID)
	o.FloristName = floristName.String
	o.ConfirmedAt = ptrTime(confirmedAt)
	return o, nil
}

func (s *pgxStore) GetOrder(ctx context.Context, id int64) (*model.Order, error) {
	return scanOrder(s.q.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE o.id=$1`, orderSelectCols, orderFrom), id))
}

func (s *pgxStore) GetOrderDetails(ctx context.Context, orderID int64) ([]model.OrderDetail, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT id, order_id, product_id, product_name, flower_name, unit_price, quantity, subtotal, created_at
		 FROM order_details WHERE order_id=$1 ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.OrderDetail, error) {
		var d model.OrderDetail
		return d, r.Scan(&d.ID, &d.OrderID, &d.ProductID, &d.ProductName, &d.FlowerName, &d.UnitPrice, &d.Quantity, &d.Subtotal, &d.CreatedAt)
	})
}

const taskSelectCols = `t.id, t.order_id, o.number, t.detail_id, d.product_name, t.quantity,
	t.florist_id, f.name, t.status, t.assigned_at, t.completed_at, t.created_at, t.updated_at`

const taskFrom = "production_tasks t JOIN orders o ON o.id=t.order_id JOIN order_details d ON d.id=t.detail_id LEFT JOIN florists f ON f.id=t.florist_id"

func scanTask(r scanner) (*model.ProductionTask, error) {
	t := &model.ProductionTask{}
	var floristID sql.NullInt64
	var floristName sql.NullString
	var assignedAt, completedAt sql.NullTime
	err := r.Scan(&t.ID, &t.OrderID, &t.OrderNumber, &t.DetailID, &t.ProductName, &t.Quantity,
		&floristID, &floristName, &t.Status, &assignedAt, &completedAt, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return nil, notFoundOrErr(err)
	}
	t.FloristID = ptrInt64(floristID)
	t.FloristName = floristName.String
	t.AssignedAt = ptrTime(assignedAt)
	t.CompletedAt = ptrTime(completedAt)
	return t, nil
}

func (s *pgxStore) GetOrderTasks(ctx context.Context, orderID int64) ([]model.ProductionTask, error) {
	return s.queryTasks(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE t.order_id=$1 ORDER BY t.id`, taskSelectCols, taskFrom), orderID)
}

func (s *pgxStore) GetOrderRecords(ctx context.Context, orderID int64) ([]model.StatusRecord, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT id, order_id, action, from_status, to_status, amount, reason, note, operator, created_at
		 FROM status_records WHERE order_id=$1 ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.StatusRecord, error) {
		var rec model.StatusRecord
		return rec, r.Scan(&rec.ID, &rec.OrderID, &rec.Action, &rec.FromStatus, &rec.ToStatus, &rec.Amount, &rec.Reason, &rec.Note, &rec.Operator, &rec.CreatedAt)
	})
}

func (s *pgxStore) ListOrders(ctx context.Context, f OrderFilter) ([]model.Order, int, error) {
	var conds []string
	var args []any
	add := func(cond string, val any) {
		args = append(args, val)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.Number != "" {
		add("o.number ILIKE $%d", "%"+f.Number+"%")
	}
	if f.CustomerID != 0 {
		add("o.customer_id = $%d", f.CustomerID)
	}
	if f.FloristID != 0 {
		add("o.florist_id = $%d", f.FloristID)
	}
	if !f.DeliveryFrom.IsZero() {
		add("o.delivery_at >= $%d", f.DeliveryFrom)
	}
	if !f.DeliveryTo.IsZero() {
		add("o.delivery_at <= $%d", f.DeliveryTo)
	}
	if f.ProcessStatus != "" {
		add("o.process_status = $%d", f.ProcessStatus)
	}
	if f.PaymentStatus != "" {
		add("o.payment_status = $%d", f.PaymentStatus)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM orders o"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx,
		fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY o.id DESC LIMIT $%d OFFSET $%d`, orderSelectCols, orderFrom, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, func(r *sql.Rows) (model.Order, error) {
		o, err := scanOrder(r)
		if err != nil {
			return model.Order{}, err
		}
		return *o, nil
	})
}

func (s *pgxStore) UpdateOrder(ctx context.Context, o *model.Order) error {
	err := s.q.QueryRowContext(ctx,
		`UPDATE orders SET florist_id=$1, delivery_at=$2, note=$3, total_amount=$4, version=version+1, updated_at=now()
		 WHERE id=$5 AND version=$6 AND process_status='pending' RETURNING version, updated_at`,
		nullInt(o.FloristID), o.DeliveryAt, o.Note, o.TotalAmount, o.ID, o.Version).Scan(&o.Version, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		var ps string
		var v int
		lookupErr := s.q.QueryRowContext(ctx, "SELECT process_status, version FROM orders WHERE id=$1", o.ID).Scan(&ps, &v)
		if errors.Is(lookupErr, sql.ErrNoRows) {
			return errs.NotFound("order not found")
		}
		if lookupErr != nil {
			return lookupErr
		}
		if ps != model.OrderPending {
			return errs.FailedPrecondition("only pending orders can be edited")
		}
		return errs.Conflict("order version mismatch")
	}
	return err
}

func (s *pgxStore) ReplaceOrderDetails(ctx context.Context, orderID int64, details []model.OrderDetail) error {
	if _, err := s.q.ExecContext(ctx, "DELETE FROM order_details WHERE order_id=$1", orderID); err != nil {
		return err
	}
	for i := range details {
		d := &details[i]
		d.OrderID = orderID
		if err := s.q.QueryRowContext(ctx,
			`INSERT INTO order_details (order_id, product_id, product_name, flower_name, unit_price, quantity, subtotal)
			 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
			d.OrderID, d.ProductID, d.ProductName, d.FlowerName, d.UnitPrice, d.Quantity, d.Subtotal).
			Scan(&d.ID, &d.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *pgxStore) UpdateOrderStatus(ctx context.Context, orderID int64, fromStatus, toStatus string, confirmedAt *time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE orders SET process_status=$1, confirmed_at=COALESCE($2, confirmed_at), version=version+1, updated_at=now()
		 WHERE id=$3 AND process_status=$4`,
		toStatus, nullTime(confirmedAt), orderID, fromStatus)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Conflict("order is not in the expected status")
	}
	return nil
}

func (s *pgxStore) CancelOrder(ctx context.Context, orderID int64, reason string, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE orders SET process_status='cancelled', cancel_reason=$1, version=version+1, updated_at=$2
		 WHERE id=$3 AND process_status IN ('pending','confirmed')`, reason, now, orderID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.FailedPrecondition("order cannot be cancelled in its current status")
	}
	return nil
}

func (s *pgxStore) AddPayment(ctx context.Context, orderID int64, amount int64, now time.Time) (*model.Order, error) {
	res, err := s.q.ExecContext(ctx,
		`UPDATE orders SET paid_amount = paid_amount + $1, updated_at=$2
		 WHERE id=$3 AND paid_amount + $1 <= total_amount AND process_status IN ('pending','confirmed','completed')`,
		amount, now, orderID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		o, lerr := s.GetOrder(ctx, orderID)
		if errors.Is(lerr, sql.ErrNoRows) || o == nil {
			return nil, errs.NotFound("order not found")
		}
		if lerr != nil {
			return nil, lerr
		}
		if o.ProcessStatus == model.OrderCancelled {
			return o, errs.FailedPrecondition("cannot pay a cancelled order")
		}
		return o, errs.FailedPrecondition("payment would exceed the amount due")
	}
	if _, err = s.q.ExecContext(ctx,
		`UPDATE orders SET payment_status = CASE WHEN paid_amount >= total_amount THEN 'paid' WHEN paid_amount > 0 THEN 'partial' ELSE 'unpaid' END,
		 updated_at=now() WHERE id=$1`, orderID); err != nil {
		return nil, err
	}
	return s.GetOrder(ctx, orderID)
}

func (s *pgxStore) CreateStatusRecord(ctx context.Context, r *model.StatusRecord) error {
	return notFoundOrErr(s.q.QueryRowContext(ctx,
		`INSERT INTO status_records (order_id, action, from_status, to_status, amount, reason, note, operator, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		r.OrderID, r.Action, r.FromStatus, r.ToStatus, r.Amount, r.Reason, r.Note, r.Operator, r.CreatedAt).Scan(&r.ID))
}
