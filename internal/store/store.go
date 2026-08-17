// Package store defines the persistence interface and its PostgreSQL impl.
// The Store interface owns SQL and atomicity but no business rules; all
// validation/workflow lives in the service layer, which composes Store
// primitives inside transactions (see Tx).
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

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
)

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type scanner interface{ Scan(...any) error }

type PageFilter struct {
	Page, PageSize int
	Search         string
}

type OrderFilter struct {
	Page, PageSize               int
	Number                       string
	CustomerID, FloristID        int64
	DeliveryFrom, DeliveryTo     time.Time
	ProcessStatus, PaymentStatus string
}

type TaskFilter struct {
	Page, PageSize     int
	OrderID, FloristID int64
	Status             string
}

type ScheduleFilter struct {
	Page, PageSize     int
	FloristID, ShiftID int64
	Status             string
	From, To           time.Time
}

type LeaveFilter struct {
	Page, PageSize int
	FloristID      int64
	Status         string
	From, To       time.Time
}

type WorkLogFilter struct {
	Page, PageSize     int
	FloristID, OrderID int64
	From, To           time.Time
}

type Store interface {
	Tx(ctx context.Context, fn func(Store) error) error
	NextOrderNumber(ctx context.Context, now time.Time) (string, error)

	CreateOrder(ctx context.Context, o *model.Order, details []model.OrderDetail, record *model.StatusRecord) error
	GetOrder(ctx context.Context, id int64) (*model.Order, error)
	GetOrderDetails(ctx context.Context, orderID int64) ([]model.OrderDetail, error)
	GetOrderTasks(ctx context.Context, orderID int64) ([]model.ProductionTask, error)
	GetOrderRecords(ctx context.Context, orderID int64) ([]model.StatusRecord, error)
	ListOrders(ctx context.Context, f OrderFilter) ([]model.Order, int, error)
	UpdateOrder(ctx context.Context, o *model.Order) error
	ReplaceOrderDetails(ctx context.Context, orderID int64, details []model.OrderDetail) error
	UpdateOrderStatus(ctx context.Context, orderID int64, fromStatus, toStatus string, confirmedAt *time.Time) error
	CancelOrder(ctx context.Context, orderID int64, reason string, now time.Time) error
	AddPayment(ctx context.Context, orderID int64, amount int64, now time.Time) (*model.Order, error)

	ListTasks(ctx context.Context, f TaskFilter) ([]model.ProductionTask, error)
	GetTask(ctx context.Context, id int64) (*model.ProductionTask, error)
	CreateTasks(ctx context.Context, tasks []model.ProductionTask) error
	AssignTask(ctx context.Context, taskID, floristID int64, now time.Time) error
	UpdateTaskStatus(ctx context.Context, taskID int64, fromStatus, toStatus string, now time.Time) error
	CreateStatusRecord(ctx context.Context, r *model.StatusRecord) error

	CreateCustomer(ctx context.Context, c *model.Customer) error
	GetCustomer(ctx context.Context, id int64) (*model.Customer, error)
	UpdateCustomer(ctx context.Context, c *model.Customer) error
	ArchiveCustomer(ctx context.Context, id int64, now time.Time) error
	ListCustomers(ctx context.Context, f PageFilter) ([]model.Customer, int, error)

	CreateFlower(ctx context.Context, f *model.Flower) error
	GetFlower(ctx context.Context, id int64) (*model.Flower, error)
	UpdateFlower(ctx context.Context, f *model.Flower) error
	ArchiveFlower(ctx context.Context, id int64, now time.Time) error
	ListFlowers(ctx context.Context, f PageFilter) ([]model.Flower, int, error)

	CreateProduct(ctx context.Context, p *model.Product) error
	GetProduct(ctx context.Context, id int64) (*model.Product, error)
	UpdateProduct(ctx context.Context, p *model.Product) error
	ArchiveProduct(ctx context.Context, id int64, now time.Time) error
	ListProducts(ctx context.Context, f PageFilter) ([]model.Product, int, error)
	GetProductsByIDs(ctx context.Context, ids []int64) (map[int64]*model.Product, error)

	CreateFlorist(ctx context.Context, f *model.Florist) error
	GetFlorist(ctx context.Context, id int64) (*model.Florist, error)
	UpdateFlorist(ctx context.Context, f *model.Florist) error
	ArchiveFlorist(ctx context.Context, id int64, now time.Time) error
	ListFlorists(ctx context.Context, f PageFilter) ([]model.Florist, int, error)

	StatsTodayMaking(ctx context.Context) ([]model.ProductionTask, error)
	StatsUpcomingDelivery(ctx context.Context, limit int) ([]model.ProductionTask, error)
	StatsOutstanding(ctx context.Context) (*model.OutstandingSummary, error)
	StatsHotProducts(ctx context.Context, limit int) ([]model.ProductStat, error)

	CreateShift(ctx context.Context, sh *model.Shift) error
	GetShift(ctx context.Context, id int64) (*model.Shift, error)
	UpdateShift(ctx context.Context, sh *model.Shift) error
	ArchiveShift(ctx context.Context, id int64, version int, now time.Time) error
	ListShifts(ctx context.Context, f PageFilter) ([]model.Shift, int, error)
	CreateSchedule(ctx context.Context, sc *model.Schedule, operator string) error
	GetSchedule(ctx context.Context, id int64) (*model.Schedule, error)
	ChangeSchedule(ctx context.Context, sc *model.Schedule, operator string) error
	ListSchedules(ctx context.Context, f ScheduleFilter) ([]model.Schedule, int, error)
	ListScheduleHistory(ctx context.Context, scheduleID int64) ([]model.ScheduleHistory, error)
	HasScheduleConflict(ctx context.Context, floristID, excludeID int64, startsAt, endsAt time.Time) (bool, error)
	HasApprovedLeave(ctx context.Context, floristID int64, startsAt, endsAt time.Time) (bool, error)
	IsFloristOnDuty(ctx context.Context, floristID int64, at time.Time) (bool, error)
	CreateLeave(ctx context.Context, leave *model.Leave, operator string) error
	GetLeave(ctx context.Context, id int64) (*model.Leave, error)
	ReviewLeave(ctx context.Context, id int64, version int, status, operator, note string, now time.Time) error
	ListLeaves(ctx context.Context, f LeaveFilter) ([]model.Leave, int, error)
	ListLeaveHistory(ctx context.Context, leaveID int64) ([]model.LeaveHistory, error)
	StartTaskWork(ctx context.Context, task *model.ProductionTask, now time.Time) error
	FinishTaskWork(ctx context.Context, taskID int64, now time.Time) error
	ListTaskWork(ctx context.Context, f WorkLogFilter) ([]model.TaskWorkLog, int, error)
	StatsAttendance(ctx context.Context, date time.Time) ([]model.AttendanceStat, error)
	StatsScheduleGaps(ctx context.Context, date time.Time, required int) ([]model.ScheduleGapStat, error)
	StatsFloristHours(ctx context.Context, from, to time.Time, limit int) ([]model.WorkloadStat, error)
	StatsOverdueWorkload(ctx context.Context, limit int) ([]model.OverdueWorkloadStat, error)
}

