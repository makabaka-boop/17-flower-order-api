//go:build integration

package service

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// This file runs only with -tags=integration and requires a live PostgreSQL at
// DATABASE_URL. It reproduces the concurrent-remake race end-to-end through the
// real Service and Store.

// remakeBarrierStore wraps a Store and synchronizes the pre-remake
// GetAftersaleRecords read (the "check" half of the check-then-act race) so
// that every concurrent RemakeAftersale caller observes "no remake record yet"
// before any of them proceeds to insert tasks + a remake record (the "act"
// half). The first n callers (one per goroutine) wait at the gate; the nth
// opens it. Later calls (the final GetAftersale read inside RemakeAftersale)
// fall above n and skip the gate, so they never block. This makes the race
// window deterministic instead of timing-dependent.
type remakeBarrierStore struct {
	store.Store
	n    int32
	seen int32         // atomic count of GetAftersaleRecords calls
	gate chan struct{} // closed once all n pre-remake reads have arrived
	flag atomic.Bool
}

func newRemakeBarrierStore(s store.Store, n int32) *remakeBarrierStore {
	return &remakeBarrierStore{Store: s, n: n, gate: make(chan struct{})}
}

func (b *remakeBarrierStore) GetAftersaleRecords(ctx context.Context, id int64) ([]model.AftersaleRecord, error) {
	c := atomic.AddInt32(&b.seen, 1)
	if c <= b.n {
		if c == b.n && b.flag.CompareAndSwap(false, true) {
			close(b.gate)
		}
		<-b.gate
	}
	return b.Store.GetAftersaleRecords(ctx, id)
}

// seedRemakeOrder creates a confirmed, paid order with one detail and returns
// the order and its detail.
func seedRemakeOrder(t *testing.T, ctx context.Context, s store.Store) (*model.Order, model.OrderDetail) {
	t.Helper()
	cust := &model.Customer{Name: "Remake Tester", Phone: "13800138000"}
	if err := s.CreateCustomer(ctx, cust); err != nil {
		t.Fatalf("create customer: %v", err)
	}
	fl := &model.Flower{Name: "Carnation"}
	if err := s.CreateFlower(ctx, fl); err != nil {
		t.Fatalf("create flower: %v", err)
	}
	p := &model.Product{Name: "Carnation Bouquet", FlowerID: fl.ID, Price: 3000, Status: model.ProductOnSale}
	if err := s.CreateProduct(ctx, p); err != nil {
		t.Fatalf("create product: %v", err)
	}
	now := time.Now()
	num, err := s.NextOrderNumber(ctx, now)
	if err != nil {
		t.Fatalf("next order number: %v", err)
	}
	o := &model.Order{
		Number: num, CustomerID: cust.ID, DeliveryAt: now.Add(48 * time.Hour),
		ProcessStatus: model.OrderConfirmed, PaymentStatus: model.PayPaid,
		TotalAmount: 3000, PaidAmount: 3000,
	}
	od := []model.OrderDetail{{ProductID: p.ID, ProductName: p.Name, FlowerName: fl.Name, UnitPrice: p.Price, Quantity: 2, Subtotal: 6000}}
	if err := s.CreateOrder(ctx, o, od, &model.StatusRecord{Action: model.ActionConfirm, CreatedAt: now}); err != nil {
		t.Fatalf("create order: %v", err)
	}
	if _, err := s.AddPayment(ctx, o.ID, 3000, now); err != nil {
		// payment may already be reflected; ignore
	}
	created, err := s.GetOrderDetails(ctx, o.ID)
	if err != nil || len(created) != 1 {
		t.Fatalf("get order details: %v len=%d", err, len(created))
	}
	return o, created[0]
}

// seedRemakeAftersale opens a pending_review aftersale with one detail against
// the order and accepts it into processing with plan=remake.
func seedRemakeAftersale(t *testing.T, ctx context.Context, s store.Store, o *model.Order, od model.OrderDetail) int64 {
	t.Helper()
	now := time.Now()
	num, err := s.NextAftersaleNumber(ctx, now)
	if err != nil {
		t.Fatalf("next aftersale number: %v", err)
	}
	a := &model.Aftersale{
		Number: num, OrderID: o.ID, CustomerID: o.CustomerID, Status: model.AftersalePendingReview,
		Reason: model.AftersaleReasonDamaged, Description: "损坏补制", Operator: "tester",
	}
	ad := []model.AftersaleDetail{{
		OrderDetailID: od.ID, ProductID: od.ProductID, ProductName: od.ProductName,
		FlowerName: od.FlowerName, UnitPrice: od.UnitPrice, Quantity: 1,
	}}
	rec := &model.AftersaleRecord{Action: model.AftersaleActionApply, ToStatus: model.AftersalePendingReview, Operator: "tester", CreatedAt: now}
	if err := s.CreateAftersale(ctx, a, ad, rec); err != nil {
		t.Fatalf("create aftersale: %v", err)
	}
	if err := s.UpdateAftersaleStatus(ctx, a.ID, model.AftersalePendingReview, model.AftersaleProcessing, model.AftersalePlanRemake, now); err != nil {
		t.Fatalf("accept remake: %v", err)
	}
	return a.ID
}

// TestRemakeAftersaleConcurrent races N concurrent RemakeAftersale calls against
// the same plan=remake aftersale. At most one may create tasks + a remake
// record; the rest must fail with CONFLICT.
func TestRemakeAftersaleConcurrent(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres:postgres@127.0.0.1:5499/flower_shop?sslmode=disable"
	}
	db, err := store.Open(dsn, 20)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	s := store.New(db)

	o, od := seedRemakeOrder(t, ctx, s)
	aID := seedRemakeAftersale(t, ctx, s, o, od)

	const n int32 = 8
	barrier := newRemakeBarrierStore(s, n)
	svc := New(barrier, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))

	start := make(chan struct{})
	var wg sync.WaitGroup
	var successes, conflicts, others int32
	wg.Add(int(n))
	for i := int32(0); i < n; i++ {
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.RemakeAftersale(ctx, aID, "concurrent-test")
			switch {
			case err == nil:
				atomic.AddInt32(&successes, 1)
			case errsCode(err) == "CONFLICT":
				atomic.AddInt32(&conflicts, 1)
			default:
				atomic.AddInt32(&others, 1)
				t.Logf("non-conflict remake error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	// Inspect the persisted state after the dust settles.
	records, err := s.GetAftersaleRecords(ctx, aID)
	if err != nil {
		t.Fatalf("get records: %v", err)
	}
	remakeRecords := 0
	for _, r := range records {
		if r.Action == model.AftersaleActionRemake {
			remakeRecords++
		}
	}
	tasks, err := s.GetOrderTasks(ctx, o.ID)
	if err != nil {
		t.Fatalf("get tasks: %v", err)
	}
	t.Logf("concurrent remake: successes=%d conflicts=%d others=%d remake_records=%d tasks=%d",
		successes, conflicts, others, remakeRecords, len(tasks))

	if successes != 1 {
		t.Errorf("expected exactly 1 successful remake, got %d (conflicts=%d others=%d)", successes, conflicts, others)
	}
	if remakeRecords != 1 {
		t.Errorf("expected exactly 1 remake record, got %d", remakeRecords)
	}
	if len(tasks) != 1 {
		t.Errorf("expected exactly 1 remake production task, got %d", len(tasks))
	}
}

func errsCode(err error) string {
	if e := errs.As(err); e != nil {
		return string(e.Code)
	}
	return ""
}
