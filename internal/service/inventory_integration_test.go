package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// testStore returns a store backed by the shared test database.
func testStore() store.Store { return store.New(testDB) }

// seedInventory builds the minimum dataset to reserve/consume/release flower
// material and returns the order id, the single production task it owns, and
// the reserved quantity. It composes the same store primitives the service
// layer uses (so the inventory code under test is exercised) without depending
// on the unrelated status-record plumbing.
func seedInventory(t *testing.T, expiryDate string) (orderID, taskID, batchID, flowerID, resvQty int64) {
	t.Helper()
	ctx := context.Background()
	s := testStore()
	resetTables(t)

	cust := &model.Customer{Name: "张三", Phone: "13800000000"}
	if err := s.CreateCustomer(ctx, cust); err != nil {
		t.Fatalf("create customer: %v", err)
	}
	fl := &model.Flower{Name: "玫瑰", Unit: "支"}
	if err := s.CreateFlower(ctx, fl); err != nil {
		t.Fatalf("create flower: %v", err)
	}
	flowerID = fl.ID
	prod := &model.Product{Name: "玫瑰花束", FlowerID: fl.ID, Price: 5000, Status: model.ProductOnSale}
	if err := s.CreateProduct(ctx, prod); err != nil {
		t.Fatalf("create product: %v", err)
	}
	if err := s.SetProductRecipe(ctx, prod.ID, []model.RecipeItem{{FlowerID: fl.ID, Quantity: 1}}); err != nil {
		t.Fatalf("set recipe: %v", err)
	}
	exp, _ := time.Parse("2006-01-02", expiryDate)
	batch := &model.PurchaseBatch{FlowerID: fl.ID, Quantity: 100, UnitCost: 200, ExpiryDate: exp, ReceivedAt: time.Now()}
	if err := s.CreatePurchaseBatch(ctx, batch); err != nil {
		t.Fatalf("create batch: %v", err)
	}
	batchID = batch.ID

	order := &model.Order{
		Number: "FD-TEST", CustomerID: cust.ID, DeliveryAt: time.Now().Add(48 * time.Hour),
		ProcessStatus: model.OrderPending, PaymentStatus: model.PayUnpaid,
	}
	details := []model.OrderDetail{{ProductID: prod.ID, ProductName: prod.Name, UnitPrice: prod.Price, Quantity: 1, Subtotal: prod.Price}}
	if err := s.CreateOrder(ctx, order, details, &model.StatusRecord{Action: model.ActionCreate, ToStatus: model.OrderPending, CreatedAt: time.Now()}); err != nil {
		t.Fatalf("create order: %v", err)
	}
	orderID = order.ID
	tasks := []model.ProductionTask{{OrderID: orderID, DetailID: details[0].ID, ProductName: prod.Name, Quantity: 1, Status: model.TaskPendingMaking}}
	if err := s.CreateTasks(ctx, tasks); err != nil {
		t.Fatalf("create tasks: %v", err)
	}
	taskID = tasks[0].ID
	// Reserve 1 flower unit for this task (FEFO from the non-expired batch).
	recipe, err := s.GetProductRecipe(ctx, prod.ID)
	if err != nil {
		t.Fatalf("get recipe: %v", err)
	}
	if err := s.ReserveFlowers(ctx, orderID, taskID, RequirementsFor(recipe, 1)); err != nil {
		t.Fatalf("reserve flowers: %v", err)
	}
	resvQty = 1
	return orderID, taskID, batchID, flowerID, resvQty
}

// advanceTaskToPendingDelivery moves the task through the making lifecycle up
// to the last step before completion, mirroring AdvanceTask's store calls.
func advanceTaskToPendingDelivery(t *testing.T, taskID int64) {
	t.Helper()
	ctx := context.Background()
	s := testStore()
	cur := model.TaskPendingMaking
	for _, to := range []string{model.TaskMaking, model.TaskPendingDelivery} {
		if err := s.UpdateTaskStatus(ctx, taskID, cur, to, time.Now()); err != nil {
			t.Fatalf("update task status to %s: %v", to, err)
		}
		cur = to
	}
}

// cancelOrderTx mirrors Service.CancelOrder's transaction: it cancels the
// order and releases its reservations, running both in a single transaction.
func cancelOrderTx(t *testing.T, orderID int64) error {
	t.Helper()
	s := testStore()
	return s.Tx(context.Background(), func(st store.Store) error {
		if err := st.CancelOrder(context.Background(), orderID, "race", time.Now()); err != nil {
			return err
		}
		return st.ReleaseReservations(context.Background(), orderID)
	})
}

// completeTaskTx mirrors the completion half of Service.AdvanceTask: it flips
// the task to completed and consumes its reservations in one transaction.
func completeTaskTx(t *testing.T, taskID int64) error {
	t.Helper()
	s := testStore()
	return s.Tx(context.Background(), func(st store.Store) error {
		if err := st.UpdateTaskStatus(context.Background(), taskID, model.TaskPendingDelivery, model.TaskCompleted, time.Now()); err != nil {
			return err
		}
		return st.ConsumeReservations(context.Background(), taskID)
	})
}

type reservationCounts struct {
	active, consumed, released int
}

