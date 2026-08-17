// Package api exposes the flower-shop service over HTTP. It wires the service
// layer to a Go 1.22 ServeMux, applies cross-cutting middleware (CORS, panic
// recovery, request IDs, structured access logging), and renders a single,
// consistent JSON error envelope.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/service"
	"flower-order-api/internal/store"
)

type Pinger interface {
	PingContext(ctx context.Context) error
}

type API struct {
	svc    *service.Service
	log    *slog.Logger
	pinger Pinger
}

func New(svc *service.Service, log *slog.Logger, pinger Pinger) *API {
	if log == nil {
		log = slog.Default()
	}
	return &API{svc: svc, log: log, pinger: pinger}
}

type ctxKey struct{}

func (a *API) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)

	a.mountCRUD(mux, "customers", a.createCustomer, a.getCustomer, a.updateCustomer, a.archiveCustomer, a.listCustomers)
	a.mountCRUD(mux, "flowers", a.createFlower, a.getFlower, a.updateFlower, a.archiveFlower, a.listFlowers)
	a.mountCRUD(mux, "products", a.createProduct, a.getProduct, a.updateProduct, a.archiveProduct, a.listProducts)
	a.mountCRUD(mux, "florists", a.createFlorist, a.getFlorist, a.updateFlorist, a.archiveFlorist, a.listFlorists)

	mux.HandleFunc("POST /api/orders", a.createOrder)
	mux.HandleFunc("GET /api/orders", a.listOrders)
	mux.HandleFunc("GET /api/orders/{id}", a.getOrder)
	mux.HandleFunc("PUT /api/orders/{id}", a.updateOrder)
	mux.HandleFunc("POST /api/orders/{id}/confirm", a.confirmOrder)
	mux.HandleFunc("POST /api/orders/{id}/cancel", a.cancelOrder)
	mux.HandleFunc("POST /api/orders/{id}/payment", a.payOrder)
	mux.HandleFunc("POST /api/orders/{id}/payment-failed", a.paymentFailed)
	mux.HandleFunc("POST /api/orders/{id}/redeem-coupon", a.redeemCoupon)
	mux.HandleFunc("GET /api/orders/{id}/tasks", a.orderTasks)

	mux.HandleFunc("GET /api/tasks", a.listTasks)
	mux.HandleFunc("GET /api/tasks/{id}", a.getTask)
	mux.HandleFunc("POST /api/tasks/{id}/assign", a.assignTask)
	mux.HandleFunc("POST /api/tasks/{id}/advance", a.advanceTask)

	mux.HandleFunc("GET /api/stats/today-making", a.statsTodayMaking)
	mux.HandleFunc("GET /api/stats/upcoming-delivery", a.statsUpcomingDelivery)
	mux.HandleFunc("GET /api/stats/outstanding", a.statsOutstanding)
	mux.HandleFunc("GET /api/stats/hot-products", a.statsHotProducts)
	mux.HandleFunc("GET /api/stats/promotions", a.statsPromotions)
	mux.HandleFunc("GET /api/stats/promotion-products", a.statsPromotionProducts)

	mux.HandleFunc("POST /api/promotions", a.createPromotion)
	mux.HandleFunc("GET /api/promotions", a.listPromotions)
	mux.HandleFunc("GET /api/promotions/{id}", a.getPromotion)
	mux.HandleFunc("PUT /api/promotions/{id}", a.updatePromotion)
	mux.HandleFunc("DELETE /api/promotions/{id}", a.archivePromotion)
	mux.HandleFunc("POST /api/promotions/{id}/products", a.setPromotionProducts)
	mux.HandleFunc("POST /api/coupon-templates", a.createCouponTemplate)
	mux.HandleFunc("GET /api/coupon-templates", a.listCouponTemplates)
	mux.HandleFunc("GET /api/coupon-templates/{id}", a.getCouponTemplate)
	mux.HandleFunc("PUT /api/coupon-templates/{id}", a.updateCouponTemplate)
	mux.HandleFunc("DELETE /api/coupon-templates/{id}", a.archiveCouponTemplate)
	mux.HandleFunc("POST /api/coupon-templates/{id}/issue", a.issueCoupon)
	mux.HandleFunc("POST /api/coupon-templates/{id}/claim", a.claimCoupon)
	mux.HandleFunc("GET /api/coupons", a.listCoupons)
	mux.HandleFunc("POST /api/coupons/{id}/revoke", a.revokeCoupon)
	mux.HandleFunc("GET /api/coupon-usage", a.listCouponUsage)

	return a.middleware(mux)
}

func (a *API) mountCRUD(mux *http.ServeMux, name string, create, get, update, archive, list http.HandlerFunc) {
	base := "/api/" + name
	mux.HandleFunc("POST "+base, create)
	mux.HandleFunc("GET "+base, list)
	mux.HandleFunc("GET "+base+"/{id}", get)
	mux.HandleFunc("PUT "+base+"/{id}", update)
	mux.HandleFunc("DELETE "+base+"/{id}", archive)
}

func (a *API) middleware(h http.Handler) http.Handler {
	return cors(recoverer(a.log, requestID(logging(a.log, h))))
}

func cors(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Request-ID")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func recoverer(log *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("panic recovered", "err", rec, "path", r.URL.Path)
				writeJSON(w, http.StatusInternalServerError, errorBody(errs.Internal("internal server error")))
			}
		}()
		h.ServeHTTP(w, r)
	})
}

func requestID(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), ctxKey{}, id)
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func logging(log *slog.Logger, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		log.Info("http request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration", time.Since(start).String(), "bytes", r.ContentLength)
	})
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func errorBody(e *errs.Error) map[string]any {
	return map[string]any{"error": map[string]any{"code": e.Code, "message": e.Message}}
}

func (a *API) writeError(w http.ResponseWriter, r *http.Request, err error) {
	e := errs.As(err)
	if e == nil {
		a.log.Error("internal error", "err", err, "path", r.URL.Path, "method", r.Method)
		e = errs.Internal("internal server error")
	} else if e.Status >= 500 {
		a.log.Error("server error", "err", err, "path", r.URL.Path)
	}
	writeJSON(w, e.Status, errorBody(e))
}

func readJSON(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return errs.InvalidArgument("invalid JSON body: " + err.Error())
	}
	return nil
}

func parseID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errs.InvalidArgument("invalid id")
	}
	return id, nil
}

func queryInt(r *http.Request, key string, def int) int {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func queryInt64(r *http.Request, key string) int64 {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func queryTime(r *http.Request, key string) (time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, errs.InvalidArgument("invalid time for " + key + ", use RFC3339")
	}
	return t, nil
}

func parsePagination(r *http.Request) (page, pageSize int, search string) {
	return queryInt(r, "page", 1), queryInt(r, "page_size", 20), r.URL.Query().Get("search")
}

func writeList[T any](w http.ResponseWriter, items []T, page, pageSize, total int) {
	writeJSON(w, http.StatusOK, model.ListResult[T]{
		Items: items,
		Page:  model.Page{Page: page, PageSize: pageSize, Total: total},
	})
}

func pageFilter(r *http.Request) store.PageFilter {
	p, s, search := parsePagination(r)
	return store.PageFilter{Page: p, PageSize: s, Search: search}
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if a.pinger != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.pinger.PingContext(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, errorBody(errs.Internal("database unavailable")))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
