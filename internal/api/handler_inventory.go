package api

import (
	"net/http"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// handler_inventory.go wires the flower-material inventory endpoints:
// batch stock-in, product recipe, stock queries, scrap, ledger and the
// low-stock / near-expiry / makable statistics.

type batchReq struct {
	FlowerID   int64  `json:"flower_id"`
	Quantity   int    `json:"quantity"`
	UnitCost   int64  `json:"unit_cost"`
	ExpiryDate string `json:"expiry_date"`
	Note       string `json:"note"`
}

type recipeReq struct {
	Items []model.RecipeItem `json:"items"`
}

type scrapReq struct {
	BatchID  int64  `json:"batch_id"`
	Quantity int    `json:"quantity"`
	Reason   string `json:"reason"`
	Operator string `json:"operator"`
}

func parseExpiry(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, errs.InvalidArgument("invalid expiry_date, use YYYY-MM-DD")
	}
	return t, nil
}

// ---------- purchase batches (stock-in) ----------

func (a *API) createPurchaseBatch(w http.ResponseWriter, r *http.Request) {
	var req batchReq
	if err := readJSON(r, &req); err != nil {
		a.writeError(w, r, err)
		return
	}
	exp, err := parseExpiry(req.ExpiryDate)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	b := &model.PurchaseBatch{
		FlowerID: req.FlowerID, Quantity: req.Quantity, UnitCost: req.UnitCost,
		ExpiryDate: exp, Note: req.Note,
	}
	out, err := a.svc.CreatePurchaseBatch(r.Context(), b)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *API) getPurchaseBatch(w http.ResponseWriter, r *http.Request) {
	handleGet(a, w, r, a.svc.GetPurchaseBatch)
}

func (a *API) listPurchaseBatches(w http.ResponseWriter, r *http.Request) {
	f := store.BatchFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20),
		FlowerID: queryInt64(r, "flower_id"), Expired: r.URL.Query().Get("expired"),
		Search: r.URL.Query().Get("search"),
	}
	items, total, err := a.svc.ListPurchaseBatches(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}

// ---------- product recipe ----------

func (a *API) setProductRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	var req recipeReq
	if err := readJSON(r, &req); err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := a.svc.SetProductRecipe(r.Context(), id, req.Items)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"product_id": id, "items": out})
}

func (a *API) getProductRecipe(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	items, err := a.svc.GetProductRecipe(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"product_id": id, "items": items})
}

// ---------- stock queries ----------

func (a *API) listFlowerStock(w http.ResponseWriter, r *http.Request) {
	threshold := queryInt(r, "threshold", 10)
	items, err := a.svc.ListFlowerStock(r.Context(), threshold)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) getFlowerStock(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := a.svc.GetFlowerStock(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) listLowStock(w http.ResponseWriter, r *http.Request) {
	threshold := queryInt(r, "threshold", 10)
	items, err := a.svc.ListLowStock(r.Context(), threshold)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) listNearExpiry(w http.ResponseWriter, r *http.Request) {
	days := queryInt(r, "days", 3)
	items, err := a.svc.ListNearExpiry(r.Context(), days)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (a *API) productMakable(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := a.svc.ProductMakable(r.Context(), id)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- scrap ----------

func (a *API) createScrap(w http.ResponseWriter, r *http.Request) {
	var req scrapReq
	if err := readJSON(r, &req); err != nil {
		a.writeError(w, r, err)
		return
	}
	sc := &model.Scrap{BatchID: req.BatchID, Quantity: req.Quantity, Reason: req.Reason, Operator: req.Operator}
	out, err := a.svc.CreateScrap(r.Context(), sc)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *API) listScraps(w http.ResponseWriter, r *http.Request) {
	f := store.ScrapFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20),
		FlowerID: queryInt64(r, "flower_id"), BatchID: queryInt64(r, "batch_id"),
	}
	items, total, err := a.svc.ListScraps(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}

// ---------- ledger ----------

func (a *API) listLedger(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.LedgerFilter{
		Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20),
		FlowerID: queryInt64(r, "flower_id"), BatchID: queryInt64(r, "batch_id"),
		Type: q.Get("type"), RefType: q.Get("ref_type"), RefID: queryInt64(r, "ref_id"),
	}
	items, total, err := a.svc.ListLedger(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
