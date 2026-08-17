package api

import (
	"net/http"

	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

type auditReviewReq struct {
	Version  int    `json:"version"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Operator string `json:"operator"`
}
type hideReviewReq struct {
	Version  int    `json:"version"`
	Reason   string `json:"reason"`
	Operator string `json:"operator"`
}
type replyReviewReq struct {
	Content  string `json:"content"`
	Operator string `json:"operator"`
}

func (a *API) submitReview(w http.ResponseWriter, r *http.Request) {
	var in service.ReviewInput
	if err := readJSON(r, &in); err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.svc.SubmitReview(r.Context(), in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}
func (a *API) getReview(w http.ResponseWriter, r *http.Request) {
	noBody(a, w, r, func(id int64) (*model.ReviewBundle, error) { return a.svc.GetReview(r.Context(), id) }, http.StatusOK)
}
func (a *API) updateReview(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in service.ReviewUpdateInput) (*model.ReviewBundle, error) {
		return a.svc.UpdateReview(r.Context(), id, in)
	}, http.StatusOK)
}
func (a *API) listReviews(w http.ResponseWriter, r *http.Request) {
	f := store.ReviewFilter{Page: queryInt(r, "page", 1), PageSize: queryInt(r, "page_size", 20), OrderID: queryInt64(r, "order_id"), CustomerID: queryInt64(r, "customer_id"), ProductID: queryInt64(r, "product_id"), Status: r.URL.Query().Get("status"), MinScore: queryInt(r, "min_score", 0), MaxScore: queryInt(r, "max_score", 0)}
	items, total, err := a.svc.ListReviews(r.Context(), f)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeList(w, items, f.Page, f.PageSize, total)
}
func (a *API) auditReview(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in auditReviewReq) (*model.ReviewBundle, error) {
		return a.svc.AuditReview(r.Context(), id, in.Version, in.Status, in.Reason, in.Operator)
	}, http.StatusOK)
}
func (a *API) hideReview(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in hideReviewReq) (*model.ReviewBundle, error) {
		return a.svc.HideReview(r.Context(), id, in.Version, in.Reason, in.Operator)
	}, http.StatusOK)
}
func (a *API) replyReview(w http.ResponseWriter, r *http.Request) {
	idBody(a, w, r, func(id int64, in replyReviewReq) (*model.ReviewReply, error) {
		return a.svc.ReplyReview(r.Context(), id, in.Content, in.Operator)
	}, http.StatusCreated)
}
func (a *API) statsProductRatings(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsProductRatings(r.Context(), queryInt64(r, "product_id"), queryInt(r, "limit", 20))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) statsRatingDistribution(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsRatingDistribution(r.Context(), queryInt64(r, "product_id"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) statsReviewTags(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.StatsReviewTags(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) statsPendingFeedback(w http.ResponseWriter, r *http.Request) {
	v, err := a.svc.StatsPendingFeedback(r.Context())
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