func loadReservationCounts(t *testing.T, orderID int64) reservationCounts {
	t.Helper()
	rows, err := testDB.Query(`SELECT status, quantity FROM stock_reservations WHERE order_id=$1`, orderID)
	if err != nil {
		t.Fatalf("query reservations: %v", err)
	}
	defer rows.Close()
	var c reservationCounts
	for rows.Next() {
		var status string
		var qty int
		if err := rows.Scan(&status, &qty); err != nil {
			t.Fatalf("scan reservation: %v", err)
		}
		switch status {
		case model.ResvActive:
			c.active += qty
		case model.ResvConsumed:
			c.consumed += qty
		case model.ResvReleased:
			c.released += qty
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	return c
}

// ledgerSums returns the consume and release ledger quantities for an order.
func ledgerSums(t *testing.T, orderID int64) (consume, release int) {
	t.Helper()
	row := testDB.QueryRow(`
		SELECT
		  COALESCE(SUM(CASE WHEN type='consume' THEN quantity ELSE 0 END),0),
		  COALESCE(SUM(CASE WHEN type='release' THEN quantity ELSE 0 END),0)
		FROM stock_ledger
		WHERE (ref_type='order' AND ref_id=$1)
		   OR (ref_type='task' AND ref_id IN (SELECT id FROM production_tasks WHERE order_id=$1))`, orderID)
	if err := row.Scan(&consume, &release); err != nil {
		t.Fatalf("scan ledger sums: %v", err)
	}
	return consume, release
}

// TestConsumeReleaseRace reproduces the concurrency defect between cancelling
// a confirmed order and completing its production task. Before the fix,
// ReleaseReservations did not verify that the batch/reservation updates
// actually took effect, so it wrote a `release` ledger entry even after the
// material had already been consumed by the concurrent completion. That left
// the ledger inconsistent: a single reservation produced both a `consume` and
// a `release` movement.
func TestConsumeReleaseRace(t *testing.T) {
	requireDB(t)
	const iterations = 50
	for i := 0; i < iterations; i++ {
		orderID, taskID, _, _, _ := seedInventory(t, time.Now().Add(48*time.Hour).Format("2006-01-02"))
		advanceTaskToPendingDelivery(t, taskID)

		var wg sync.WaitGroup
		wg.Add(2)
		var cancelErr, completeErr error
		go func() {
			defer wg.Done()
			cancelErr = cancelOrderTx(t, orderID)
		}()
		go func() {
			defer wg.Done()
			completeErr = completeTaskTx(t, taskID)
		}()
		wg.Wait()

		// Exactly one of the two operations must win the reservation: either it
		// is consumed (task completed) or released (order cancelled). Both
		// errors may legitimately occur for the loser; the invariant is that the
		// reservation is finalized exactly once and the ledger agrees.
		_ = cancelErr
		_ = completeErr

		counts := loadReservationCounts(t, orderID)
		consume, release := ledgerSums(t, orderID)

		if counts.consumed+counts.released != 1 {
			t.Errorf("iter %d: expected 1 finalized unit, got consumed=%d released=%d active=%d",
				i, counts.consumed, counts.released, counts.active)
		}
		if consume+release != 1 {
			t.Errorf("iter %d: ledger double-counted consume=%d release=%d (want total 1)", i, consume, release)
		}
		if consume != counts.consumed {
			t.Errorf("iter %d: ledger consume=%d != consumed reservations=%d", i, consume, counts.consumed)
		}
		if release != counts.released {
			t.Errorf("iter %d: ledger release=%d != released reservations=%d (phantom release)", i, release, counts.released)
		}
	}
}

// TestConsumeExpiredBatch reproduces the expiry defect: a task whose reserved
// batch has since expired must NOT be allowed to consume that stock, because
// expired batches may only be scrapped. Before the fix, ConsumeReservations
// consumed the reservation regardless of the batch's current expiry date.
func TestConsumeExpiredBatch(t *testing.T) {
	requireDB(t)
	orderID, taskID, _, _, _ := seedInventory(t, time.Now().Add(24*time.Hour).Format("2006-01-02"))
	advanceTaskToPendingDelivery(t, taskID)

	// Simulate time passing: the reserved batch is now in the past (expired).
	if _, err := testDB.Exec(`UPDATE purchase_batches SET expiry_date = current_date - 1 WHERE id IN (SELECT batch_id FROM stock_reservations WHERE task_id=$1)`, taskID); err != nil {
		t.Fatalf("expire batch: %v", err)
	}

	err := completeTaskTx(t, taskID)
	if err == nil {
		t.Fatalf("expected completion to fail because the reserved batch expired, but it succeeded")
	}
	if e := errs.As(err); e == nil || e.Code != errs.CodeFailedPrecondition {
		t.Fatalf("expected FAILED_PRECONDITION, got %v", err)
	}

	// The reservation must remain active (not consumed); the batch must still
	// hold its reserved stock so it can be scrapped instead.
	counts := loadReservationCounts(t, orderID)
	if counts.consumed != 0 {
		t.Errorf("expired-batch reservation was consumed: consumed=%d (want 0, expired batches must be scrapped)", counts.consumed)
	}
	if counts.active != 1 {
		t.Errorf("expected the reservation to remain active after refused consume, got active=%d", counts.active)
	}
}
