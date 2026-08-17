// Package service implements the flower-shop business logic. It composes the
// dumb Store primitives inside transactions, applies all validation and
// workflow rules, and writes immutable operation records alongside every
// state change (confirm, cancel, payment, task status).
package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

type OrderDetailInput struct {
	ProductID int64 `json:"product_id"`
	Quantity  int   `json:"quantity"`
}

type CreateOrderInput struct {
	CustomerID int64              `json:"customer_id"`
	FloristID  *int64             `json:"florist_id"`
	DeliveryAt time.Time          `json:"delivery_at"`
	Note       string             `json:"note"`
	Operator   string             `json:"operator"`
	CouponID   *int64             `json:"coupon_id"`
	Details    []OrderDetailInput `json:"details"`
}

type UpdateOrderInput struct {
	FloristID  *int64              `json:"florist_id"`
	DeliveryAt time.Time           `json:"delivery_at"`
	Note       string              `json:"note"`
	Details    *[]OrderDetailInput `json:"details"`
}

type Service struct {
	store store.Store
	log   *slog.Logger
}

func New(s store.Store, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{store: s, log: log}
}

func (svc *Service) CreateOrder(ctx context.Context, in CreateOrderInput) (*model.OrderBundle, error) {
	now := time.Now()
	if err := ValidateDeliveryTime(in.DeliveryAt, now); err != nil {
		return nil, err
	}
	if len(in.Details) == 0 {
		return nil, errs.InvalidArgument("order details cannot be empty")
	}
	cust, err := svc.store.GetCustomer(ctx, in.CustomerID)
	if err != nil {
		return nil, err
	}
	if cust.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("customer is archived")
	}
	if err := ValidatePhone(cust.Phone); err != nil {
		return nil, errs.InvalidArgument("customer contact phone is invalid")
	}
	if in.FloristID != nil {
		if err := svc.checkFlorist(ctx, *in.FloristID); err != nil {
			return nil, err
		}
	}
	prods, err := svc.store.GetProductsByIDs(ctx, uniqueProductIDs(in.Details))
	if err != nil {
		return nil, err
	}
	details, err := buildDetails(in.Details, prods)
	if err != nil {
		return nil, err
	}
	number, err := svc.store.NextOrderNumber(ctx, now)
	if err != nil {
		return nil, err
	}
	order := &model.Order{
		Number: number, CustomerID: in.CustomerID, FloristID: in.FloristID, DeliveryAt: in.DeliveryAt,
		ProcessStatus: model.OrderPending, PaymentStatus: model.PayUnpaid,
		TotalAmount: ComputeTotal(details), GrossAmount: ComputeTotal(details), Note: in.Note,
	}
	record := &model.StatusRecord{Action: model.ActionCreate, ToStatus: model.OrderPending, Operator: in.Operator, Note: "order created", CreatedAt: now}
	if err := svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.CreateOrder(ctx, order, details, record); err != nil {
			return err
		}
		if in.CouponID != nil {
			_, err := s.ApplyCoupon(ctx, order.ID, *in.CouponID, in.CustomerID, details, now)
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	svc.log.Info("order created", "id", order.ID, "number", order.Number, "total", order.TotalAmount)
	return svc.GetOrder(ctx, order.ID)
}

func buildDetails(in []OrderDetailInput, prods map[int64]*model.Product) ([]model.OrderDetail, error) {
	details := make([]model.OrderDetail, 0, len(in))
	for _, di := range in {
		if err := ValidateQuantity(di.Quantity); err != nil {
			return nil, err
		}
		p, ok := prods[di.ProductID]
		if !ok {
			return nil, errs.InvalidArgument(fmt.Sprintf("product %d not found", di.ProductID))
		}
		if !IsSellable(p) {
			return nil, errs.FailedPrecondition(fmt.Sprintf("product %d is not sellable", di.ProductID))
		}
		details = append(details, model.OrderDetail{
			ProductID: p.ID, ProductName: p.Name, FlowerName: p.FlowerName,
			UnitPrice: p.Price, Quantity: di.Quantity, Subtotal: ComputeSubtotal(p.Price, di.Quantity),
		})
	}
	return details, nil
}

func (svc *Service) checkFlorist(ctx context.Context, id int64) error {
	fl, err := svc.store.GetFlorist(ctx, id)
	if err != nil {
		return err
	}
	if fl.ArchivedAt != nil {
		return errs.FailedPrecondition("florist is archived")
	}
	return nil
}

