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

func (s *pgxStore) queryTasks(ctx context.Context, query string, args ...any) ([]model.ProductionTask, error) {
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ProductionTask, error) {
		t, err := scanTask(r)
		if err != nil {
			return model.ProductionTask{}, err
		}
		return *t, nil
	})
}

func (s *pgxStore) CreateTasks(ctx context.Context, tasks []model.ProductionTask) error {
	for i := range tasks {
		t := &tasks[i]
		err := s.q.QueryRowContext(ctx,
			`INSERT INTO production_tasks (order_id, detail_id, florist_id, status, quantity, assigned_at)
			 VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at, updated_at`,
			t.OrderID, t.DetailID, nullInt(t.FloristID), t.Status, t.Quantity, nullTime(t.AssignedAt)).
			Scan(&t.ID, &t.CreatedAt, &t.UpdatedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *pgxStore) GetTask(ctx context.Context, id int64) (*model.ProductionTask, error) {
	return scanTask(s.q.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE t.id=$1`, taskSelectCols, taskFrom), id))
}

func (s *pgxStore) ListTasks(ctx context.Context, f TaskFilter) ([]model.ProductionTask, error) {
	var conds []string
	var args []any
	add := func(c string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(c, len(args)))
	}
	if f.OrderID != 0 {
		add("t.order_id=$%d", f.OrderID)
	}
	if f.FloristID != 0 {
		add("t.florist_id=$%d", f.FloristID)
	}
	if f.Status != "" {
		add("t.status=$%d", f.Status)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	return s.queryTasks(ctx,
		fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY t.id DESC LIMIT $%d OFFSET $%d`, taskSelectCols, taskFrom, where, len(args)-1, len(args)), args...)
}

func (s *pgxStore) AssignTask(ctx context.Context, taskID, floristID int64, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE production_tasks SET florist_id=$1, assigned_at=$2, updated_at=now()
		 WHERE id=$3 AND status!='completed'`, floristID, now, taskID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.taskConflict(ctx, taskID, "completed tasks cannot be reassigned")
	}
	return nil
}

func (s *pgxStore) UpdateTaskStatus(ctx context.Context, taskID int64, fromStatus, toStatus string, now time.Time) error {
	res, err := s.q.ExecContext(ctx,
		`UPDATE production_tasks SET status=$1,
		 completed_at=CASE WHEN $1='completed' THEN $2 ELSE completed_at END,
		 updated_at=$2 WHERE id=$3 AND status=$4`, toStatus, now, taskID, fromStatus)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.taskConflict(ctx, taskID, "task is not in the expected status")
	}
	return nil
}

func (s *pgxStore) taskConflict(ctx context.Context, taskID int64, msg string) error {
	var id int64
	err := s.q.QueryRowContext(ctx, "SELECT id FROM production_tasks WHERE id=$1", taskID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.NotFound("task not found")
	}
	if err != nil {
		return err
	}
	return errs.Conflict(msg)
}

func (s *pgxStore) StatsTodayMaking(ctx context.Context) ([]model.ProductionTask, error) {
	return s.queryTasks(ctx, fmt.Sprintf(
		`SELECT %s FROM %s WHERE t.status IN ('pending_making','making') AND o.delivery_at::date = current_date ORDER BY o.delivery_at, t.id`, taskSelectCols, taskFrom))
}

func (s *pgxStore) StatsUpcomingDelivery(ctx context.Context, limit int) ([]model.ProductionTask, error) {
	if limit <= 0 {
		limit = 20
	}
	return s.queryTasks(ctx, fmt.Sprintf(
		`SELECT %s FROM %s WHERE t.status='pending_delivery' ORDER BY o.delivery_at, t.id LIMIT $1`, taskSelectCols, taskFrom), limit)
}

func (s *pgxStore) StatsOutstanding(ctx context.Context) (*model.OutstandingSummary, error) {
	rows, err := s.q.QueryContext(ctx,
		`SELECT o.id, o.number, c.name, o.total_amount, o.paid_amount, (o.total_amount-o.paid_amount), o.delivery_at
		 FROM orders o JOIN customers c ON c.id=o.customer_id
		 WHERE o.paid_amount < o.total_amount AND o.process_status != 'cancelled' ORDER BY o.delivery_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sum := &model.OutstandingSummary{Orders: []model.OrderBrief{}}
	for rows.Next() {
		var b model.OrderBrief
		if err := rows.Scan(&b.ID, &b.Number, &b.CustomerName, &b.TotalAmount, &b.PaidAmount, &b.Outstanding, &b.DeliveryAt); err != nil {
			return nil, err
		}
		sum.TotalOutstanding += b.Outstanding
		sum.OrderCount++
		sum.Orders = append(sum.Orders, b)
	}
	return sum, rows.Err()
}

func (s *pgxStore) StatsHotProducts(ctx context.Context, limit int) ([]model.ProductStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx,
		`SELECT d.product_id, MAX(d.product_name), MAX(d.flower_name), SUM(d.quantity), SUM(d.subtotal)
		 FROM order_details d JOIN orders o ON o.id=d.order_id
		 WHERE o.process_status != 'cancelled'
		 GROUP BY d.product_id ORDER BY SUM(d.quantity) DESC, SUM(d.subtotal) DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ProductStat, error) {
		var ps model.ProductStat
		return ps, r.Scan(&ps.ProductID, &ps.ProductName, &ps.FlowerName, &ps.Quantity, &ps.Revenue)
	})
}
