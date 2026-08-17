package service

import (
	"context"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

type ShiftInput struct {
	Name      string `json:"name"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	CrossDay  bool   `json:"cross_day"`
	Enabled   bool   `json:"enabled"`
}
type ShiftUpdateInput struct {
	ShiftInput
	Version int `json:"version"`
}
type ScheduleInput struct {
	FloristID int64  `json:"florist_id"`
	ShiftID   int64  `json:"shift_id"`
	WorkDate  string `json:"work_date"`
	Operator  string `json:"operator"`
}
type ScheduleChangeInput struct {
	ShiftID  int64  `json:"shift_id"`
	WorkDate string `json:"work_date"`
	Version  int    `json:"version"`
	Operator string `json:"operator"`
}
type LeaveInput struct {
	FloristID int64     `json:"florist_id"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Reason    string    `json:"reason"`
	Operator  string    `json:"operator"`
}

func validateShift(in ShiftInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return errs.InvalidArgument("shift name is required")
	}
	start, e1 := time.Parse("15:04", in.StartTime)
	end, e2 := time.Parse("15:04", in.EndTime)
	if e1 != nil || e2 != nil || start.Equal(end) {
		return errs.InvalidArgument("shift times must use HH:MM and differ")
	}
	if !in.CrossDay && !end.After(start) {
		return errs.InvalidArgument("end_time must be after start_time for a fixed shift")
	}
	if in.CrossDay && end.After(start) {
		return errs.InvalidArgument("end_time must be before start_time for a cross-day shift")
	}
	return nil
}
func scheduleTimes(date string, sh *model.Shift) (time.Time, time.Time, time.Time, error) {
	day, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, errs.InvalidArgument("work_date must use YYYY-MM-DD")
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", date+" "+sh.StartTime, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	end, err := time.ParseInLocation("2006-01-02 15:04", date+" "+sh.EndTime, time.Local)
	if err != nil {
		return time.Time{}, time.Time{}, time.Time{}, err
	}
	if sh.CrossDay {
		end = end.AddDate(0, 0, 1)
	}
	return day, start, end, nil
}
func (svc *Service) activeFlorist(ctx context.Context, id int64) error {
	f, err := svc.store.GetFlorist(ctx, id)
	if err != nil {
		return err
	}
	if !f.Enabled || f.ArchivedAt != nil {
		return errs.FailedPrecondition("only enabled, unarchived florists can be scheduled")
	}
	return nil
}

func (svc *Service) CreateShift(ctx context.Context, in ShiftInput) (*model.Shift, error) {
	if err := validateShift(in); err != nil {
		return nil, err
	}
	v := &model.Shift{Name: in.Name, StartTime: in.StartTime, EndTime: in.EndTime, CrossDay: in.CrossDay, Enabled: in.Enabled}
	if err := svc.store.CreateShift(ctx, v); err != nil {
		return nil, err
	}
	return svc.store.GetShift(ctx, v.ID)
}
func (svc *Service) GetShift(ctx context.Context, id int64) (*model.Shift, error) {
	return svc.store.GetShift(ctx, id)
}
func (svc *Service) UpdateShift(ctx context.Context, id int64, in ShiftUpdateInput) (*model.Shift, error) {
	if err := validateShift(in.ShiftInput); err != nil {
		return nil, err
	}
	v := &model.Shift{ID: id, Name: in.Name, StartTime: in.StartTime, EndTime: in.EndTime, CrossDay: in.CrossDay, Enabled: in.Enabled, Version: in.Version}
	if err := svc.store.UpdateShift(ctx, v); err != nil {
		return nil, err
	}
	return svc.store.GetShift(ctx, id)
}
func (svc *Service) ArchiveShift(ctx context.Context, id int64, version int) error {
	return svc.store.ArchiveShift(ctx, id, version, time.Now())
}
func (svc *Service) ListShifts(ctx context.Context, f store.PageFilter) ([]model.Shift, int, error) {
	return svc.store.ListShifts(ctx, f)
}