type pgxStore struct {
	db *sql.DB
	q  querier
	tx *sql.Tx // non-nil when running inside a transaction
}

func Open(dsn string, maxConns int32) (*sql.DB, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	if maxConns > 0 {
		db.SetMaxOpenConns(int(maxConns))
		db.SetMaxIdleConns(int(maxConns))
	}
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

func New(db *sql.DB) Store { return &pgxStore{db: db, q: db} }

func (s *pgxStore) Tx(ctx context.Context, fn func(Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	st := &pgxStore{db: s.db, q: tx, tx: tx}
	if err := fn(st); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func pageLimit(page, size int) (int, int) {
	if size <= 0 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	if page <= 0 {
		page = 1
	}
	return size, (page - 1) * size
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullTime(p *time.Time) any {
	if p == nil {
		return nil
	}
	return *p
}

func ptrInt64(v sql.NullInt64) *int64 {
	if v.Valid {
		x := v.Int64
		return &x
	}
	return nil
}

func ptrTime(v sql.NullTime) *time.Time {
	if v.Valid {
		t := v.Time
		return &t
	}
	return nil
}

func notFoundOrErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errs.NotFound("record not found")
	}
	return err
}

func (s *pgxStore) versionErr(ctx context.Context, table string, id int64, version int) error {
	var v int
	var ar sql.NullTime
	err := s.q.QueryRowContext(ctx, fmt.Sprintf("SELECT version, archived_at FROM %s WHERE id=$1", table), id).Scan(&v, &ar)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.NotFound("record not found")
	}
	if err != nil {
		return err
	}
	if ar.Valid {
		return errs.FailedPrecondition("record is archived")
	}
	if v != version {
		return errs.Conflict("version mismatch")
	}
	return errs.Conflict("record is not editable")
}

func (s *pgxStore) archive(ctx context.Context, table string, id int64, now time.Time) error {
	res, err := s.q.ExecContext(ctx, fmt.Sprintf("UPDATE %s SET archived_at=$1, version=version+1 WHERE id=$2 AND archived_at IS NULL", table), now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var ar sql.NullTime
		err := s.q.QueryRowContext(ctx, fmt.Sprintf("SELECT archived_at FROM %s WHERE id=$1", table), id).Scan(&ar)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.NotFound("record not found")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func collect[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error)) ([]T, error) {
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func collectPage[T any](rows *sql.Rows, total int, scan func(*sql.Rows) (T, error)) ([]T, int, error) {
	items, err := collect(rows, scan)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func searchWhere(searchCols, search string, args []any) (string, []any) {
	if search == "" || searchCols == "" {
		return "archived_at IS NULL", args
	}
	args = append(args, "%"+search+"%")
	var parts []string
	for _, c := range strings.Split(searchCols, ",") {
		parts = append(parts, fmt.Sprintf("%s ILIKE $%d", strings.TrimSpace(c), len(args)))
	}
	return "archived_at IS NULL AND (" + strings.Join(parts, " OR ") + ")", args
}

func listPage[T any](ctx context.Context, q querier, from, cols, orderCol, searchCols string, f PageFilter, scan func(*sql.Rows) (T, error)) ([]T, int, error) {
	where, args := searchWhere(searchCols, f.Search, nil)
	var total int
	if err := q.QueryRowContext(ctx, fmt.Sprintf("SELECT count(*) FROM %s WHERE %s", from, where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := q.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %s WHERE %s ORDER BY %s DESC LIMIT $%d OFFSET $%d", cols, from, where, orderCol, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	return collectPage(rows, total, scan)
}
