package api

import (
	"net/http"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

type versionReq struct {
	Version int `json:"version"`
}
type productIDsReq struct {
	ProductIDs []int64 `json:"product_ids"`
}
type couponCustomerReq struct {
	CustomerID int64 `json:"customer_id"`
}

func (a *API) createPromotion(w http.ResponseWriter, r *http.Request) {
	var in service.PromotionInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	p, err := a.svc.CreatePromotion(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}
func (a *API) listPromotions(w http.ResponseWriter, r *http.Request) {
	f := store.PromotionFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), Enabled: r.URL.Query().Get("enabled"), Type: r.URL.Query().Get("type")}
	items, total, err := a.svc.ListPromotions(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) getPromotion(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.Promotion, error) { return a.svc.GetPromotion(r.Context(), id) }, http.StatusOK)
}
func (a *API) updatePromotion(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.PromotionUpdateInput) (*model.Promotion, error) {
		return a.svc.UpdatePromotion(r.Context(), id, in)
	}, http.StatusOK)
}
func (a *API) archivePromotion(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in versionReq) (*struct{}, error) {
		return &struct{}{}, a.svc.ArchivePromotion(r.Context(), id, int64(in.Version))
	}, http.StatusNoContent)
}
func (a *API) setPromotionProducts(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in productIDsReq) (*model.Promotion, error) {
		return a.svc.SetPromotionProducts(r.Context(), id, in.ProductIDs)
	}, http.StatusOK)
}

func (a *API) createCouponTemplate(w http.ResponseWriter, r *http.Request) {
	var in service.CouponTemplateInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	t, err := a.svc.CreateCouponTemplate(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}
func (a *API) listCouponTemplates(w http.ResponseWriter, r *http.Request) {
	f := store.PromotionFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), Enabled: r.URL.Query().Get("enabled")}
	items, total, err := a.svc.ListCouponTemplates(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) getCouponTemplate(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.CouponTemplate, error) { return a.svc.GetCouponTemplate(r.Context(), id) }, http.StatusOK)
}
func (a *API) updateCouponTemplate(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.CouponTemplateUpdateInput) (*model.CouponTemplate, error) {
		return a.svc.UpdateCouponTemplate(r.Context(), id, in)
	}, http.StatusOK)
}
func (a *API) archiveCouponTemplate(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in versionReq) (*struct{}, error) {
		return &struct{}{}, a.svc.ArchiveCouponTemplate(r.Context(), id, int64(in.Version))
	}, http.StatusNoContent)
}
func (a *API) issueCoupon(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in couponCustomerReq) (*model.UserCoupon, error) {
		if in.CustomerID <= 0 {
			return nil, errs.InvalidArgument("customer_id is required")
		}
		return a.svc.IssueCoupon(r.Context(), id, in.CustomerID)
	}, http.StatusCreated)
}
func (a *API) claimCoupon(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in couponCustomerReq) (*model.UserCoupon, error) {
		if in.CustomerID <= 0 {
			return nil, errs.InvalidArgument("customer_id is required")
		}
		return a.svc.ClaimCoupon(r.Context(), id, in.CustomerID)
	}, http.StatusCreated)
}
func (a *API) listCoupons(w http.ResponseWriter, r *http.Request) {
	f := store.CouponFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), CustomerID: queryInt64(r, "customer_id"), TemplateID: queryInt64(r, "template_id"), Status: r.URL.Query().Get("status")}
	items, total, err := a.svc.ListCoupons(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) revokeCoupon(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if err := a.svc.RevokeCoupon(r.Context(), id); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) listCouponUsage(w http.ResponseWriter, r *http.Request) {
	f := store.CouponFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), CustomerID: queryInt64(r, "customer_id")}
	items, total, err := a.svc.ListCouponUsage(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}

func (a *API) paymentFailed(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, b struct {
		Operator string `json:"operator"`
	}) (*model.Order, error) { return a.svc.PaymentFailed(r.Context(), id, b.Operator) }, http.StatusOK)
}
func (a *API) redeemCoupon(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.OrderDiscount, error) { return a.svc.RedeemCoupon(r.Context(), id) }, http.StatusOK)
}
func (a *API) statsPromotions(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsPromotions(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) statsPromotionProducts(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsPromotionProducts(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
