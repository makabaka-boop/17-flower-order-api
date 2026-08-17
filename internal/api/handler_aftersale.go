package api

import (
	"net/http"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

type applyAftersaleReq struct {
	OrderID     int64                          `json:"order_id"`
	Reason      string                         `json:"reason"`
	Description string                         `json:"description"`
	Operator    string                         `json:"operator"`
	Details     []service.AftersaleDetailInput `json:"details"`
}

func (a *API) applyAftersale(w http.ResponseWriter, r *http.Request) {
	var req applyAftersaleReq
	if err := readJSON(r, &req); err != nil {
		a.writeError(w, r, err)
		return
	}
	in := service.ApplyAftersaleInput{
		OrderID: req.OrderID, Reason: req.Reason, Description: req.Description,
		Operator: req.Operator, Details: req.Details,
	}
	out, err := a.svc.ApplyAftersale(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *API) getAftersale(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.AftersaleBundle, error) {
		return a.svc.GetAftersale(r.Context(), id)
	}, http.StatusOK)
}

func (a *API) listAftersales(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.AftersaleFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20),
		Number: q.Get("number"), OrderID: queryInt64(r, "order_id"),
		CustomerID: queryInt64(r, "customer_id"), Status: q.Get("status"),
		Reason: q.Get("reason"), Plan: q.Get("plan"),
	}
	items, total, err := a.svc.ListAftersales(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}

type aftersalePlanReq struct {
	Plan     string `json:"plan"`
	Operator string `json:"operator"`
}
type aftersaleReasonReq struct {
	Reason   string `json:"reason"`
	Operator string `json:"operator"`
}
type aftersaleOperatorReq struct {
	Operator string `json:"operator"`
}
type aftersaleRefundReq struct {
	Amount   int64  `json:"amount"`
	Reason   string `json:"reason"`
	Operator string `json:"operator"`
}

func (a *API) acceptAftersale(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b aftersalePlanReq) (*model.AftersaleBundle, error) {
		if b.Plan == "" {
			return nil, errs.InvalidArgument("plan is required")
		}
		return a.svc.AcceptAftersale(r.Context(), id, b.Plan, b.Operator)
	}, http.StatusOK)
}

func (a *API) rejectAftersale(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b aftersaleReasonReq) (*model.AftersaleBundle, error) {
		return a.svc.RejectAftersale(r.Context(), id, b.Reason, b.Operator)
	}, http.StatusOK)
}

func (a *API) completeAftersale(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b aftersaleOperatorReq) (*model.AftersaleBundle, error) {
		return a.svc.CompleteAftersale(r.Context(), id, b.Operator)
	}, http.StatusOK)
}

func (a *API) refundAftersale(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b aftersaleRefundReq) (*model.AftersaleBundle, error) {
		return a.svc.RefundAftersale(r.Context(), id, b.Amount, b.Reason, b.Operator)
	}, http.StatusOK)
}

func (a *API) remakeAftersale(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b aftersaleOperatorReq) (*model.AftersaleBundle, error) {
		return a.svc.RemakeAftersale(r.Context(), id, b.Operator)
	}, http.StatusOK)
}

func (a *API) aftersaleRecords(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	bundle, err := a.svc.GetAftersale(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": bundle.Records})
}

func (a *API) statsAftersaleRate(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.StatsAftersaleRate(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) statsRefundAmount(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.StatsRefundAmount(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) statsProblemProducts(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsProblemProducts(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
