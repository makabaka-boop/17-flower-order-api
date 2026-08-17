package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

const shiftCols = `id,name,to_char(start_time,'HH24:MI'),to_char(end_time,'HH24:MI'),cross_day,enabled,archived_at,version,created_at,updated_at`

func scanShift(r scanner) (*model.Shift, error) {
	sh := &model.Shift{}
	err := r.Scan(&sh.ID, &sh.Name, &sh.StartTime, &sh.EndTime, &sh.CrossDay, &sh.Enabled, &sh.ArchivedAt, &sh.Version, &sh.CreatedAt, &sh.UpdatedAt)
	return sh, notFoundOrErr(err)
}
func (s *pgxStore) CreateShift(ctx context.Context, sh *model.Shift) error {
	return s.q.QueryRowContext(ctx, `INSERT INTO shifts(name,start_time,end_time,cross_day,enabled) VALUES($1,$2,$3,$4,$5) RETURNING id,version,created_at,updated_at`, sh.Name, sh.StartTime, sh.EndTime, sh.CrossDay, sh.Enabled).Scan(&sh.ID, &sh.Version, &sh.CreatedAt, &sh.UpdatedAt)
}
func (s *pgxStore) GetShift(ctx context.Context, id int64) (*model.Shift, error) {
	return scanShift(s.q.QueryRowContext(ctx, `SELECT `+shiftCols+` FROM shifts WHERE id=$1`, id))
}
func (s *pgxStore) UpdateShift(ctx context.Context, sh *model.Shift) error {
	err := s.q.QueryRowContext(ctx, `UPDATE shifts SET name=$1,start_time=$2,end_time=$3,cross_day=$4,enabled=$5,version=version+1,updated_at=now() WHERE id=$6 AND version=$7 AND archived_at IS NULL RETURNING version,updated_at`, sh.Name, sh.StartTime, sh.EndTime, sh.CrossDay, sh.Enabled, sh.ID, sh.Version).Scan(&sh.Version, &sh.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return errs.Conflict("shift version mismatch or archived")
	}
	return err
}
func (s *pgxStore) ArchiveShift(ctx context.Context, id int64, version int, now time.Time) error {
	res, err := s.q.ExecContext(ctx, `UPDATE shifts SET archived_at=$1,enabled=false,version=version+1,updated_at=$1 WHERE id=$2 AND version=$3 AND archived_at IS NULL`, now, id, version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Conflict("shift version mismatch or archived")
	}
	return nil
}
func (s *pgxStore) ListShifts(ctx context.Context, f PageFilter) ([]model.Shift, int, error) {
	where := " WHERE archived_at IS NULL"
	args := []any{}
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		where += " AND name ILIKE $1"
	}
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM shifts"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM shifts%s ORDER BY id DESC LIMIT $%d OFFSET $%d`, shiftCols, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.Shift, error) {
		v, e := scanShift(r)
		if e != nil {
			return model.Shift{}, e
		}
		return *v, nil
	})
	return items, total, err
}

const scheduleCols = `sc.id,sc.florist_id,f.name,sc.shift_id,sh.name,sc.work_date,sc.starts_at,sc.ends_at,sc.status,sc.version,sc.created_at,sc.updated_at`
const scheduleFrom = `schedules sc JOIN florists f ON f.id=sc.florist_id JOIN shifts sh ON sh.id=sc.shift_id`

