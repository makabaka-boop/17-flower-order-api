//go:build integration

package store

import (
	"context"
	"os"
	"testing"
	"time"

	"flower-order-api/internal/model"
)

// This file runs only with -tags=integration and requires a live PostgreSQL at
// DATABASE_URL. It exercises the after-sales Store SQL end-to-end to catch
// schema/query drift that pure-function tests cannot.

func seedAftersalesData(t *testing.T, ctx context.Context, s Store) (*model.Order, []model.OrderDetail) {
	t.Helper()
	cust := &model.Customer{Name: "Aftersale Tester", Phone: "13800138000"}
	if err := s.CreateCustomer(ctx, cust); err != nil {
		t.Fatalf("create customer: %v", err)
	}
	fl := &model.Flower{Name: "Tulip"}
	if err := s.CreateFlower(ctx, fl); err != nil {
		t.Fatalf("create flower: %v", err)
	}
	p := &model.Product{Name: "Tulip Bouquet", FlowerID: fl.ID, Price: 3000, Status: model.ProductOnSale}
	if err := s.CreateProduct(ctx, p); err != nil {
		t.Fatalf("create product: %v", err)
	}
	now := time.Now()
	num, err := s.NextOrderNumber(ctx, now)
	if err != nil {
		t.Fatalf("next order number: %v", err)
	}
	o := &model.Order{Number: num, CustomerID: cust.ID, DeliveryAt: now.Add(48 * time.Hour), ProcessStatus: model.OrderConfirmed, PaymentStatus: model.PayPaid, TotalAmount: 3000, PaidAmount: 3000}
	od := []model.OrderDetail{{ProductID: p.ID, ProductName: p.Name, FlowerName: fl.Name, UnitPrice: p.Price, Quantity: 2, Subtotal: 6000}}
	if err := s.CreateOrder(ctx, o, od, &model.StatusRecord{Action: model.ActionConfirm, CreatedAt: now}); err != nil {
		t.Fatalf("create order: %v", err)
	}
	// mark confirmed with paid amount
	if _, err := s.AddPayment(ctx, o.ID, 3000, now); err != nil {
		// payment may already be reflected; ignore
	}
	return o, od
}