func (svc *Service) CreateSchedule(ctx context.Context, in ScheduleInput) (*model.Schedule, error) {
	if err := svc.activeFlorist(ctx, in.FloristID); err != nil {
		return nil, err
	}
	sh, err := svc.store.GetShift(ctx, in.ShiftID)
	if err != nil {
		return nil, err
	}
	if !sh.Enabled || sh.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("shift is disabled or archived")
	}
	day, start, end, err := scheduleTimes(in.WorkDate, sh)
	if err != nil {
		return nil, err
	}
	conflict, err := svc.store.HasScheduleConflict(ctx, in.FloristID, 0, start, end)
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, errs.Conflict("florist already has an overlapping schedule")
	}
	leave, err := svc.store.HasApprovedLeave(ctx, in.FloristID, start, end)
	if err != nil {
		return nil, err
	}
	if leave {
		return nil, errs.Conflict("florist has approved leave in this period")
	}
	v := &model.Schedule{FloristID: in.FloristID, ShiftID: in.ShiftID, WorkDate: day, StartsAt: start, EndsAt: end, Status: model.ScheduleActive}
	if err := svc.store.CreateSchedule(ctx, v, in.Operator); err != nil {
		return nil, err
	}
	return svc.store.GetSchedule(ctx, v.ID)
}
func (svc *Service) GetSchedule(ctx context.Context, id int64) (*model.Schedule, error) {
	return svc.store.GetSchedule(ctx, id)
}
func (svc *Service) ChangeSchedule(ctx context.Context, id int64, in ScheduleChangeInput) (*model.Schedule, error) {
	old, err := svc.store.GetSchedule(ctx, id)
	if err != nil {
		return nil, err
	}
	if old.Version != in.Version {
		return nil, errs.Conflict("schedule version mismatch")
	}
	if err := svc.activeFlorist(ctx, old.FloristID); err != nil {
		return nil, err
	}
	sh, err := svc.store.GetShift(ctx, in.ShiftID)
	if err != nil {
		return nil, err
	}
	if !sh.Enabled || sh.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("shift is disabled or archived")
	}
	day, start, end, err := scheduleTimes(in.WorkDate, sh)
	if err != nil {
		return nil, err
	}
	conflict, err := svc.store.HasScheduleConflict(ctx, old.FloristID, id, start, end)
	if err != nil {
		return nil, err
	}
	if conflict {
		return nil, errs.Conflict("florist already has an overlapping schedule")
	}
	leave, err := svc.store.HasApprovedLeave(ctx, old.FloristID, start, end)
	if err != nil {
		return nil, err
	}
	if leave {
		return nil, errs.Conflict("florist has approved leave in this period")
	}
	v := &model.Schedule{ID: id, FloristID: old.FloristID, ShiftID: in.ShiftID, WorkDate: day, StartsAt: start, EndsAt: end, Version: in.Version}
	if err := svc.store.ChangeSchedule(ctx, v, in.Operator); err != nil {
		return nil, err
	}
	return svc.store.GetSchedule(ctx, id)
}
func (svc *Service) ListSchedules(ctx context.Context, f store.ScheduleFilter) ([]model.Schedule, int, error) {
	return svc.store.ListSchedules(ctx, f)
}
func (svc *Service) ScheduleHistory(ctx context.Context, id int64) ([]model.ScheduleHistory, error) {
	if _, err := svc.store.GetSchedule(ctx, id); err != nil {
		return nil, err
	}
	return svc.store.ListScheduleHistory(ctx, id)
}

func (svc *Service) ApplyLeave(ctx context.Context, in LeaveInput) (*model.Leave, error) {
	if err := svc.activeFlorist(ctx, in.FloristID); err != nil {
		return nil, err
	}
	if !in.EndsAt.After(in.StartsAt) || strings.TrimSpace(in.Reason) == "" {
		return nil, errs.InvalidArgument("leave time range and reason are required")
	}
	v := &model.Leave{FloristID: in.FloristID, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Reason: in.Reason, Status: model.LeavePending}
	if err := svc.store.CreateLeave(ctx, v, in.Operator); err != nil {
		return nil, err
	}
	return svc.store.GetLeave(ctx, v.ID)
}
func (svc *Service) GetLeave(ctx context.Context, id int64) (*model.Leave, error) {
	return svc.store.GetLeave(ctx, id)
}
func (svc *Service) ReviewLeave(ctx context.Context, id int64, version int, status, operator, note string) (*model.Leave, error) {
	if status != model.LeaveApproved && status != model.LeaveRejected {
		return nil, errs.InvalidArgument("review status must be approved or rejected")
	}
	v, err := svc.store.GetLeave(ctx, id)
	if err != nil {
		return nil, err
	}
	if v.Version != version || v.Status != model.LeavePending {
		return nil, errs.Conflict("leave version mismatch or already reviewed")
	}
	if status == model.LeaveApproved {
		conflict, err := svc.store.HasScheduleConflict(ctx, v.FloristID, 0, v.StartsAt, v.EndsAt)
		if err != nil {
			return nil, err
		}
		if conflict {
			return nil, errs.Conflict("approved leave would overlap an active schedule")
		}
		other, err := svc.store.HasApprovedLeave(ctx, v.FloristID, v.StartsAt, v.EndsAt)
		if err != nil {
			return nil, err
		}
		if other {
			return nil, errs.Conflict("approved leave overlaps another leave")
		}
	}
	if err := svc.store.ReviewLeave(ctx, id, version, status, operator, note, time.Now()); err != nil {
		return nil, err
	}
	return svc.store.GetLeave(ctx, id)
}
func (svc *Service) ListLeaves(ctx context.Context, f store.LeaveFilter) ([]model.Leave, int, error) {
	return svc.store.ListLeaves(ctx, f)
}
func (svc *Service) LeaveHistory(ctx context.Context, id int64) ([]model.LeaveHistory, error) {
	if _, err := svc.store.GetLeave(ctx, id); err != nil {
		return nil, err
	}
	return svc.store.ListLeaveHistory(ctx, id)
}
func (svc *Service) ListTaskWork(ctx context.Context, f store.WorkLogFilter) ([]model.TaskWorkLog, int, error) {
	return svc.store.ListTaskWork(ctx, f)
}
func (svc *Service) StatsAttendance(ctx context.Context, date time.Time) ([]model.AttendanceStat, error) {
	return svc.store.StatsAttendance(ctx, date)
}
func (svc *Service) StatsScheduleGaps(ctx context.Context, date time.Time, required int) ([]model.ScheduleGapStat, error) {
	if required <= 0 {
		required = 1
	}
	return svc.store.StatsScheduleGaps(ctx, date, required)
}
func (svc *Service) StatsFloristHours(ctx context.Context, from, to time.Time, limit int) ([]model.WorkloadStat, error) {
	if from.IsZero() {
		from = time.Now().AddDate(0, 0, -30)
	}
	if to.IsZero() {
		to = time.Now().AddDate(0, 0, 1)
	}
	return svc.store.StatsFloristHours(ctx, from, to, limit)
}
func (svc *Service) StatsOverdueWorkload(ctx context.Context, limit int) ([]model.OverdueWorkloadStat, error) {
	return svc.store.StatsOverdueWorkload(ctx, limit)
}
