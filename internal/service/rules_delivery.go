package service

import (
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

// deliveryTransitions enumerates the legal forward moves along the
// assigned -> departed -> {delivered, failed} lifecycle. Reassign is handled
// separately (see CanReassignDelivery) because it may reset to "assigned".
var deliveryTransitions = map[string]map[string]bool{
	model.DeliveryAssigned: {model.DeliveryDeparted: true, model.DeliveryFailed: true},
	model.DeliveryDeparted: {model.DeliveryDelivered: true, model.DeliveryFailed: true},
}

// ValidateDeliveryTransition enforces the forward-only delivery lifecycle.
func ValidateDeliveryTransition(from, to string) error {
	if from == to {
		return errs.Conflict(fmt.Sprintf("delivery is already in status %s", from))
	}
	allowed, ok := deliveryTransitions[from]
	if !ok || !allowed[to] {
		return errs.Conflict(fmt.Sprintf("delivery cannot transition from %s to %s", from, to))
	}
	return nil
}

// CanReassignDelivery reports whether a delivery may be reassigned to another
// courier. An in-transit (departed) delivery must be marked failed first; a
// delivered one is terminal. An assigned or failed one may be reassigned —
// the latter spawns a fresh attempt.
func CanReassignDelivery(status string) error {
	switch status {
	case model.DeliveryAssigned, model.DeliveryFailed:
		return nil
	case model.DeliveryDeparted:
		return errs.FailedPrecondition("in-transit delivery cannot be reassigned; mark it failed first")
	case model.DeliveryDelivered:
		return errs.FailedPrecondition("delivered delivery cannot be reassigned")
	default:
		return errs.FailedPrecondition("delivery cannot be reassigned in its current status")
	}
}

// IsCourierUsable reports whether a courier may receive deliveries: enabled
// and not soft-deleted.
func IsCourierUsable(c *model.Courier) bool {
	return c != nil && c.Enabled && c.ArchivedAt == nil
}

// ZoneCoversAddress reports whether any non-empty keyword of the zone appears
// as a case-insensitive substring of the address.
func ZoneCoversAddress(zone *model.DeliveryZone, address string) bool {
	if zone == nil || address == "" {
		return false
	}
	addr := strings.ToLower(address)
	for _, kw := range strings.Split(zone.Keywords, ",") {
		kw = strings.TrimSpace(kw)
		if kw == "" {
			continue
		}
		if strings.Contains(addr, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

// CourierCoversAddress reports whether any of the courier's zones covers the
// given address. Each zone carries a snapshot of keywords.
func CourierCoversAddress(zones []model.DeliveryZone, address string) (*model.DeliveryZone, bool) {
	if address == "" {
		return nil, false
	}
	for i := range zones {
		if ZoneCoversAddress(&zones[i], address) {
			return &zones[i], true
		}
	}
	return nil, false
}

// ValidateEstimatedDelivery enforces "estimated delivery time must not be
// earlier than departure time". It is checked at depart and at dispatch
// (where the departure reference is the current time).
func ValidateEstimatedDelivery(estimatedAt, departedAt time.Time) error {
	if estimatedAt.IsZero() {
		return nil
	}
	if estimatedAt.Before(departedAt) {
		return errs.InvalidArgument("estimated delivery time must not be earlier than departure time")
	}
	return nil
}

// CanDispatchOrder enforces "only delivery-ready orders can generate a
// delivery order": the order must be confirmed and every production task
// must have reached pending_delivery (production finished, awaiting drop-off).
func CanDispatchOrder(orderStatus string, taskStatuses []string) error {
	switch orderStatus {
	case model.OrderCompleted:
		return errs.FailedPrecondition("order already completed")
	case model.OrderCancelled:
		return errs.FailedPrecondition("order is cancelled")
	case model.OrderConfirmed:
	default:
		return errs.FailedPrecondition("only confirmed orders ready for delivery can be dispatched")
	}
	if len(taskStatuses) == 0 {
		return errs.FailedPrecondition("order has no production tasks to deliver")
	}
	for _, s := range taskStatuses {
		if s != model.TaskPendingDelivery {
			return errs.FailedPrecondition("all production tasks must be at pending_delivery before dispatch")
		}
	}
	return nil
}

// FormatDeliveryNumber mirrors the order-number format for delivery tickets.
func FormatDeliveryNumber(seq int64, t time.Time) string {
	return fmt.Sprintf("DP%s-%06d", t.UTC().Format("20060102"), seq)
}