func TestAftersalesIntegration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres:postgres@127.0.0.1:5499/flower_shop?sslmode=disable"
	}
	db, err := Open(dsn, 5)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	s := New(db)

	o, od := seedAftersalesData(t, ctx, s)

	// Apply aftersale.
	num, err := s.NextAftersaleNumber(ctx, time.Now())
	if err != nil {
		t.Fatalf("next aftersale number: %v", err)
	}
	a := &model.Aftersale{Number: num, OrderID: o.ID, CustomerID: o.CustomerID, Status: model.AftersalePendingReview, Reason: model.AftersaleReasonShort, Description: "少花两支", Operator: "tester"}
	ad := []model.AftersaleDetail{{OrderDetailID: od[0].ID, ProductID: od[0].ProductID, ProductName: od[0].ProductName, FlowerName: od[0].FlowerName, UnitPrice: od[0].UnitPrice, Quantity: 1}}
	rec := &model.AftersaleRecord{Action: model.AftersaleActionApply, ToStatus: model.AftersalePendingReview, Operator: "tester", CreatedAt: time.Now()}
	if err := s.CreateAftersale(ctx, a, ad, rec); err != nil {
		t.Fatalf("CreateAftersale: %v", err)
	}

	// Second active aftersale for the same order must be rejected by the partial unique index.
	a2 := *a
	a2.ID = 0
	a2.Number = num + "X"
	err = s.CreateAftersale(ctx, &a2, nil, &model.AftersaleRecord{Action: model.AftersaleActionApply, ToStatus: model.AftersalePendingReview, Operator: "tester", CreatedAt: time.Now()})
	if err == nil {
		t.Fatal("expected duplicate active aftersale to fail, got nil")
	} else {
		t.Logf("duplicate active blocked as expected: %v", err)
	}

	// Accept with partial_refund plan.
	if err := s.UpdateAftersaleStatus(ctx, a.ID, model.AftersalePendingReview, model.AftersaleProcessing, model.AftersalePlanPartialRefund, time.Now()); err != nil {
		t.Fatalf("accept: %v", err)
	}

	// Refund within cap.
	if err := s.AddAftersaleRefund(ctx, a.ID, o.ID, 2000, "partial refund", time.Now()); err != nil {
		t.Fatalf("refund 2000 (want ok): %v", err)
	}
	// Refund over cap must fail (3000 paid, 2000 already refunded).
	if err := s.AddAftersaleRefund(ctx, a.ID, o.ID, 2000, "over cap", time.Now()); err == nil {
		t.Fatal("expected over-cap refund to fail, got nil")
	} else {
		t.Logf("over-cap refund blocked as expected: %v", err)
	}

	// Invalid transition: completed -> processing must fail.
	if err := s.UpdateAftersaleStatus(ctx, a.ID, model.AftersaleCompleted, model.AftersaleProcessing, "", time.Now()); err == nil {
		t.Fatal("expected invalid transition to fail")
	}

	// Stats queries must not error.
	if r, err := s.StatsAftersaleRate(ctx); err != nil {
		t.Fatalf("aftersale rate stat: %v", err)
	} else {
		t.Logf("aftersale rate: eligible=%d orders=%d count=%d rate=%.3f", r.EligibleOrders, r.AftersaleOrders, r.AftersaleCount, r.Rate)
	}
	if r, err := s.StatsRefundAmount(ctx); err != nil {
		t.Fatalf("refund stat: %v", err)
	} else {
		t.Logf("refund stat: total=%d count=%d", r.TotalRefund, r.RefundCount)
	}
	if pp, err := s.StatsProblemProducts(ctx, 10); err != nil {
		t.Fatalf("problem products stat: %v", err)
	} else {
		for _, p := range pp {
			t.Logf("problem product: %s qty=%d count=%d", p.ProductName, p.AftersaleQuantity, p.AftersaleCount)
		}
	}

	// Remake path: use a separate plan=remake aftersale.
	// First complete/refund is done; open a fresh aftersale on a new order for remake.
	o2, od2 := seedAftersalesData(t, ctx, s)
	num2, _ := s.NextAftersaleNumber(ctx, time.Now())
	a3 := &model.Aftersale{Number: num2, OrderID: o2.ID, CustomerID: o2.CustomerID, Status: model.AftersalePendingReview, Reason: model.AftersaleReasonDamaged, Description: "损坏补制", Operator: "tester"}
	ad3 := []model.AftersaleDetail{{OrderDetailID: od2[0].ID, ProductID: od2[0].ProductID, ProductName: od2[0].ProductName, FlowerName: od2[0].FlowerName, UnitPrice: od2[0].UnitPrice, Quantity: 1}}
	if err := s.CreateAftersale(ctx, a3, ad3, &model.AftersaleRecord{Action: model.AftersaleActionApply, ToStatus: model.AftersalePendingReview, Operator: "tester", CreatedAt: time.Now()}); err != nil {
		t.Fatalf("CreateAftersale remake: %v", err)
	}
	if err := s.UpdateAftersaleStatus(ctx, a3.ID, model.AftersalePendingReview, model.AftersaleProcessing, model.AftersalePlanRemake, time.Now()); err != nil {
		t.Fatalf("accept remake: %v", err)
	}
	// Original order detail must remain unchanged after creating remake tasks.
	before, _ := s.GetOrderDetails(ctx, o2.ID)
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			tasks := []model.ProductionTask{{OrderID: o2.ID, DetailID: od2[0].ID, ProductName: od2[0].ProductName, Quantity: 1, Status: model.TaskPendingMaking}}
			record := &model.AftersaleRecord{Action: model.AftersaleActionRemake, Plan: model.AftersalePlanRemake, Operator: "tester", CreatedAt: time.Now()}
			results <- s.CreateAftersaleRemake(ctx, a3.ID, tasks, record)
		}()
	}
	close(start)
	succeeded := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("concurrent remakes succeeded %d times, want exactly 1", succeeded)
	}
	remakeTasks, err := s.GetOrderTasks(ctx, o2.ID)
	if err != nil {
		t.Fatalf("GetOrderTasks remake: %v", err)
	}
	if len(remakeTasks) != 1 {
		t.Fatalf("remake created %d tasks, want 1", len(remakeTasks))
	}
	remakeRecords, err := s.GetAftersaleRecords(ctx, a3.ID)
	if err != nil {
		t.Fatalf("GetAftersaleRecords remake: %v", err)
	}
	remakeCount := 0
	for _, record := range remakeRecords {
		if record.Action == model.AftersaleActionRemake {
			remakeCount++
		}
	}
	if remakeCount != 1 {
		t.Fatalf("remake created %d records, want 1", remakeCount)
	}
	after, _ := s.GetOrderDetails(ctx, o2.ID)
	if len(before) != len(after) || before[0].Quantity != after[0].Quantity || before[0].ID != after[0].ID {
		t.Fatalf("remake modified original order details: before=%+v after=%+v", before, after)
	}
	t.Logf("concurrent remake created one task, original detail unchanged (id=%d qty=%d)", after[0].ID, after[0].Quantity)
}
