package service

import (
	"strings"
	"testing"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

func ok(t *testing.T, err error, want bool, msg string) {
	t.Helper()
	if (err == nil) != want {
		t.Errorf("%s: err=%v, want ok=%v", msg, err, want)
	}
}

func TestValidatePhone(t *testing.T) {
	for _, c := range []struct {
		p    string
		want bool
	}{
		{"13800138000", true}, {"+8613800138000", true}, {"0101234567", true}, {"+1234567", true},
		{"", false}, {"123", false}, {"abc1234567", false}, {"123456789012345678901", false},
	} {
		err := ValidatePhone(c.p)
		ok(t, err, c.want, "phone "+c.p)
		if err != nil && errs.As(err).Code != errs.CodeInvalidArgument {
			t.Errorf("phone %q wrong code %q", c.p, errs.As(err).Code)
		}
	}
}

func TestValidateQuantity(t *testing.T) {
	ok(t, ValidateQuantity(0), false, "qty 0")
	ok(t, ValidateQuantity(-3), false, "qty -3")
	ok(t, ValidateQuantity(1), true, "qty 1")
}

func TestValidateDeliveryTime(t *testing.T) {
	now := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
	ok(t, ValidateDeliveryTime(now.Add(-time.Hour), now), false, "past")
	ok(t, ValidateDeliveryTime(now.Add(time.Hour), now), true, "future")
	ok(t, ValidateDeliveryTime(now, now), true, "now") // not before now
}

func TestComputeSubtotalAndTotal(t *testing.T) {
	if g := ComputeSubtotal(1500, 3); g != 4500 {
		t.Errorf("subtotal=%d want 4500", g)
	}
	if g := ComputeTotal([]model.OrderDetail{{Subtotal: 1000}, {Subtotal: 2500}, {Subtotal: 500}}); g != 4000 {
		t.Errorf("total=%d want 4000", g)
	}
	if g := ComputeTotal(nil); g != 0 {
		t.Errorf("total(nil)=%d want 0", g)
	}
}

func TestComputePaymentStatus(t *testing.T) {
	for _, c := range []struct {
		paid, total int64
		want        string
	}{
		{0, 1000, model.PayUnpaid}, {500, 1000, model.PayPartial}, {1000, 1000, model.PayPaid},
		{2000, 1000, model.PayPaid}, {0, 0, model.PayPaid},
	} {
		if g := ComputePaymentStatus(c.paid, c.total); g != c.want {
			t.Errorf("status(%d,%d)=%q want %q", c.paid, c.total, g, c.want)
		}
	}
}

func TestIsSellable(t *testing.T) {
	if IsSellable(nil) {
		t.Error("nil must not be sellable")
	}
	if !IsSellable(&model.Product{Status: model.ProductOnSale}) {
		t.Error("on_sale must be sellable")
	}
	now := time.Now()
	if IsSellable(&model.Product{Status: model.ProductOnSale, ArchivedAt: &now}) {
		t.Error("archived must not be sellable")
	}
	if IsSellable(&model.Product{Status: model.ProductOffShelf}) {
		t.Error("off_shelf must not be sellable")
	}
}

func TestValidateTaskTransition(t *testing.T) {
	for _, c := range []struct {
		from, to string
		wantErr  bool
		code     errs.Code
	}{
		{model.TaskPendingMaking, model.TaskMaking, false, ""},
		{model.TaskMaking, model.TaskPendingDelivery, false, ""},
		{model.TaskPendingDelivery, model.TaskCompleted, false, ""},
		{model.TaskPendingMaking, model.TaskCompleted, true, errs.CodeConflict},
		{model.TaskMaking, model.TaskMaking, true, errs.CodeConflict},
		{model.TaskCompleted, model.TaskPendingDelivery, true, errs.CodeConflict},
		{model.TaskMaking, "unknown", true, errs.CodeInvalidArgument},
		{"unknown", model.TaskMaking, true, errs.CodeInvalidArgument},
	} {
		err := ValidateTaskTransition(c.from, c.to)
		ok(t, err, !c.wantErr, "transition "+c.from+"->"+c.to)
		if err != nil && errs.As(err).Code != c.code {
			t.Errorf("transition %s->%s code=%q want %q", c.from, c.to, errs.As(err).Code, c.code)
		}
	}
}

func TestCanCancelOrder(t *testing.T) {
	ok(t, CanCancelOrder(model.OrderPending), true, "cancel pending")
	ok(t, CanCancelOrder(model.OrderConfirmed), true, "cancel confirmed")
	ok(t, CanCancelOrder(model.OrderCompleted), false, "cancel completed")
	ok(t, CanCancelOrder(model.OrderCancelled), false, "cancel cancelled")
}

func TestCanModifyOrder(t *testing.T) {
	ok(t, CanModifyOrder(model.OrderPending), true, "modify pending")
	for _, s := range []string{model.OrderConfirmed, model.OrderCompleted, model.OrderCancelled} {
		ok(t, CanModifyOrder(s), false, "modify "+s)
	}
}

func TestFormatOrderNumber(t *testing.T) {
	t0 := time.Date(2026, 8, 16, 0, 0, 0, 0, time.UTC)
	if g := FormatOrderNumber(7, t0); g != "FD20260816-000007" {
		t.Errorf("number=%q want FD20260816-000007", g)
	}
	if !strings.HasPrefix(FormatOrderNumber(1234567, t0), "FD20260816-") {
		t.Error("number prefix mismatch")
	}
}

func TestUniqueProductIDs(t *testing.T) {
	got := uniqueProductIDs([]OrderDetailInput{{1, 2}, {2, 1}, {1, 5}, {3, 1}})
	want := []int64{1, 2, 3}
	if len(got) != len(want) {
		t.Fatalf("ids=%v want %v", got, want)
	}
	for i, id := range got {
		if id != want[i] {
			t.Errorf("ids[%d]=%d want %d", i, id, want[i])
		}
	}
	if len(uniqueProductIDs(nil)) != 0 {
		t.Error("nil should yield empty")
	}
}

func TestValidateAftersaleReason(t *testing.T) {
	for _, r := range []string{model.AftersaleReasonShort, model.AftersaleReasonDamaged, model.AftersaleReasonDelay, model.AftersaleReasonOther} {
		ok(t, ValidateAftersaleReason(r), true, "reason "+r)
	}
	for _, r := range []string{"", "missing", "SHORT"} {
		err := ValidateAftersaleReason(r)
		ok(t, err, false, "reason "+r)
		if err != nil && errs.As(err).Code != errs.CodeInvalidArgument {
			t.Errorf("reason %q code=%q want INVALID_ARGUMENT", r, errs.As(err).Code)
		}
	}
}

func TestValidateAftersalePlan(t *testing.T) {
	for _, p := range []string{model.AftersalePlanRemake, model.AftersalePlanPartialRefund, model.AftersalePlanRecordOnly} {
		ok(t, ValidateAftersalePlan(p), true, "plan "+p)
	}
	for _, p := range []string{"", "refund", "remake "} {
		ok(t, ValidateAftersalePlan(p), false, "plan "+p)
	}
}

func TestCanApplyAftersaleToOrder(t *testing.T) {
	ok(t, CanApplyAftersaleToOrder(model.OrderConfirmed), true, "confirmed")
	ok(t, CanApplyAftersaleToOrder(model.OrderCompleted), true, "completed")
	for _, s := range []string{model.OrderPending, model.OrderCancelled} {
		err := CanApplyAftersaleToOrder(s)
		ok(t, err, false, "status "+s)
		if err != nil && errs.As(err).Code != errs.CodeFailedPrecondition {
			t.Errorf("status %s code=%q want FAILED_PRECONDITION", s, errs.As(err).Code)
		}
	}
}

func TestValidateAftersaleTransition(t *testing.T) {
	for _, c := range []struct {
		from, to string
		wantErr  bool
		code     errs.Code
	}{
		{model.AftersalePendingReview, model.AftersaleProcessing, false, ""},
		{model.AftersalePendingReview, model.AftersaleRejected, false, ""},
		{model.AftersaleProcessing, model.AftersaleCompleted, false, ""},
		{model.AftersalePendingReview, model.AftersaleCompleted, true, errs.CodeConflict},
		{model.AftersaleProcessing, model.AftersaleRejected, true, errs.CodeConflict},
		{model.AftersaleRejected, model.AftersaleProcessing, true, errs.CodeConflict},
		{model.AftersaleCompleted, model.AftersaleProcessing, true, errs.CodeConflict},
	} {
		err := ValidateAftersaleTransition(c.from, c.to)
		ok(t, err, !c.wantErr, "transition "+c.from+"->"+c.to)
		if err != nil && errs.As(err).Code != c.code {
			t.Errorf("transition %s->%s code=%q want %q", c.from, c.to, errs.As(err).Code, c.code)
		}
	}
}

func TestFormatAftersaleNumber(t *testing.T) {
	t0 := time.Date(2026, 8, 16, 0, 0, 0, 0, time.UTC)
	if g := FormatAftersaleNumber(3, t0); g != "AS20260816-000003" {
		t.Errorf("number=%q want AS20260816-000003", g)
	}
	if !strings.HasPrefix(FormatAftersaleNumber(9999999, t0), "AS20260816-") {
		t.Error("number prefix mismatch")
	}
}

func TestBuildAftersaleDetails(t *testing.T) {
	detailMap := map[int64]*model.OrderDetail{
		10: {ID: 10, ProductID: 1, ProductName: "Rose Bouquet", FlowerName: "Rose", UnitPrice: 1500, Quantity: 4},
		20: {ID: 20, ProductID: 2, ProductName: "Lily Basket", FlowerName: "Lily", UnitPrice: 3000, Quantity: 2},
	}

	// empty input is allowed (whole-order issue).
	got, err := buildAftersaleDetails(nil, detailMap)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty input: got=%v err=%v", got, err)
	}

	// valid: quantities within bounds, snapshots product info.
	got, err = buildAftersaleDetails([]AftersaleDetailInput{{10, 2}, {20, 2}}, detailMap)
	if err != nil {
		t.Fatalf("valid input: err=%v", err)
	}
	if len(got) != 2 || got[0].ProductName != "Rose Bouquet" || got[0].UnitPrice != 1500 || got[0].Quantity != 2 {
		t.Errorf("unexpected details: %+v", got)
	}

	// quantity must be positive.
	if _, err := buildAftersaleDetails([]AftersaleDetailInput{{10, 0}}, detailMap); err == nil {
		t.Error("qty 0 should error")
	}

	// quantity must not exceed order detail quantity.
	if _, err := buildAftersaleDetails([]AftersaleDetailInput{{20, 3}}, detailMap); err == nil {
		t.Error("qty over detail quantity should error")
	}

	// detail must belong to the order.
	if _, err := buildAftersaleDetails([]AftersaleDetailInput{{99, 1}}, detailMap); err == nil {
		t.Error("foreign detail id should error")
	}

	// BUG REPRO: the same order detail may be passed twice. Each input alone
	// stays within the purchased quantity, but their sum overflows it. This
	// must be rejected so the affected quantity can never exceed what was
	// bought and the problem-product ranking stays accurate.
	got, err = buildAftersaleDetails([]AftersaleDetailInput{{10, 3}, {10, 3}}, detailMap)
	if err == nil {
		t.Fatalf("duplicate order_detail_id whose sum (6) exceeds bought (4) should be rejected, got %+v", got)
	}
	// Boundary: two entries summing exactly to the bought quantity is fine.
	got, err = buildAftersaleDetails([]AftersaleDetailInput{{10, 2}, {10, 2}}, detailMap)
	if err != nil {
		t.Fatalf("duplicate summing exactly to bought quantity should be accepted: %v", err)
	}
	if len(got) != 2 || got[0].Quantity != 2 || got[1].Quantity != 2 {
		t.Errorf("unexpected duplicate details: %+v", got)
	}
}
