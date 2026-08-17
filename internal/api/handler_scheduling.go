package api

import (
	"net/http"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

type archiveReq struct {
	Version int `json:"version"`
}
type reviewLeaveReq struct {
	Version  int    `json:"version"`
	Status   string `json:"status"`
	Operator string `json:"operator"`
	Note     string `json:"note"`
}

func (a *API) createShift(w http.ResponseWriter, r *http.Request) {
	var in service.ShiftInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.svc.CreateShift(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}
func (a *API) listShifts(w http.ResponseWriter, r *http.Request) {
	f := pageFilter(r)
	items, total, err := a.svc.ListShifts(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) getShift(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.Shift, error) { return a.svc.GetShift(r.Context(), id) }, http.StatusOK)
}
func (a *API) updateShift(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.ShiftUpdateInput) (*model.Shift, error) {
		return a.svc.UpdateShift(r.Context(), id, in)
	}, http.StatusOK)
}
func (a *API) archiveShift(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in archiveReq) (*struct{}, error) {
		return &struct{}{}, a.svc.ArchiveShift(r.Context(), id, in.Version)
	}, http.StatusNoContent)
}

func (a *API) createSchedule(w http.ResponseWriter, r *http.Request) {
	var in service.ScheduleInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.svc.CreateSchedule(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}
func scheduleFilter(r *http.Request) (store.ScheduleFilter, error) {
	from, err := queryTime(r, "from")
	if err != nil {
		return store.ScheduleFilter{}, err
	}
	to, err := queryTime(r, "to")
	if err != nil {
		return store.ScheduleFilter{}, err
	}
	return store.ScheduleFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), FloristID: queryInt64(r, "florist_id"), ShiftID: queryInt64(r, "shift_id"), Status: r.URL.Query().Get("status"), From: from, To: to}, nil
}
func (a *API) listSchedules(w http.ResponseWriter, r *http.Request) {
	f, err := scheduleFilter(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, total, err := a.svc.ListSchedules(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) getSchedule(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.Schedule, error) { return a.svc.GetSchedule(r.Context(), id) }, http.StatusOK)
}
func (a *API) changeSchedule(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.ScheduleChangeInput) (*model.Schedule, error) {
		return a.svc.ChangeSchedule(r.Context(), id, in)
	}, http.StatusOK)
}
func (a *API) scheduleHistory(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.ScheduleHistory(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) applyLeave(w http.ResponseWriter, r *http.Request) {
	var in service.LeaveInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.svc.ApplyLeave(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}
func leaveFilter(r *http.Request) (store.LeaveFilter, error) {
	from, err := queryTime(r, "from")
	if err != nil {
		return store.LeaveFilter{}, err
	}
	to, err := queryTime(r, "to")
	if err != nil {
		return store.LeaveFilter{}, err
	}
	return store.LeaveFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), FloristID: queryInt64(r, "florist_id"), Status: r.URL.Query().Get("status"), From: from, To: to}, nil
}
func (a *API) listLeaves(w http.ResponseWriter, r *http.Request) {
	f, err := leaveFilter(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, total, err := a.svc.ListLeaves(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) getLeave(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.Leave, error) { return a.svc.GetLeave(r.Context(), id) }, http.StatusOK)
}
func (a *API) reviewLeave(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in reviewLeaveReq) (*model.Leave, error) {
		return a.svc.ReviewLeave(r.Context(), id, in.Version, in.Status, in.Operator, in.Note)
	}, http.StatusOK)
}
func (a *API) leaveHistory(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.LeaveHistory(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) listTaskWork(w http.ResponseWriter, r *http.Request) {
	from, err := queryTime(r, "from")
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	to, err := queryTime(r, "to")
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	f := store.WorkLogFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), FloristID: queryInt64(r, "florist_id"), OrderID: queryInt64(r, "order_id"), From: from, To: to}
	items, total, err := a.svc.ListTaskWork(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func queryDate(r *http.Request) (time.Time, error) {
	v := r.URL.Query().Get("date")
	if v == "" {
		v = time.Now().Format("2006-01-02")
	}
	d, err := time.ParseInLocation("2006-01-02", v, time.Local)
	if err != nil {
		return time.Time{}, errs.InvalidArgument("date must use YYYY-MM-DD")
	}
	return d, nil
}
func (a *API) statsAttendance(w http.ResponseWriter, r *http.Request) {
	d, err := queryDate(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.StatsAttendance(r.Context(), d)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}
func (a *API) statsScheduleGaps(w http.ResponseWriter, r *http.Request) {
	d, err := queryDate(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.StatsScheduleGaps(r.Context(), d, queryInt(r, "required", 1))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) statsFloristHours(w http.ResponseWriter, r *http.Request) {
	from, err := queryTime(r, "from")
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	to, err := queryTime(r, "to")
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.StatsFloristHours(r.Context(), from, to, queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) statsOverdueWorkload(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsOverdueWorkload(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
