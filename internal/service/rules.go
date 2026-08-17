package service

import (
	"fmt"
	"regexp"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
)

var phoneRe = regexp.MustCompile(`^\+?[0-9]{6,20}$`)

func ValidatePhone(phone string) error {
	if !phoneRe.MatchString(phone) {
		return errs.InvalidArgument("invalid contact phone: " + phone)
	}
	return nil
}

func ValidateQuantity(q int) error {
	if q <= 0 {
		return errs.InvalidArgument("quantity must be positive")
	}
	return nil
}

func ValidateDeliveryTime(t, now time.Time) error {
	if t.Before(now) {
		return errs.InvalidArgument("delivery time must not be earlier than current time")
	}
	return nil
}

func IsSellable(p *model.Product) bool {
	return p != nil && p.ArchivedAt == nil && p.Status == model.ProductOnSale
}

func ComputeSubtotal(unitPrice int64, qty int) int64 { return unitPrice * int64(qty) }

func ComputeTotal(details []model.OrderDetail) int64 {
	var total int64
	for _, d := range details {
		total += d.Subtotal
	}
	return total
}

func ComputePaymentStatus(paid, total int64) string {
	if total <= 0 || paid >= total {
		return model.PayPaid
	}
	if paid > 0 {
		return model.PayPartial
	}
	return model.PayUnpaid
}

func ValidateTaskTransition(from, to string) error {
	fi, fok := model.TaskStatusOrder[from]
	ti, tok := model.TaskStatusOrder[to]
	if !fok || !tok {
		return errs.InvalidArgument("invalid task status")
	}
	if ti != fi+1 {
		return errs.Conflict(fmt.Sprintf("task cannot transition from %s to %s", from, to))
	}
	return nil
}

func CanCancelOrder(status string) error {
	switch status {
	case model.OrderCompleted:
		return errs.FailedPrecondition("completed orders cannot be cancelled")
	case model.OrderCancelled:
		return errs.FailedPrecondition("order is already cancelled")
	default:
		return nil
	}
}

func CanModifyOrder(status string) error {
	if status != model.OrderPending {
		return errs.FailedPrecondition("only pending orders can be modified")
	}
	return nil
}

func FormatOrderNumber(seq int64, t time.Time) string {
	return fmt.Sprintf("FD%s-%06d", t.UTC().Format("20060102"), seq)
}

func uniqueProductIDs(details []OrderDetailInput) []int64 {
	seen := make(map[int64]bool)
	ids := make([]int64, 0, len(details))
	for _, d := range details {
		if !seen[d.ProductID] {
			seen[d.ProductID] = true
			ids = append(ids, d.ProductID)
		}
	}
	return ids
}
