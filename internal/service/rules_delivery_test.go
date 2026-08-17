package service

import (
	"testing"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

func TestValidateDeliveryTransition(t *testing.T) {
	for _, c := range []struct {
		from, to string
		wantErr  bool
		code     errs.Code
	}{
		{model.DeliveryAssigned, model.DeliveryDeparted, false, ""},
		{model.DeliveryDeparted, model.DeliveryDelivered, false, ""},
		{model.DeliveryDeparted, model.DeliveryFailed, false, ""},
		{model.DeliveryAssigned, model.DeliveryFailed, false, ""},
		{model.DeliveryAssigned, model.DeliveryDelivered, true, errs.CodeConflict},
		{model.DeliveryDelivered, model.DeliveryFailed, true, errs.CodeConflict},
		{model.DeliveryFailed, model.DeliveryDeparted, true, errs.CodeConflict},
		{model.DeliveryDeparted, model.DeliveryDeparted, true, errs.CodeConflict},
	} {
		err := ValidateDeliveryTransition(c.from, c.to)
		ok(t, err, !c.wantErr, "transition "+c.from+"->"+c.to)
		if err != nil && c.code != "" && errs.As(err).Code != c.code {
			t.Errorf("transition %s->%s code=%q want %q", c.from, c.to, errs.As(err).Code, c.code)
		}
	}
}

func TestCanReassignDelivery(t *testing.T) {
	ok(t, CanReassignDelivery(model.DeliveryAssigned), true, "reassign assigned")
	ok(t, CanReassignDelivery(model.DeliveryFailed), true, "reassign failed")
	ok(t, CanReassignDelivery(model.DeliveryDeparted), false, "reassign departed")
	ok(t, CanReassignDelivery(model.DeliveryDelivered), false, "reassign delivered")
}

func TestIsCourierUsable(t *testing.T) {
	if IsCourierUsable(nil) {
		t.Error("nil courier must not be usable")
	}
	if !IsCourierUsable(&model.Courier{Enabled: true}) {
		t.Error("enabled courier must be usable")
	}
	if IsCourierUsable(&model.Courier{Enabled: false}) {
		t.Error("disabled courier must not be usable")
	}
	now := time.Now()
	if IsCourierUsable(&model.Courier{Enabled: true, ArchivedAt: &now}) {
		t.Error("archived courier must not be usable")
	}
}

func TestZoneCoversAddress(t *testing.T) {
	z := &model.DeliveryZone{Keywords: "朝阳区, 朝阳路, ChaoYang"}
	cases := []struct {
		addr string
		want bool
	}{
		{"北京市朝阳区建国路88号", true},
		{"朝阳路10号", true},
		{"ChaoYang District", true},
		{"海淀区中关村", false},
		{"", false},
	}
	for _, c := range cases {
		if got := ZoneCoversAddress(z, c.addr); got != c.want {
			t.Errorf("ZoneCoversAddress(%q)=%v want %v", c.addr, got, c.want)
		}
	}
	if ZoneCoversAddress(nil, "anywhere") {
		t.Error("nil zone must not cover")
	}
	// empty keywords never cover
	if ZoneCoversAddress(&model.DeliveryZone{Keywords: "  ,,"}, "somewhere") {
		t.Error("zone with empty keywords must not cover")
	}
}

func TestCourierCoversAddress(t *testing.T) {
	zones := []model.DeliveryZone{
		{ID: 1, Name: "东区", Keywords: "朝阳, 国贸"},
		{ID: 2, Name: "西区", Keywords: "海淀, 中关村"},
	}
	if _, ok := CourierCoversAddress(zones, "朝阳区国贸"); !ok {
		t.Error("should cover via east zone")
	}
	z, ok := CourierCoversAddress(zones, "海淀区中关村大街")
	if !ok || z.ID != 2 {
		t.Errorf("expected west zone coverage, got zone=%v ok=%v", z, ok)
	}
	if _, ok := CourierCoversAddress(zones, "深圳"); ok {
		t.Error("should not cover out-of-zone address")
	}
	if _, ok := CourierCoversAddress(zones, ""); ok {
		t.Error("empty address must not be covered")
	}
}

func TestValidateEstimatedDelivery(t *testing.T) {
	now := time.Date(2026, 8, 17, 9, 0, 0, 0, time.UTC)
	ok(t, ValidateEstimatedDelivery(now.Add(time.Hour), now), true, "future estimate")
	ok(t, ValidateEstimatedDelivery(now, now), true, "equal estimate")
	ok(t, ValidateEstimatedDelivery(now.Add(-time.Hour), now), false, "past estimate")
	ok(t, ValidateEstimatedDelivery(time.Time{}, now), true, "zero estimate allowed")
}

func TestCanDispatchOrder(t *testing.T) {
	ready := []string{model.TaskPendingDelivery, model.TaskPendingDelivery}
	ok(t, CanDispatchOrder(model.OrderConfirmed, ready), true, "confirmed + all pending_delivery")
	ok(t, CanDispatchOrder(model.OrderConfirmed, []string{model.TaskPendingDelivery}), true, "single task ready")

	for _, c := range []struct {
		status string
		tasks  []string
		msg    string
	}{
		{model.OrderCompleted, ready, "completed"},
		{model.OrderCancelled, ready, "cancelled"},
		{model.OrderPending, ready, "pending"},
		{model.OrderConfirmed, []string{model.TaskMaking, model.TaskPendingDelivery}, "task still making"},
		{model.OrderConfirmed, []string{model.TaskCompleted}, "task already completed"},
		{model.OrderConfirmed, []string{}, "no tasks"},
	} {
		ok(t, CanDispatchOrder(c.status, c.tasks), false, c.msg)
	}
}

func TestFormatDeliveryNumber(t *testing.T) {
	t0 := time.Date(2026, 8, 17, 0, 0, 0, 0, time.UTC)
	if g := FormatDeliveryNumber(42, t0); g != "DP20260817-000042" {
		t.Errorf("number=%q want DP20260817-000042", g)
	}
}
