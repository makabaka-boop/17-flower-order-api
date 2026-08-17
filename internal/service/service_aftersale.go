package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"flower-order-api/internal/errs"
	"flower-order-api/internal/model"
	"flower-order-api/internal/store"
)

// AftersaleDetailInput selects an order detail and the affected quantity for an
// aftersale application. It is optional ("可关联具体订单明细和数量").
type AftersaleDetailInput struct {
	OrderDetailID int64 `json:"order_detail_id"`
	Quantity      int   `json:"quantity"`
}

// ApplyAftersaleInput is the request body for opening an aftersale.
type ApplyAftersaleInput struct {
	OrderID     int64                  `json:"order_id"`
	Reason      string                 `json:"reason"`
	Description string                 `json:"description"`
	Operator    string                 `json:"operator"`
	Details     []AftersaleDetailInput `json:"details"`
}

// ApplyAftersale opens a new pending_review aftersale against a confirmed or
// completed order. At most one non-terminal aftersale may exist per order;
// the partial unique index idx_aftersales_order_active backs this up at the DB.
func (svc *Service) ApplyAftersale(ctx context.Context, in ApplyAftersaleInput) (*model.AftersaleBundle, error) {
	now := time.Now()
	if err := ValidateAftersaleReason(in.Reason); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Description) == "" {
		return nil, errs.InvalidArgument("aftersale description is required")
	}
	o, err := svc.store.GetOrder(ctx, in.OrderID)
	if err != nil {
		return nil, err
	}
	if err := CanApplyAftersaleToOrder(o.ProcessStatus); err != nil {
		return nil, err
	}
	// Reject a second in-progress aftersale for the same order; the partial
	// unique index idx_aftersales_order_active backs this up at the DB level.
	existing, existingErr := svc.store.GetAftersaleByOrder(ctx, in.OrderID)
	if existingErr != nil && !errs.IsNotFound(existingErr) {
		return nil, existingErr
	}
	if existing != nil {
		return nil, errs.Conflict("an in-progress aftersale already exists for this order")
	}
	orderDetails, err := svc.store.GetOrderDetails(ctx, in.OrderID)
	if err != nil {
		return nil, err
	}
	detailMap := make(map[int64]*model.OrderDetail, len(orderDetails))
	for i := range orderDetails {
		detailMap[orderDetails[i].ID] = &orderDetails[i]
	}
	aDetails, err := buildAftersaleDetails(in.Details, detailMap)
	if err != nil {
		return nil, err
	}
	number, err := svc.store.NextAftersaleNumber(ctx, now)
	if err != nil {
		return nil, err
	}
	a := &model.Aftersale{
		Number: number, OrderID: in.OrderID, OrderNumber: o.Number, CustomerID: o.CustomerID,
		CustomerName: o.CustomerName, Status: model.AftersalePendingReview,
		Reason: in.Reason, Description: in.Description, Operator: in.Operator,
	}
	record := &model.AftersaleRecord{
		Action: model.AftersaleActionApply, ToStatus: model.AftersalePendingReview,
		Operator: in.Operator, Note: "aftersale applied", CreatedAt: now,
	}
	if err := svc.store.CreateAftersale(ctx, a, aDetails, record); err != nil {
		return nil, err
	}
	svc.log.Info("aftersale applied", "id", a.ID, "number", a.Number, "order", a.OrderID)
	return svc.GetAftersale(ctx, a.ID)
}

func buildAftersaleDetails(in []AftersaleDetailInput, detailMap map[int64]*model.OrderDetail) ([]model.AftersaleDetail, error) {
	out := make([]model.AftersaleDetail, 0, len(in))
	// Accumulate the affected quantity per order detail so that repeated inputs
	// referencing the same OrderDetailID can never total more than was bought.
	// Without this, passing the same detail twice (each within bounds) would
	// inflate the problem-product quantity and distort the ranking stats.
	used := make(map[int64]int, len(detailMap))
	for _, di := range in {
		if err := ValidateQuantity(di.Quantity); err != nil {
			return nil, err
		}
		od, ok := detailMap[di.OrderDetailID]
		if !ok {
			return nil, errs.InvalidArgument(fmt.Sprintf("order detail %d does not belong to this order", di.OrderDetailID))
		}
		total := used[od.ID] + di.Quantity
		if total > od.Quantity {
			return nil, errs.InvalidArgument(fmt.Sprintf("affected quantity %d exceeds order detail quantity %d", total, od.Quantity))
		}
		used[od.ID] = total
		out = append(out, model.AftersaleDetail{
			OrderDetailID: od.ID, ProductID: od.ProductID, ProductName: od.ProductName,
			FlowerName: od.FlowerName, UnitPrice: od.UnitPrice, Quantity: di.Quantity,
		})
	}
	return out, nil
}