func scanSchedule(r scanner) (*model.Schedule, error) {
	v := &model.Schedule{}
	err := r.Scan(&v.ID, &v.FloristID, &v.FloristName, &v.ShiftID, &v.ShiftName, &v.WorkDate, &v.StartsAt, &v.EndsAt, &v.Status, &v.Version, &v.CreatedAt, &v.UpdatedAt)
	return v, notFoundOrErr(err)
}
func (s *pgxStore) CreateSchedule(ctx context.Context, sc *model.Schedule, operator string) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		if err := tx.q.QueryRowContext(ctx, `INSERT INTO schedules(florist_id,shift_id,work_date,starts_at,ends_at,status) VALUES($1,$2,$3,$4,$5,'active') RETURNING id,version,created_at,updated_at`, sc.FloristID, sc.ShiftID, sc.WorkDate, sc.StartsAt, sc.EndsAt).Scan(&sc.ID, &sc.Version, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
			return err
		}
		sc.Status = model.ScheduleActive
		after, _ := json.Marshal(sc)
		_, err := tx.q.ExecContext(ctx, `INSERT INTO schedule_history(schedule_id,action,before_snapshot,after_snapshot,operator) VALUES($1,'create','{}',$2,$3)`, sc.ID, after, operator)
		return err
	})
}
func (s *pgxStore) GetSchedule(ctx context.Context, id int64) (*model.Schedule, error) {
	return scanSchedule(s.q.QueryRowContext(ctx, `SELECT `+scheduleCols+` FROM `+scheduleFrom+` WHERE sc.id=$1`, id))
}
func (s *pgxStore) ChangeSchedule(ctx context.Context, sc *model.Schedule, operator string) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		old, err := tx.GetSchedule(ctx, sc.ID)
		if err != nil {
			return err
		}
		before, _ := json.Marshal(old)
		err = tx.q.QueryRowContext(ctx, `UPDATE schedules SET shift_id=$1,work_date=$2,starts_at=$3,ends_at=$4,version=version+1,updated_at=now() WHERE id=$5 AND version=$6 AND status='active' RETURNING version,updated_at`, sc.ShiftID, sc.WorkDate, sc.StartsAt, sc.EndsAt, sc.ID, sc.Version).Scan(&sc.Version, &sc.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.Conflict("schedule version mismatch or inactive")
		}
		if err != nil {
			return err
		}
		sc.Status = model.ScheduleActive
		after, _ := json.Marshal(sc)
		_, err = tx.q.ExecContext(ctx, `INSERT INTO schedule_history(schedule_id,action,before_snapshot,after_snapshot,operator) VALUES($1,'change',$2,$3,$4)`, sc.ID, before, after, operator)
		return err
	})
}
func (s *pgxStore) ListSchedules(ctx context.Context, f ScheduleFilter) ([]model.Schedule, int, error) {
	conds, args := []string{"1=1"}, []any{}
	add := func(c string, v any) { args = append(args, v); conds = append(conds, fmt.Sprintf(c, len(args))) }
	if f.FloristID != 0 {
		add("sc.florist_id=$%d", f.FloristID)
	}
	if f.ShiftID != 0 {
		add("sc.shift_id=$%d", f.ShiftID)
	}
	if f.Status != "" {
		add("sc.status=$%d", f.Status)
	}
	if !f.From.IsZero() {
		add("sc.starts_at>=$%d", f.From)
	}
	if !f.To.IsZero() {
		add("sc.ends_at<=$%d", f.To)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.q.QueryRowContext(ctx, `SELECT count(*) FROM `+scheduleFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY sc.starts_at DESC LIMIT $%d OFFSET $%d`, scheduleCols, scheduleFrom, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.Schedule, error) {
		v, e := scanSchedule(r)
		if e != nil {
			return model.Schedule{}, e
		}
		return *v, nil
	})
	return items, total, err
}
func (s *pgxStore) ListScheduleHistory(ctx context.Context, id int64) ([]model.ScheduleHistory, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT id,schedule_id,action,before_snapshot::text,after_snapshot::text,operator,created_at FROM schedule_history WHERE schedule_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ScheduleHistory, error) {
		var v model.ScheduleHistory
		return v, r.Scan(&v.ID, &v.ScheduleID, &v.Action, &v.BeforeSnapshot, &v.AfterSnapshot, &v.Operator, &v.CreatedAt)
	})
}
func (s *pgxStore) HasScheduleConflict(ctx context.Context, floristID, excludeID int64, start, end time.Time) (bool, error) {
	var yes bool
	err := s.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schedules WHERE florist_id=$1 AND id<>$2 AND status='active' AND starts_at<$4 AND ends_at>$3)`, floristID, excludeID, start, end).Scan(&yes)
	return yes, err
}
func (s *pgxStore) HasApprovedLeave(ctx context.Context, floristID int64, start, end time.Time) (bool, error) {
	var yes bool
	err := s.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM leave_records WHERE florist_id=$1 AND status='approved' AND starts_at<$3 AND ends_at>$2)`, floristID, start, end).Scan(&yes)
	return yes, err
}
func (s *pgxStore) IsFloristOnDuty(ctx context.Context, floristID int64, at time.Time) (bool, error) {
	var yes bool
	err := s.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schedules sc JOIN florists f ON f.id=sc.florist_id WHERE sc.florist_id=$1 AND sc.status='active' AND sc.starts_at<=$2 AND sc.ends_at>$2 AND f.enabled AND f.archived_at IS NULL AND NOT EXISTS(SELECT 1 FROM leave_records lr WHERE lr.florist_id=sc.florist_id AND lr.status='approved' AND lr.starts_at<=$2 AND lr.ends_at>$2))`, floristID, at).Scan(&yes)
	return yes, err
}

const leaveCols = `lr.id,lr.florist_id,f.name,lr.starts_at,lr.ends_at,lr.reason,lr.status,lr.version,lr.created_at,lr.updated_at`
const leaveFrom = `leave_records lr JOIN florists f ON f.id=lr.florist_id`

