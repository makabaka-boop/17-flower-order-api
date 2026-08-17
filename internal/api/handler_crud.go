package api

import (
	"context"
	"net/http"

	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// handler_crud.go implements the create/get/update/archive/list endpoints for
// the four soft-deletable resources via generic helpers.

func handleCreate[T any](a *API, w http.ResponseWriter, r *http.Request, fn func(context.Context, *T) (*T, error)) {
	var v T
	if err := readJSON(r, &v); err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := fn(r.Context(), &v)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func handleGet[T any](a *API, w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) (*T, error)) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := fn(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func handleUpdate[T any](a *API, w http.ResponseWriter, r *http.Request, setID func(*T, int64), fn func(context.Context, *T) (*T, error)) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	var v T
	if err := readJSON(r, &v); err != nil {
		a.writeError(w, r, err)
		return
	}
	setID(&v, id)
	out, err := fn(r.Context(), &v)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func handleArchive(a *API, w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) error) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if err := fn(r.Context(), id); err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "archived": true})
}

func handleList[T any](a *API, w http.ResponseWriter, r *http.Request, fn func(context.Context, store.PageFilter) ([]T, int, error)) {
	items, total, err := fn(r.Context(), pageFilter(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	page, size, _ := parsePagination(r)
	writeList(w, items, page, size, total)
}

// ---------- customers ----------

func (a *API) createCustomer(w http.ResponseWriter, r *http.Request) {
	handleCreate(a, w, r, a.svc.CreateCustomer)
}
func (a *API) getCustomer(w http.ResponseWriter, r *http.Request) {
	handleGet(a, w, r, a.svc.GetCustomer)
}
func (a *API) archiveCustomer(w http.ResponseWriter, r *http.Request) {
	handleArchive(a, w, r, a.svc.ArchiveCustomer)
}
func (a *API) listCustomers(w http.ResponseWriter, r *http.Request) {
	handleList(a, w, r, a.svc.ListCustomers)
}
func (a *API) updateCustomer(w http.ResponseWriter, r *http.Request) {
	handleUpdate(a, w, r, func(c *model.Customer, id int64) { c.ID = id }, a.svc.UpdateCustomer)
}

// ---------- flowers ----------

func (a *API) createFlower(w http.ResponseWriter, r *http.Request) {
	handleCreate(a, w, r, a.svc.CreateFlower)
}
func (a *API) getFlower(w http.ResponseWriter, r *http.Request) { handleGet(a, w, r, a.svc.GetFlower) }
func (a *API) archiveFlower(w http.ResponseWriter, r *http.Request) {
	handleArchive(a, w, r, a.svc.ArchiveFlower)
}
func (a *API) listFlowers(w http.ResponseWriter, r *http.Request) {
	handleList(a, w, r, a.svc.ListFlowers)
}
func (a *API) updateFlower(w http.ResponseWriter, r *http.Request) {
	handleUpdate(a, w, r, func(f *model.Flower, id int64) { f.ID = id }, a.svc.UpdateFlower)
}

// ---------- products ----------

func (a *API) createProduct(w http.ResponseWriter, r *http.Request) {
	handleCreate(a, w, r, a.svc.CreateProduct)
}
func (a *API) getProduct(w http.ResponseWriter, r *http.Request) {
	handleGet(a, w, r, a.svc.GetProduct)
}
func (a *API) archiveProduct(w http.ResponseWriter, r *http.Request) {
	handleArchive(a, w, r, a.svc.ArchiveProduct)
}
func (a *API) listProducts(w http.ResponseWriter, r *http.Request) {
	handleList(a, w, r, a.svc.ListProducts)
}
func (a *API) updateProduct(w http.ResponseWriter, r *http.Request) {
	handleUpdate(a, w, r, func(p *model.Product, id int64) { p.ID = id }, a.svc.UpdateProduct)
}

// ---------- florists ----------

func (a *API) createFlorist(w http.ResponseWriter, r *http.Request) {
	handleCreate(a, w, r, a.svc.CreateFlorist)
}
func (a *API) getFlorist(w http.ResponseWriter, r *http.Request) {
	handleGet(a, w, r, a.svc.GetFlorist)
}
func (a *API) archiveFlorist(w http.ResponseWriter, r *http.Request) {
	handleArchive(a, w, r, a.svc.ArchiveFlorist)
}
func (a *API) listFlorists(w http.ResponseWriter, r *http.Request) {
	handleList(a, w, r, a.svc.ListFlorists)
}
func (a *API) updateFlorist(w http.ResponseWriter, r *http.Request) {
	handleUpdate(a, w, r, func(f *model.Florist, id int64) { f.ID = id }, a.svc.UpdateFlorist)
}
