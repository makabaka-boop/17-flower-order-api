package api

import (
	"net/http"
	"strings"

	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

// handler_delivery.go wires the iteration-3 delivery module: courier & zone
// CRUD, the courier<->zone service mapping, the delivery-order lifecycle
// (dispatch / reassign / depart / deliver / fail), reads (detail, pagination,
// order delivery, tracks) and delivery statistics.

// ---------- request bodies ----------

type setCourierZonesReq struct {
	ZoneIDs []int64 `json:"zone_ids"`
}

// ---------- couriers ----------

func (a *API) createCourier(w http.ResponseWriter, r *http.Request) {
	handleCreate(a, w, r, a.svc.CreateCourier)
}
func (a *API) getCourier(w http.ResponseWriter, r *http.Request) {
	handleGet(a, w, r, a.svc.GetCourier)
}
func (a *API) archiveCourier(w http.ResponseWriter, r *http.Request) {
	handleArchive(a, w, r, a.svc.ArchiveCourier)
}
func (a *API) listCouriers(w http.ResponseWriter, r *http.Request) {
	handleList(a, w, r, a.svc.ListCouriers)
}
func (a *API) updateCourier(w http.ResponseWriter, r *http.Request) {
	handleUpdate(a, w, r, func(c *model.Courier, id int64) { c.ID = id }, a.svc.UpdateCourier)
}

// ---------- zones ----------

func (a *API) createZone(w http.ResponseWriter, r *http.Request) {
	handleCreate(a, w, r, a.svc.CreateZone)
}
func (a *API) getZone(w http.ResponseWriter, r *http.Request) {
	handleGet(a, w, r, a.svc.GetZone)
}
func (a *API) archiveZone(w http.ResponseWriter, r *http.Request) {
	handleArchive(a, w, r, a.svc.ArchiveZone)
}
func (a *API) listZones(w http.ResponseWriter, r *http.Request) {
	handleList(a, w, r, a.svc.ListZones)
}
func (a *API) updateZone(w http.ResponseWriter, r *http.Request) {
	handleUpdate(a, w, r, func(z *model.DeliveryZone, id int64) { z.ID = id }, a.svc.UpdateZone)
}

// ---------- courier<->zone mapping ----------

// setCourierZones replaces the set of zones a courier services.
func (a *API) setCourierZones(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	var b setCourierZonesReq
	if err := readJSON(r, &b); err != nil {
		a.writeError(w, r, err)
		return
	}
	if b.ZoneIDs == nil {
		b.ZoneIDs = []int64{}
	}
	zones, err := a.svc.SetCourierZones(r.Context(), id, b.ZoneIDs)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": zones})
}

func (a *API) courierZones(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	zones, err := a.svc.GetCourierZones(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": zones})
}

// ---------- delivery lifecycle ----------

// dispatchOrder creates the active delivery ticket for a delivery-ready order.
func (a *API) dispatchOrder(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.DispatchInput) (*model.DeliveryBundle, error) {
		return a.svc.DispatchOrder(r.Context(), id, in)
	}, http.StatusCreated)
}

func (a *API) reassignDelivery(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.ReassignInput) (*model.DeliveryBundle, error) {
		return a.svc.ReassignDelivery(r.Context(), id, in)
	}, http.StatusOK)
}

func (a *API) departDelivery(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.ActionInput) (*model.DeliveryBundle, error) {
		return a.svc.DepartDelivery(r.Context(), id, in.Operator)
	}, http.StatusOK)
}

func (a *API) deliverDelivery(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.DeliverInput) (*model.DeliveryBundle, error) {
		return a.svc.DeliverDelivery(r.Context(), id, in)
	}, http.StatusOK)
}

func (a *API) failDelivery(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.FailInput) (*model.DeliveryBundle, error) {
		return a.svc.FailDelivery(r.Context(), id, in)
	}, http.StatusOK)
}

// ---------- delivery reads ----------

func (a *API) getDelivery(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.DeliveryBundle, error) {
		return a.svc.GetDelivery(r.Context(), id)
	}, http.StatusOK)
}

// orderDelivery returns the latest delivery (active or historical) for an order.
func (a *API) orderDelivery(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.DeliveryBundle, error) {
		return a.svc.GetOrderDelivery(r.Context(), id)
	}, http.StatusOK)
}

func (a *API) deliveryTracks(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	tracks, err := a.svc.ListDeliveryTracks(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": tracks})
}

func (a *API) listDeliveries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.DeliveryFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20),
		OrderID: queryInt64(r, "order_id"), Courier: queryInt64(r, "courier_id"),
		Status: q.Get("status"), ZoneID: queryInt64(r, "zone_id"),
		Today:   queryBool(r, "today"),
		Overdue: queryBool(r, "overdue"),
	}
	items, total, err := a.svc.ListDeliveries(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}

// ---------- delivery stats ----------

func (a *API) statsTodayDeliveries(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsTodayDeliveries(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) statsOverdueDeliveries(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsOverdueDeliveries(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) statsCourierCompletions(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsCourierCompletions(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// queryBool parses a truthy query flag: "1"/"true"/"yes" (case-insensitive).
func queryBool(r *http.Request, key string) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get(key))) {
	case "1", "true", "yes":
		return true
	}
	return false
}
