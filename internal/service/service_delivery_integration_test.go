package service

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
	"flower-order-api/migrations"
)

// These tests reproduce the iteration-3 delivery bugs against a real
// PostgreSQL instance. They skip when DATABASE_URL is not set so `go test ./...`
// stays hermetic in environments without a database; point DATABASE_URL at a
// disposable database to run the full red->green reproduction.

// newTestService opens a fresh database, resets the public schema, applies the
// migrations and returns a Service backed by it. The schema reset is
// destructive and assumes the database is disposable.
func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping DB integration test")
	}
	db, err := store.Open(dsn, 5)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if _, err := db.Exec(migrations.Schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return New(store.New(db), nil), db
}

func seedCatalog(t *testing.T, svc *Service) (flowerID, productID int64) {
	t.Helper()
	ctx := context.Background()
	fl := &model.Flower{Name: "玫瑰", Color: "红", Season: "四季", Unit: "支"}
	if _, err := svc.CreateFlower(ctx, fl); err != nil {
		t.Fatalf("create flower: %v", err)
	}
	p := &model.Product{Name: "红玫瑰花束", FlowerID: fl.ID, Price: 19900, Status: model.ProductOnSale}
	if _, err := svc.CreateProduct(ctx, p); err != nil {
		t.Fatalf("create product: %v", err)
	}
	return fl.ID, p.ID
}