func scanLeave(r scanner) (*model.Leave, error) {
	v := &model.Leave{}
	err := r.Scan(&v.ID, &v.FloristID, &v.FloristName, &v.StartsAt, &v.EndsAt, &v.Reason, &v.Status, &v.Version, &v.CreatedAt, &v.UpdatedAt)
	return v, notFoundOrErr(err)
}
func (s *pgxStore) CreateLeave(ctx context.Context, v *model.Leave, operator string) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		if err := tx.q.QueryRowContext(ctx, `INSERT INTO leave_records(florist_id,starts_at,ends_at,reason,status) VALUES($1,$2,$3,$4,'pending') RETURNING id,version,created_at,updated_at`, v.FloristID, v.StartsAt, v.EndsAt, v.Reason).Scan(&v.ID, &v.Version, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return err
		}
		v.Status = model.LeavePending
		_, err := tx.q.ExecContext(ctx, `INSERT INTO leave_history(leave_id,from_status,to_status,operator,note) VALUES($1,'','pending',$2,'application submitted')`, v.ID, operator)
		return err
	})
}
func (s *pgxStore) GetLeave(ctx context.Context, id int64) (*model.Leave, error) {
	return scanLeave(s.q.QueryRowContext(ctx, `SELECT `+leaveCols+` FROM `+leaveFrom+` WHERE lr.id=$1`, id))
}
func (s *pgxStore) ReviewLeave(ctx context.Context, id int64, version int, status, operator, note string, now time.Time) error {
	return s.Tx(ctx, func(st Store) error {
		tx := st.(*pgxStore)
		res, err := tx.q.ExecContext(ctx, `UPDATE leave_records SET status=$1,version=version+1,updated_at=$2 WHERE id=$3 AND version=$4 AND status='pending'`, status, now, id, version)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errs.Conflict("leave version mismatch or already reviewed")
		}
		_, err = tx.q.ExecContext(ctx, `INSERT INTO leave_history(leave_id,from_status,to_status,operator,note,created_at) VALUES($1,'pending',$2,$3,$4,$5)`, id, status, operator, note, now)
		return err
	})
}
func (s *pgxStore) ListLeaves(ctx context.Context, f LeaveFilter) ([]model.Leave, int, error) {
	conds, args := []string{"1=1"}, []any{}
	add := func(c string, v any) { args = append(args, v); conds = append(conds, fmt.Sprintf(c, len(args))) }
	if f.FloristID != 0 {
		add("lr.florist_id=$%d", f.FloristID)
	}
	if f.Status != "" {
		add("lr.status=$%d", f.Status)
	}
	if !f.From.IsZero() {
		add("lr.starts_at>=$%d", f.From)
	}
	if !f.To.IsZero() {
		add("lr.ends_at<=$%d", f.To)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.q.QueryRowContext(ctx, `SELECT count(*) FROM `+leaveFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY lr.id DESC LIMIT $%d OFFSET $%d`, leaveCols, leaveFrom, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.Leave, error) {
		v, e := scanLeave(r)
		if e != nil {
			return model.Leave{}, e
		}
		return *v, nil
	})
	return items, total, err
}
func (s *pgxStore) ListLeaveHistory(ctx context.Context, id int64) ([]model.LeaveHistory, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT id,leave_id,from_status,to_status,operator,note,created_at FROM leave_history WHERE leave_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.LeaveHistory, error) {
		var v model.LeaveHistory
		return v, r.Scan(&v.ID, &v.LeaveID, &v.FromStatus, &v.ToStatus, &v.Operator, &v.Note, &v.CreatedAt)
	})
}

func (s *pgxStore) StartTaskWork(ctx context.Context, t *model.ProductionTask, now time.Time) error {
	if t.FloristID == nil {
		return errs.FailedPrecondition("task has no florist")
	}
	_, err := s.q.ExecContext(ctx, `INSERT INTO task_work_logs(task_id,order_id,florist_id,actual_start) VALUES($1,$2,$3,$4)`, t.ID, t.OrderID, *t.FloristID, now)
	return err
}
func (s *pgxStore) FinishTaskWork(ctx context.Context, taskID int64, now time.Time) error {
	res, err := s.q.ExecContext(ctx, `UPDATE task_work_logs SET actual_end=$1,duration_minutes=GREATEST(0,floor(extract(epoch FROM ($1-actual_start))/60)::int),updated_at=$1 WHERE task_id=$2 AND actual_end IS NULL`, now, taskID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.FailedPrecondition("task work has not started or is already finished")
	}
	return nil
}
func (s *pgxStore) ListTaskWork(ctx context.Context, f WorkLogFilter) ([]model.TaskWorkLog, int, error) {
	conds, args := []string{"1=1"}, []any{}
	add := func(c string, v any) { args = append(args, v); conds = append(conds, fmt.Sprintf(c, len(args))) }
	if f.FloristID != 0 {
		add("florist_id=$%d", f.FloristID)
	}
	if f.OrderID != 0 {
		add("order_id=$%d", f.OrderID)
	}
	if !f.From.IsZero() {
		add("actual_start>=$%d", f.From)
	}
	if !f.To.IsZero() {
		add("actual_start<$%d", f.To)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM task_work_logs"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := pageLimit(f.Page, f.PageSize)
	args = append(args, limit, offset)
	rows, err := s.q.QueryContext(ctx, fmt.Sprintf(`SELECT id,task_id,order_id,florist_id,actual_start,actual_end,duration_minutes,created_at,updated_at FROM task_work_logs%s ORDER BY actual_start DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items, err := collect(rows, func(r *sql.Rows) (model.TaskWorkLog, error) {
		var v model.TaskWorkLog
		return v, r.Scan(&v.ID, &v.TaskID, &v.OrderID, &v.FloristID, &v.ActualStart, &v.ActualEnd, &v.DurationMinutes, &v.CreatedAt, &v.UpdatedAt)
	})
	return items, total, err
}
func (s *pgxStore) StatsAttendance(ctx context.Context, date time.Time) ([]model.AttendanceStat, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT sc.florist_id,sc.id,f.name,sc.starts_at,sc.ends_at,min(w.actual_start),CASE WHEN min(w.actual_start) IS NOT NULL THEN 'present' WHEN sc.ends_at<now() THEN 'absent' ELSE 'scheduled' END FROM schedules sc JOIN florists f ON f.id=sc.florist_id LEFT JOIN task_work_logs w ON w.florist_id=sc.florist_id AND w.actual_start>=sc.starts_at AND w.actual_start<sc.ends_at WHERE sc.work_date=$1 AND sc.status='active' GROUP BY sc.id,f.name ORDER BY sc.starts_at,f.name`, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.AttendanceStat, error) {
		var v model.AttendanceStat
		return v, r.Scan(&v.FloristID, &v.ScheduleID, &v.FloristName, &v.StartsAt, &v.EndsAt, &v.ActualStart, &v.Status)
	})
}
func (s *pgxStore) StatsScheduleGaps(ctx context.Context, date time.Time, required int) ([]model.ScheduleGapStat, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT sh.id,sh.name,$2,count(sc.id)::int,GREATEST(0,$2-count(sc.id))::int FROM shifts sh LEFT JOIN schedules sc ON sc.shift_id=sh.id AND sc.work_date=$1 AND sc.status='active' WHERE sh.enabled AND sh.archived_at IS NULL GROUP BY sh.id,sh.name ORDER BY sh.id`, date, required)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.ScheduleGapStat, error) {
		var v model.ScheduleGapStat
		return v, r.Scan(&v.ShiftID, &v.ShiftName, &v.Required, &v.Scheduled, &v.Gap)
	})
}
func (s *pgxStore) StatsFloristHours(ctx context.Context, from, to time.Time, limit int) ([]model.WorkloadStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx, `SELECT w.florist_id,f.name,count(*)::int,COALESCE(sum(w.duration_minutes),0)::int FROM task_work_logs w JOIN florists f ON f.id=w.florist_id WHERE w.actual_end IS NOT NULL AND w.actual_start>=$1 AND w.actual_start<$2 GROUP BY w.florist_id,f.name ORDER BY sum(w.duration_minutes) DESC LIMIT $3`, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.WorkloadStat, error) {
		var v model.WorkloadStat
		return v, r.Scan(&v.FloristID, &v.FloristName, &v.TaskCount, &v.DurationMinutes)
	})
}
func (s *pgxStore) StatsOverdueWorkload(ctx context.Context, limit int) ([]model.OverdueWorkloadStat, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(ctx, `SELECT COALESCE(t.florist_id,0),COALESCE(f.name,'unassigned'),count(*)::int,sum(t.quantity)::int FROM production_tasks t JOIN orders o ON o.id=t.order_id LEFT JOIN florists f ON f.id=t.florist_id WHERE o.delivery_at<now() AND t.status!='completed' AND o.process_status!='cancelled' GROUP BY t.florist_id,f.name ORDER BY count(*) DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collect(rows, func(r *sql.Rows) (model.OverdueWorkloadStat, error) {
		var v model.OverdueWorkloadStat
		return v, r.Scan(&v.FloristID, &v.FloristName, &v.TaskCount, &v.Quantity)
	})
}