func (svc *Service) GetOrder(ctx context.Context, id int64) (*model.OrderBundle, error) {
	o, err := svc.store.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	details, err := svc.store.GetOrderDetails(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := svc.store.GetOrderTasks(ctx, id)
	if err != nil {
		return nil, err
	}
	records, err := svc.store.GetOrderRecords(ctx, id)
	if err != nil {
		return nil, err
	}
	discount, derr := svc.store.GetOrderDiscount(ctx, id)
	if derr != nil {
		if e := errs.As(derr); e == nil || e.Code != errs.CodeNotFound {
			return nil, derr
		}
	}
	return &model.OrderBundle{Order: *o, Details: details, Tasks: tasks, Records: records, Discount: discount}, nil
}

func (svc *Service) ListOrders(ctx context.Context, f store.OrderFilter) ([]model.Order, int, error) {
	return svc.store.ListOrders(ctx, f)
}

func (svc *Service) UpdateOrder(ctx context.Context, id int64, version int, in UpdateOrderInput) (*model.OrderBundle, error) {
	o, err := svc.store.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := CanModifyOrder(o.ProcessStatus); err != nil {
		return nil, err
	}
	if o.Version != version {
		return nil, errs.Conflict("order version mismatch")
	}
	if in.FloristID != nil {
		if err := svc.checkFlorist(ctx, *in.FloristID); err != nil {
			return nil, err
		}
	}
	upd := *o
	upd.FloristID = in.FloristID
	if !in.DeliveryAt.IsZero() {
		upd.DeliveryAt = in.DeliveryAt
	}
	upd.Note = in.Note
	upd.Version = version

	var details []model.OrderDetail
	if in.Details != nil {
		if len(*in.Details) == 0 {
			return nil, errs.InvalidArgument("order details cannot be empty")
		}
		prods, err := svc.store.GetProductsByIDs(ctx, uniqueProductIDs(*in.Details))
		if err != nil {
			return nil, err
		}
		details, err = buildDetails(*in.Details, prods)
		if err != nil {
			return nil, err
		}
		upd.TotalAmount = ComputeTotal(details)
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdateOrder(ctx, &upd); err != nil {
			return err
		}
		if in.Details != nil {
			return s.ReplaceOrderDetails(ctx, id, details)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return svc.GetOrder(ctx, id)
}

func (svc *Service) ConfirmOrder(ctx context.Context, id int64, operator string) (*model.OrderBundle, error) {
	now := time.Now()
	o, err := svc.store.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if o.ProcessStatus != model.OrderPending {
		return nil, errs.FailedPrecondition("only pending orders can be confirmed")
	}
	details, err := svc.store.GetOrderDetails(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(details) == 0 {
		return nil, errs.FailedPrecondition("order has no details to produce")
	}
	tasks := make([]model.ProductionTask, 0, len(details))
	for i := range details {
		tasks = append(tasks, model.ProductionTask{
			OrderID: id, DetailID: details[i].ID, ProductName: details[i].ProductName,
			Quantity: details[i].Quantity, Status: model.TaskPendingMaking,
		})
	}
	record := &model.StatusRecord{Action: model.ActionConfirm, FromStatus: model.OrderPending, ToStatus: model.OrderConfirmed, Operator: operator, CreatedAt: now}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdateOrderStatus(ctx, id, model.OrderPending, model.OrderConfirmed, &now); err != nil {
			return err
		}
		if err := s.CreateTasks(ctx, tasks); err != nil {
			return err
		}
		return s.CreateStatusRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("order confirmed", "id", id, "tasks", len(tasks))
	return svc.GetOrder(ctx, id)
}

func (svc *Service) CancelOrder(ctx context.Context, id int64, reason, operator string) (*model.OrderBundle, error) {
	now := time.Now()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, errs.InvalidArgument("cancel reason is required")
	}
	o, err := svc.store.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := CanCancelOrder(o.ProcessStatus); err != nil {
		return nil, err
	}
	record := &model.StatusRecord{Action: model.ActionCancel, FromStatus: o.ProcessStatus, ToStatus: model.OrderCancelled, Reason: reason, Operator: operator, CreatedAt: now}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.CancelOrder(ctx, id, reason, now); err != nil {
			return err
		}
		if err := s.ReleaseOrderCoupon(ctx, id, now); err != nil {
			return err
		}
		return s.CreateStatusRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	return svc.GetOrder(ctx, id)
}

// PaymentFailed releases a coupon locked by an unpaid order and records the
// failed payment without changing the immutable discount snapshot.
func (svc *Service) PaymentFailed(ctx context.Context, id int64, operator string) (*model.Order, error) {
	now := time.Now()
	o, err := svc.store.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if o.ProcessStatus == model.OrderCompleted {
		return nil, errs.FailedPrecondition("completed orders cannot release coupons")
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.ReleaseOrderCoupon(ctx, id, now); err != nil {
			return err
		}
		return s.CreateStatusRecord(ctx, &model.StatusRecord{OrderID: id, Action: model.ActionPayment, FromStatus: o.PaymentStatus, ToStatus: o.PaymentStatus, Operator: operator, Note: "payment failed", CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return svc.store.GetOrder(ctx, id)
}

func (svc *Service) PayOrder(ctx context.Context, id, amount int64, operator string) (*model.Order, error) {
	now := time.Now()
	if amount <= 0 {
		return nil, errs.InvalidArgument("payment amount must be positive")
	}
	o, err := svc.store.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	if o.ProcessStatus == model.OrderCancelled {
		return nil, errs.FailedPrecondition("cannot pay a cancelled order")
	}
	if o.PaidAmount+amount > o.TotalAmount {
		return nil, errs.FailedPrecondition("cumulative payment would exceed the amount due")
	}
	record := &model.StatusRecord{Action: model.ActionPayment, Amount: amount, FromStatus: o.PaymentStatus, Operator: operator, CreatedAt: now}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		updated, err := s.AddPayment(ctx, id, amount, now)
		if err != nil {
			return err
		}
		record.ToStatus = updated.PaymentStatus
		return s.CreateStatusRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	return svc.store.GetOrder(ctx, id)
}

func (svc *Service) AssignTask(ctx context.Context, taskID, floristID int64, operator string) (*model.ProductionTask, error) {
	now := time.Now()
	t, err := svc.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if t.Status == model.TaskCompleted {
		return nil, errs.FailedPrecondition("completed tasks cannot be reassigned")
	}
	fl, err := svc.store.GetFlorist(ctx, floristID)
	if err != nil {
		return nil, err
	}
	if !fl.Enabled {
		return nil, errs.FailedPrecondition("florist is not enabled")
	}
	if fl.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("florist is archived")
	}
	if err := svc.store.AssignTask(ctx, taskID, floristID, now); err != nil {
		return nil, err
	}
	return svc.store.GetTask(ctx, taskID)
}

func (svc *Service) AdvanceTask(ctx context.Context, taskID int64, toStatus, operator string) (*model.ProductionTask, error) {
	now := time.Now()
	if _, ok := model.TaskStatusOrder[toStatus]; !ok {
		return nil, errs.InvalidArgument("invalid task status: " + toStatus)
	}
	t, err := svc.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := ValidateTaskTransition(t.Status, toStatus); err != nil {
		return nil, err
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdateTaskStatus(ctx, taskID, t.Status, toStatus, now); err != nil {
			return err
		}
		rec := &model.StatusRecord{Action: model.ActionStatusChange, OrderID: t.OrderID, FromStatus: t.Status, ToStatus: toStatus, Operator: operator, CreatedAt: now}
		if err := s.CreateStatusRecord(ctx, rec); err != nil {
			return err
		}
		if toStatus == model.TaskCompleted {
			return svc.maybeCompleteOrder(ctx, s, t.OrderID, operator, now)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return svc.store.GetTask(ctx, taskID)
}

func (svc *Service) maybeCompleteOrder(ctx context.Context, s store.Store, orderID int64, operator string, now time.Time) error {
	tasks, err := s.GetOrderTasks(ctx, orderID)
	if err != nil {
		return err
	}
	for _, tk := range tasks {
		if tk.Status != model.TaskCompleted {
			return nil // not all done yet
		}
	}
	o, err := s.GetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if o.ProcessStatus != model.OrderConfirmed {
		return nil
	}
	if err := s.UpdateOrderStatus(ctx, orderID, model.OrderConfirmed, model.OrderCompleted, nil); err != nil {
		return err
	}
	if err := s.FinalizeOrderCoupon(ctx, orderID, now); err != nil {
		return err
	}
	return s.CreateStatusRecord(ctx, &model.StatusRecord{
		Action: model.ActionStatusChange, OrderID: orderID, FromStatus: model.OrderConfirmed,
		ToStatus: model.OrderCompleted, Operator: operator, Note: "all tasks completed", CreatedAt: now,
	})
}

func (svc *Service) GetTask(ctx context.Context, id int64) (*model.ProductionTask, error) {
	return svc.store.GetTask(ctx, id)
}

func (svc *Service) ListTasks(ctx context.Context, f store.TaskFilter) ([]model.ProductionTask, error) {
	return svc.store.ListTasks(ctx, f)
}