// seedDispatchReadyOrder builds a confirmed order whose every production task
// has advanced to pending_delivery, i.e. ready for dispatch.
func seedDispatchReadyOrder(t *testing.T, svc *Service, custID, prodID int64, deliveryAt time.Time) int64 {
	t.Helper()
	ctx := context.Background()
	bundle, err := svc.CreateOrder(ctx, CreateOrderInput{
		CustomerID: custID, DeliveryAt: deliveryAt, Operator: "tester",
		Details: []OrderDetailInput{{ProductID: prodID, Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	orderID := bundle.Order.ID
	// Confirm at the store layer: the service ConfirmOrder writes a status
	// record whose OrderID it never sets, which the status_records FK rejects.
	// That is a pre-existing defect outside the scope of these two bugfixes,
	// so seed the confirmed state and its production tasks directly here.
	now := time.Now()
	if err := svc.store.UpdateOrderStatus(ctx, orderID, model.OrderPending, model.OrderConfirmed, &now); err != nil {
		t.Fatalf("confirm order: %v", err)
	}
	details, err := svc.store.GetOrderDetails(ctx, orderID)
	if err != nil {
		t.Fatalf("get order details: %v", err)
	}
	tasks := make([]model.ProductionTask, 0, len(details))
	for i := range details {
		tasks = append(tasks, model.ProductionTask{
			OrderID: orderID, DetailID: details[i].ID,
			ProductName: details[i].ProductName, Quantity: details[i].Quantity,
			Status: model.TaskPendingMaking,
		})
	}
	if err := svc.store.CreateTasks(ctx, tasks); err != nil {
		t.Fatalf("create tasks: %v", err)
	}
	full, err := svc.GetOrder(ctx, orderID)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	for _, tk := range full.Tasks {
		if _, err := svc.AdvanceTask(ctx, tk.ID, model.TaskMaking, "tester"); err != nil {
			t.Fatalf("advance to making: %v", err)
		}
		if _, err := svc.AdvanceTask(ctx, tk.ID, model.TaskPendingDelivery, "tester"); err != nil {
			t.Fatalf("advance to pending_delivery: %v", err)
		}
	}
	return orderID
}

func seedCourierZone(t *testing.T, svc *Service, courierName, zoneName, keywords string) (*model.Courier, *model.DeliveryZone) {
	t.Helper()
	ctx := context.Background()
	c := &model.Courier{Name: courierName, Phone: "13900000000", Enabled: true}
	if _, err := svc.CreateCourier(ctx, c); err != nil {
		t.Fatalf("create courier: %v", err)
	}
	z := &model.DeliveryZone{Name: zoneName, Keywords: keywords}
	if _, err := svc.CreateZone(ctx, z); err != nil {
		t.Fatalf("create zone: %v", err)
	}
	if _, err := svc.SetCourierZones(ctx, c.ID, []int64{z.ID}); err != nil {
		t.Fatalf("set courier zones: %v", err)
	}
	return c, z
}

func containsDelivery(items []model.DeliveryOrder, id int64) bool {
	for i := range items {
		if items[i].ID == id {
			return true
		}
	}
	return false
}

// TestListDeliveries_TodayOverdueFilters reproduces the date/time type
// conversion error: the today/overdue filters passed the SQL functions
// current_date / now() as bind parameters, so PostgreSQL compared a date /
// timestamptz column against a text argument and failed at plan time.
func TestListDeliveries_TodayOverdueFilters(t *testing.T) {
	svc, db := newTestService(t)
	ctx := context.Background()

	cust := &model.Customer{Name: "客户", Phone: "13800000000", Address: "北京市朝阳区国贸大厦"}
	if _, err := svc.CreateCustomer(ctx, cust); err != nil {
		t.Fatalf("create customer: %v", err)
	}
	_, prodID := seedCatalog(t, svc)
	// A future time still on today's date keeps the order dispatchable and
	// makes the today filter match.
	deliveryAt := time.Now().Add(time.Minute)
	orderID := seedDispatchReadyOrder(t, svc, cust.ID, prodID, deliveryAt)

	courier, _ := seedCourierZone(t, svc, "骑手A", "东区", "朝阳区")
	est := time.Now().Add(2 * time.Hour)
	dispatched, err := svc.DispatchOrder(ctx, orderID, DispatchInput{
		CourierID: courier.ID, EstimatedAt: est, Note: "派单", Operator: "tester",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}

	// today=true must not error and must include today's delivery.
	items, total, err := svc.ListDeliveries(ctx, store.DeliveryFilter{Today: true, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListDeliveries today=true: %v", err)
	}
	if total == 0 || !containsDelivery(items, dispatched.Delivery.ID) {
		t.Errorf("today filter: expected delivery %d in results, got total=%d items=%v", dispatched.Delivery.ID, total, items)
	}

	// The service forbids a past estimated_at at dispatch time, so make the
	// delivery overdue directly, then exercise the overdue filter.
	if _, err := db.ExecContext(ctx,
		`UPDATE delivery_orders SET estimated_at = now() - interval '2 hours' WHERE id=$1`,
		dispatched.Delivery.ID); err != nil {
		t.Fatalf("set overdue: %v", err)
	}
	items, total, err = svc.ListDeliveries(ctx, store.DeliveryFilter{Overdue: true, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListDeliveries overdue=true: %v", err)
	}
	if total == 0 || !containsDelivery(items, dispatched.Delivery.ID) {
		t.Errorf("overdue filter: expected delivery %d in results, got total=%d items=%v", dispatched.Delivery.ID, total, items)
	}
}

// TestReassignDelivery_Assigned_UpdatesSnapshot reproduces the reassign bug:
// reassigning an assigned delivery updated only courier_id/courier_name while
// the zone snapshot, estimated_at and note retained their old values.
func TestReassignDelivery_Assigned_UpdatesSnapshot(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	cust := &model.Customer{Name: "客户", Phone: "13800000000", Address: "北京市朝阳区国贸大厦"}
	if _, err := svc.CreateCustomer(ctx, cust); err != nil {
		t.Fatalf("create customer: %v", err)
	}
	_, prodID := seedCatalog(t, svc)
	orderID := seedDispatchReadyOrder(t, svc, cust.ID, prodID, time.Now().Add(24*time.Hour))

	// Two couriers servicing two distinct zones that both cover the address.
	courierA, zoneA := seedCourierZone(t, svc, "骑手A", "东区", "朝阳区")
	courierB, zoneB := seedCourierZone(t, svc, "骑手B", "国贸区", "国贸")

	t1 := time.Now().Add(2 * time.Hour)
	dispatched, err := svc.DispatchOrder(ctx, orderID, DispatchInput{
		CourierID: courierA.ID, EstimatedAt: t1, Note: "原派单备注", Operator: "tester",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if dispatched.Delivery.ZoneID == nil || *dispatched.Delivery.ZoneID != zoneA.ID {
		t.Fatalf("dispatch snapshot zone = %v, want %d", dispatched.Delivery.ZoneID, zoneA.ID)
	}

	t2 := time.Now().Add(3 * time.Hour)
	reassigned, err := svc.ReassignDelivery(ctx, dispatched.Delivery.ID, ReassignInput{
		CourierID: courierB.ID, EstimatedAt: t2, Note: "改派备注", Operator: "tester",
	})
	if err != nil {
		t.Fatalf("reassign: %v", err)
	}
	d := reassigned.Delivery

	if d.CourierID != courierB.ID {
		t.Errorf("courier_id = %d, want %d", d.CourierID, courierB.ID)
	}
	if d.CourierName != courierB.Name {
		t.Errorf("courier_name = %q, want %q", d.CourierName, courierB.Name)
	}
	if d.ZoneID == nil || *d.ZoneID != zoneB.ID {
		t.Errorf("zone_id = %v, want %d (reassign must refresh the zone snapshot)", d.ZoneID, zoneB.ID)
	}
	if d.ZoneName != zoneB.Name {
		t.Errorf("zone_name = %q, want %q", d.ZoneName, zoneB.Name)
	}
	if d.EstimatedAt == nil || !d.EstimatedAt.Equal(t2) {
		t.Errorf("estimated_at = %v, want %v (reassign must refresh estimated_at)", d.EstimatedAt, t2)
	}
	if d.Note != "改派备注" {
		t.Errorf("note = %q, want %q (reassign must refresh note)", d.Note, "改派备注")
	}
}