// AcceptAftersale moves a pending_review ticket to processing and records the
// chosen handling plan (remake / partial_refund / record_only).
func (svc *Service) AcceptAftersale(ctx context.Context, id int64, plan, operator string) (*model.AftersaleBundle, error) {
	now := time.Now()
	if err := ValidateAftersalePlan(plan); err != nil {
		return nil, err
	}
	a, err := svc.store.GetAftersale(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := ValidateAftersaleTransition(a.Status, model.AftersaleProcessing); err != nil {
		return nil, err
	}
	record := &model.AftersaleRecord{
		AftersaleID: id, Action: model.AftersaleActionAccept, FromStatus: a.Status, ToStatus: model.AftersaleProcessing,
		Plan: plan, Operator: operator, CreatedAt: now,
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdateAftersaleStatus(ctx, id, a.Status, model.AftersaleProcessing, plan, now); err != nil {
			return err
		}
		return s.CreateAftersaleRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("aftersale accepted", "id", id, "plan", plan)
	return svc.GetAftersale(ctx, id)
}

// RejectAftersale moves a pending_review ticket to rejected with a reason.
func (svc *Service) RejectAftersale(ctx context.Context, id int64, reason, operator string) (*model.AftersaleBundle, error) {
	now := time.Now()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, errs.InvalidArgument("reject reason is required")
	}
	a, err := svc.store.GetAftersale(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := ValidateAftersaleTransition(a.Status, model.AftersaleRejected); err != nil {
		return nil, err
	}
	record := &model.AftersaleRecord{
		AftersaleID: id, Action: model.AftersaleActionReject, FromStatus: a.Status, ToStatus: model.AftersaleRejected,
		Reason: reason, Operator: operator, CreatedAt: now,
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdateAftersaleStatus(ctx, id, a.Status, model.AftersaleRejected, "", now); err != nil {
			return err
		}
		return s.CreateAftersaleRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	return svc.GetAftersale(ctx, id)
}

// CompleteAftersale closes a processing ticket as completed.
func (svc *Service) CompleteAftersale(ctx context.Context, id int64, operator string) (*model.AftersaleBundle, error) {
	now := time.Now()
	a, err := svc.store.GetAftersale(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := ValidateAftersaleTransition(a.Status, model.AftersaleCompleted); err != nil {
		return nil, err
	}
	record := &model.AftersaleRecord{
		AftersaleID: id, Action: model.AftersaleActionComplete, FromStatus: a.Status, ToStatus: model.AftersaleCompleted,
		Operator: operator, CreatedAt: now,
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.UpdateAftersaleStatus(ctx, id, a.Status, model.AftersaleCompleted, "", now); err != nil {
			return err
		}
		return s.CreateAftersaleRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	return svc.GetAftersale(ctx, id)
}

// RefundAftersale records a partial refund for a processing, plan=partial_refund
// ticket. The order-wide cumulative refund total must not exceed the paid amount;
// AddAftersaleRefund enforces this race-safely inside the transaction.
func (svc *Service) RefundAftersale(ctx context.Context, id int64, amount int64, reason, operator string) (*model.AftersaleBundle, error) {
	now := time.Now()
	if amount <= 0 {
		return nil, errs.InvalidArgument("refund amount must be positive")
	}
	a, err := svc.store.GetAftersale(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Status != model.AftersaleProcessing {
		return nil, errs.FailedPrecondition("only a processing aftersale can be refunded")
	}
	if a.Plan != model.AftersalePlanPartialRefund {
		return nil, errs.FailedPrecondition("aftersale plan does not allow refund")
	}
	o, err := svc.store.GetOrder(ctx, a.OrderID)
	if err != nil {
		return nil, err
	}
	if o.PaidAmount <= 0 {
		return nil, errs.FailedPrecondition("order has no paid amount to refund")
	}
	// Pre-check for a friendlier error; the guarded UPDATE is the real cap.
	already, err := svc.store.SumOrderRefunds(ctx, a.OrderID)
	if err != nil {
		return nil, err
	}
	if already+amount > o.PaidAmount {
		return nil, errs.FailedPrecondition("cumulative refund would exceed the order's paid amount")
	}
	record := &model.AftersaleRecord{
		AftersaleID: id, Action: model.AftersaleActionRefund, Amount: amount, Reason: reason,
		Operator: operator, CreatedAt: now,
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.AddAftersaleRefund(ctx, id, a.OrderID, amount, reason, now); err != nil {
			return err
		}
		return s.CreateAftersaleRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("aftersale refund", "id", id, "amount", amount)
	return svc.GetAftersale(ctx, id)
}

// RemakeAftersale creates new production tasks for a processing, plan=remake
// ticket, one per affected aftersale detail. Original order details are never
// modified — only new task rows are inserted. Remake may run at most once.
func (svc *Service) RemakeAftersale(ctx context.Context, id int64, operator string) (*model.AftersaleBundle, error) {
	now := time.Now()
	a, err := svc.store.GetAftersale(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.Status != model.AftersaleProcessing {
		return nil, errs.FailedPrecondition("only a processing aftersale can be remade")
	}
	if a.Plan != model.AftersalePlanRemake {
		return nil, errs.FailedPrecondition("aftersale plan does not allow remake")
	}
	records, err := svc.store.GetAftersaleRecords(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, r := range records {
		if r.Action == model.AftersaleActionRemake {
			return nil, errs.Conflict("remake tasks have already been created for this aftersale")
		}
	}
	details, err := svc.store.GetAftersaleDetails(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(details) == 0 {
		return nil, errs.FailedPrecondition("aftersale has no details to remake")
	}
	tasks := make([]model.ProductionTask, 0, len(details))
	for i := range details {
		tasks = append(tasks, model.ProductionTask{
			OrderID: a.OrderID, DetailID: details[i].OrderDetailID, ProductName: details[i].ProductName,
			Quantity: details[i].Quantity, Status: model.TaskPendingMaking,
		})
	}
	record := &model.AftersaleRecord{
		AftersaleID: id, Action: model.AftersaleActionRemake, Plan: model.AftersalePlanRemake,
		Operator: operator, Note: fmt.Sprintf("created %d remake task(s)", len(tasks)), CreatedAt: now,
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.CreateTasks(ctx, tasks); err != nil {
			return err
		}
		return s.CreateAftersaleRecord(ctx, record)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("aftersale remake", "id", id, "tasks", len(tasks))
	return svc.GetAftersale(ctx, id)
}

func (svc *Service) GetAftersale(ctx context.Context, id int64) (*model.AftersaleBundle, error) {
	a, err := svc.store.GetAftersale(ctx, id)
	if err != nil {
		return nil, err
	}
	details, err := svc.store.GetAftersaleDetails(ctx, id)
	if err != nil {
		return nil, err
	}
	records, err := svc.store.GetAftersaleRecords(ctx, id)
	if err != nil {
		return nil, err
	}
	refunds, err := svc.store.GetAftersaleRefunds(ctx, id)
	if err != nil {
		return nil, err
	}
	return &model.AftersaleBundle{Aftersale: *a, Details: details, Records: records, Refunds: refunds}, nil
}

func (svc *Service) ListAftersales(ctx context.Context, f store.AftersaleFilter) ([]model.Aftersale, int, error) {
	return svc.store.ListAftersales(ctx, f)
}

func (svc *Service) StatsAftersaleRate(ctx context.Context) (*model.AftersaleRateStat, error) {
	return svc.store.StatsAftersaleRate(ctx)
}

func (svc *Service) StatsRefundAmount(ctx context.Context) (*model.RefundStat, error) {
	return svc.store.StatsRefundAmount(ctx)
}

func (svc *Service) StatsProblemProducts(ctx context.Context, limit int) ([]model.ProblemProductStat, error) {
	return svc.store.StatsProblemProducts(ctx, limit)
}
