package api

import (
	"net/http"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

type confirmReq struct {
	Operator string `json:"operator"`
}
type cancelReq struct {
	Reason   string `json:"reason"`
	Operator string `json:"operator"`
}
type payReq struct {
	Amount   int64  `json:"amount"`
	Operator string `json:"operator"`
}
type assignReq struct {
	FloristID int64  `json:"florist_id"`
	Operator  string `json:"operator"`
}
type advanceReq struct {
	ToStatus string `json:"to_status"`
	Operator string `json:"operator"`
}
type updateOrderReq struct {
	Version    int                         `json:"version"`
	FloristID  *int64                      `json:"florist_id"`
	DeliveryAt time.Time                   `json:"delivery_at"`
	Note       string                      `json:"note"`
	Details    *[]service.OrderDetailInput `json:"details"`
}

// noBody parses the path id, calls fn and writes the result at status.
func noBody[T any](a *API, w http.ResponseWriter, r *http.Request, fn func(int64) (*T, error), status int) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := fn(id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, status, out)
}

// idBody parses the path id, decodes a body, calls fn and writes the result.
func idBody[B any, T any](a *API, w http.ResponseWriter, r *http.Request, fn func(int64, B) (*T, error), status int) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	var b B
	if err := readJSON(r, &b); err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := fn(id, b)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, status, out)
}

func (a *API) createOrder(w http.ResponseWriter, r *http.Request) {
	var in service.CreateOrderInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := a.svc.CreateOrder(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.OrderBundle, error) { return a.svc.GetOrder(r.Context(), id) }, http.StatusOK)
}

func (a *API) listOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, err := queryTime(r, "delivery_from")
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	to, err := queryTime(r, "delivery_to")
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	f := store.OrderFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20),
		Number: q.Get("number"), CustomerID: queryInt64(r, "customer_id"),
		FloristID: queryInt64(r, "florist_id"), DeliveryFrom: from, DeliveryTo: to,
		ProcessStatus: q.Get("process_status"), PaymentStatus: q.Get("payment_status"),
	}
	items, total, err := a.svc.ListOrders(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}

func (a *API) updateOrder(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, req updateOrderReq) (*model.OrderBundle, error) {
		in := service.UpdateOrderInput{FloristID: req.FloristID, DeliveryAt: req.DeliveryAt, Note: req.Note, Details: req.Details}
		return a.svc.UpdateOrder(r.Context(), id, req.Version, in)
	}, http.StatusOK)
}

func (a *API) confirmOrder(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b confirmReq) (*model.OrderBundle, error) {
		return a.svc.ConfirmOrder(r.Context(), id, b.Operator)
	}, http.StatusOK)
}

func (a *API) cancelOrder(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b cancelReq) (*model.OrderBundle, error) {
		return a.svc.CancelOrder(r.Context(), id, b.Reason, b.Operator)
	}, http.StatusOK)
}

func (a *API) payOrder(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b payReq) (*model.Order, error) {
		return a.svc.PayOrder(r.Context(), id, b.Amount, b.Operator)
	}, http.StatusOK)
}

func (a *API) orderTasks(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.ListTasks(r.Context(), store.TaskFilter{OrderID: id, Page: 1, PageSize: 200})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) listTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.TaskFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 50),
		OrderID: queryInt64(r, "order_id"), FloristID: queryInt64(r, "florist_id"), Status: q.Get("status"),
	}
	items, err := a.svc.ListTasks(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) getTask(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.ProductionTask, error) { return a.svc.GetTask(r.Context(), id) }, http.StatusOK)
}

func (a *API) assignTask(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b assignReq) (*model.ProductionTask, error) {
		return a.svc.AssignTask(r.Context(), id, b.FloristID, b.Operator)
	}, http.StatusOK)
}

func (a *API) advanceTask(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b advanceReq) (*model.ProductionTask, error) {
		if b.ToStatus == "" {
			return nil, errs.InvalidArgument("to_status is required")
		}
		return a.svc.AdvanceTask(r.Context(), id, b.ToStatus, b.Operator)
	}, http.StatusOK)
}

func (a *API) statsTodayMaking(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsTodayMaking(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) statsUpcomingDelivery(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsUpcomingDelivery(r.Context(), queryInt(r, "limit", 20))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) statsOutstanding(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.StatsOutstanding(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) statsHotProducts(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsHotProducts(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
