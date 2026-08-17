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

// ---------------- inputs ----------------

type DispatchInput struct {
	CourierID   int64     `json:"courier_id"`
	EstimatedAt time.Time `json:"estimated_at"`
	Note        string    `json:"note"`
	Operator    string    `json:"operator"`
}

type ReassignInput struct {
	CourierID   int64     `json:"courier_id"`
	EstimatedAt time.Time `json:"estimated_at"`
	Note        string    `json:"note"`
	Operator    string    `json:"operator"`
}

type DeliverInput struct {
	Recipient  string    `json:"recipient"`
	SignedAt   time.Time `json:"signed_at"`
	VoucherURL string    `json:"voucher_url"`
	Note       string    `json:"note"`
	Operator   string    `json:"operator"`
}

type FailInput struct {
	Reason   string `json:"reason"`
	Note     string `json:"note"`
	Operator string `json:"operator"`
}

type ActionInput struct {
	Operator string `json:"operator"`
}

// ---------------- courier & zone CRUD ----------------

func (svc *Service) CreateCourier(ctx context.Context, c *model.Courier) (*model.Courier, error) {
	if err := requireName(c.Name, "courier"); err != nil {
		return nil, err
	}
	if err := ValidatePhone(c.Phone); err != nil {
		return nil, err
	}
	if err := svc.store.CreateCourier(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (svc *Service) GetCourier(ctx context.Context, id int64) (*model.Courier, error) {
	return svc.store.GetCourier(ctx, id)
}

func (svc *Service) UpdateCourier(ctx context.Context, c *model.Courier) (*model.Courier, error) {
	if err := requireName(c.Name, "courier"); err != nil {
		return nil, err
	}
	if err := ValidatePhone(c.Phone); err != nil {
		return nil, err
	}
	if err := svc.store.UpdateCourier(ctx, c); err != nil {
		return nil, err
	}
	return svc.store.GetCourier(ctx, c.ID)
}

func (svc *Service) ArchiveCourier(ctx context.Context, id int64) error {
	return svc.store.ArchiveCourier(ctx, id, time.Now())
}

func (svc *Service) ListCouriers(ctx context.Context, f store.PageFilter) ([]model.Courier, int, error) {
	return svc.store.ListCouriers(ctx, f)
}

func (svc *Service) CreateZone(ctx context.Context, z *model.DeliveryZone) (*model.DeliveryZone, error) {
	if err := requireName(z.Name, "zone"); err != nil {
		return nil, err
	}
	if err := svc.store.CreateZone(ctx, z); err != nil {
		return nil, err
	}
	return z, nil
}

func (svc *Service) GetZone(ctx context.Context, id int64) (*model.DeliveryZone, error) {
	return svc.store.GetZone(ctx, id)
}

func (svc *Service) UpdateZone(ctx context.Context, z *model.DeliveryZone) (*model.DeliveryZone, error) {
	if err := requireName(z.Name, "zone"); err != nil {
		return nil, err
	}
	if err := svc.store.UpdateZone(ctx, z); err != nil {
		return nil, err
	}
	return svc.store.GetZone(ctx, z.ID)
}

func (svc *Service) ArchiveZone(ctx context.Context, id int64) error {
	return svc.store.ArchiveZone(ctx, id, time.Now())
}

func (svc *Service) ListZones(ctx context.Context, f store.PageFilter) ([]model.DeliveryZone, int, error) {
	return svc.store.ListZones(ctx, f)
}

// SetCourierZones replaces the set of zones a courier services. Each zone must
// exist and not be archived.
func (svc *Service) SetCourierZones(ctx context.Context, courierID int64, zoneIDs []int64) ([]model.DeliveryZone, error) {
	c, err := svc.store.GetCourier(ctx, courierID)
	if err != nil {
		return nil, err
	}
	if c.ArchivedAt != nil {
		return nil, errs.FailedPrecondition("courier is archived")
	}
	if len(zoneIDs) > 0 {
		zones, err := svc.store.GetZonesByIDs(ctx, zoneIDs)
		if err != nil {
			return nil, err
		}
		for _, id := range zoneIDs {
			z, ok := zones[id]
			if !ok {
				return nil, errs.InvalidArgument(fmt.Sprintf("zone %d not found", id))
			}
			if z.ArchivedAt != nil {
				return nil, errs.FailedPrecondition(fmt.Sprintf("zone %d is archived", id))
			}
		}
	}
	if err := svc.store.SetCourierZones(ctx, courierID, zoneIDs); err != nil {
		return nil, err
	}
	return svc.store.GetCourierZones(ctx, courierID)
}

func (svc *Service) GetCourierZones(ctx context.Context, courierID int64) ([]model.DeliveryZone, error) {
	return svc.store.GetCourierZones(ctx, courierID)
}

// ---------------- delivery lifecycle ----------------

// DispatchOrder creates the active delivery ticket for a delivery-ready order.
// Only an order whose tasks are all at pending_delivery may be dispatched, and
// only when no active delivery already exists for it.
func (svc *Service) DispatchOrder(ctx context.Context, orderID int64, in DispatchInput) (*model.DeliveryBundle, error) {
	now := time.Now()
	if in.CourierID <= 0 {
		return nil, errs.InvalidArgument("courier_id is required")
	}
	o, err := svc.store.GetOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	tasks, err := svc.store.GetOrderTasks(ctx, orderID)
	if err != nil {
		return nil, err
	}
	taskStatuses := make([]string, len(tasks))
	for i, tk := range tasks {
		taskStatuses[i] = tk.Status
	}
	if err := CanDispatchOrder(o.ProcessStatus, taskStatuses); err != nil {
		return nil, err
	}
	// An active delivery already exists -> reject before touching the courier.
	if existing, lerr := svc.store.GetActiveDeliveryByOrder(ctx, orderID); lerr == nil && existing != nil {
		return nil, errs.Conflict("an active delivery already exists for this order")
	} else if lerr != nil && !errs.Is(lerr, errs.CodeNotFound) {
		return nil, lerr
	}
	courier, zone, address, err := svc.resolveCourierAndZone(ctx, in.CourierID, o.CustomerID)
	if err != nil {
		return nil, err
	}
	if err := ValidateEstimatedDelivery(in.EstimatedAt, now); err != nil {
		return nil, err
	}
	number, err := svc.store.NextDeliveryNumber(ctx, now)
	if err != nil {
		return nil, err
	}
	d := &model.DeliveryOrder{
		Number: number, OrderID: orderID, CourierID: courier.ID, CourierName: courier.Name,
		Address: address, Status: model.DeliveryAssigned, EstimatedAt: ptrIfTime(in.EstimatedAt), Note: in.Note,
	}
	if zone != nil {
		d.ZoneID = &zone.ID
		d.ZoneName = zone.Name
	}
	track := &model.DeliveryTrack{
		Action: model.TrackDispatch, ToStatus: model.DeliveryAssigned,
		CourierID: &courier.ID, CourierName: courier.Name, Operator: in.Operator,
		Note: "delivery dispatched", CreatedAt: now,
	}
	if err := svc.store.CreateDelivery(ctx, d, track); err != nil {
		return nil, err
	}
	svc.log.Info("delivery dispatched", "id", d.ID, "number", d.Number, "order", orderID, "courier", courier.ID)
	return svc.GetDelivery(ctx, d.ID)
}

// ReassignDelivery changes the courier handling a delivery. An assigned (not
// yet departed) delivery is updated in place; a failed delivery spawns a fresh
// "assigned" attempt while the failed row is retained as history.
func (svc *Service) ReassignDelivery(ctx context.Context, deliveryID int64, in ReassignInput) (*model.DeliveryBundle, error) {
	now := time.Now()
	if in.CourierID <= 0 {
		return nil, errs.InvalidArgument("courier_id is required")
	}
	d, err := svc.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return nil, err
	}
	if err := CanReassignDelivery(d.Status); err != nil {
		return nil, err
	}
	o, err := svc.store.GetOrder(ctx, d.OrderID)
	if err != nil {
		return nil, err
	}
	if o.ProcessStatus == model.OrderCancelled {
		return nil, errs.FailedPrecondition("cannot reassign delivery for a cancelled order")
	}
	if o.ProcessStatus == model.OrderCompleted {
		return nil, errs.FailedPrecondition("cannot reassign delivery for a completed order")
	}
	courier, zone, address, err := svc.resolveCourierAndZone(ctx, in.CourierID, o.CustomerID)
	if err != nil {
		return nil, err
	}
	estimatedAt := d.EstimatedAt
	if !in.EstimatedAt.IsZero() {
		if err := ValidateEstimatedDelivery(in.EstimatedAt, now); err != nil {
			return nil, err
		}
		estimatedAt = ptrIfTime(in.EstimatedAt)
	}

	if d.Status == model.DeliveryAssigned {
		// Refresh the courier plus the reassign-able snapshot (zone, address,
		// estimated_at, note) in place; the row stays the single active ticket.
		upd := *d
		upd.CourierID = courier.ID
		upd.CourierName = courier.Name
		upd.Address = address
		upd.EstimatedAt = estimatedAt
		upd.Note = in.Note
		if zone != nil {
			upd.ZoneID = &zone.ID
			upd.ZoneName = zone.Name
		} else {
			upd.ZoneID = nil
			upd.ZoneName = ""
		}
		err = svc.store.Tx(ctx, func(s store.Store) error {
			if err := s.UpdateDeliveryCourier(ctx, &upd, now); err != nil {
				return err
			}
			track := &model.DeliveryTrack{
				DeliveryID: deliveryID, Action: model.TrackReassign,
				FromStatus: model.DeliveryAssigned, ToStatus: model.DeliveryAssigned,
				CourierID: &courier.ID, CourierName: courier.Name, Note: in.Note,
				Operator: in.Operator, CreatedAt: now,
			}
			return s.CreateDeliveryTrack(ctx, track)
		})
		if err != nil {
			return nil, err
		}
		svc.log.Info("delivery reassigned", "id", deliveryID, "courier", courier.ID)
		return svc.GetDelivery(ctx, deliveryID)
	}

	// Failed -> spawn a fresh attempt as a new active delivery order.
	number, err := svc.store.NextDeliveryNumber(ctx, now)
	if err != nil {
		return nil, err
	}
	fresh := &model.DeliveryOrder{
		Number: number, OrderID: d.OrderID, CourierID: courier.ID, CourierName: courier.Name,
		Address: address, Status: model.DeliveryAssigned, EstimatedAt: estimatedAt, Note: in.Note,
	}
	if zone != nil {
		fresh.ZoneID = &zone.ID
		fresh.ZoneName = zone.Name
	}
	track := &model.DeliveryTrack{
		Action: model.TrackReassign, ToStatus: model.DeliveryAssigned,
		CourierID: &courier.ID, CourierName: courier.Name, Operator: in.Operator,
		Note: "reassigned after failure", CreatedAt: now,
	}
	if err := svc.store.CreateDelivery(ctx, fresh, track); err != nil {
		return nil, err
	}
	svc.log.Info("delivery re-dispatched after failure", "id", fresh.ID, "prev", deliveryID, "courier", courier.ID)
	return svc.GetDelivery(ctx, fresh.ID)
}

// DepartDelivery marks an assigned delivery as in transit. The estimated
// delivery time must not be earlier than the departure time.
func (svc *Service) DepartDelivery(ctx context.Context, deliveryID int64, operator string) (*model.DeliveryBundle, error) {
	now := time.Now()
	d, err := svc.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return nil, err
	}
	if err := ValidateDeliveryTransition(d.Status, model.DeliveryDeparted); err != nil {
		return nil, err
	}
	if d.EstimatedAt != nil {
		if err := ValidateEstimatedDelivery(*d.EstimatedAt, now); err != nil {
			return nil, err
		}
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.DepartDelivery(ctx, deliveryID, now); err != nil {
			return err
		}
		track := &model.DeliveryTrack{
			DeliveryID: deliveryID, Action: model.TrackDepart,
			FromStatus: model.DeliveryAssigned, ToStatus: model.DeliveryDeparted,
			CourierID: &d.CourierID, CourierName: d.CourierName, Operator: operator,
			Note: "delivery departed", CreatedAt: now,
		}
		return s.CreateDeliveryTrack(ctx, track)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("delivery departed", "id", deliveryID)
	return svc.GetDelivery(ctx, deliveryID)
}

// DeliverDelivery records successful delivery (signatory, sign-off time,
// external voucher) and synchronously completes the original order and its
// production tasks inside one transaction.
func (svc *Service) DeliverDelivery(ctx context.Context, deliveryID int64, in DeliverInput) (*model.DeliveryBundle, error) {
	now := time.Now()
	if strings.TrimSpace(in.Recipient) == "" {
		return nil, errs.InvalidArgument("recipient (signatory) is required")
	}
	if strings.TrimSpace(in.VoucherURL) == "" {
		return nil, errs.InvalidArgument("voucher_url is required")
	}
	signedAt := now
	if !in.SignedAt.IsZero() {
		if in.SignedAt.After(now.Add(time.Minute)) {
			return nil, errs.InvalidArgument("signed_at must not be in the future")
		}
		signedAt = in.SignedAt
	}
	d, err := svc.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return nil, err
	}
	if err := ValidateDeliveryTransition(d.Status, model.DeliveryDelivered); err != nil {
		return nil, err
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.DeliverDelivery(ctx, deliveryID, in.Recipient, in.VoucherURL, signedAt, now); err != nil {
			return err
		}
		if err := svc.completeOrderForDelivery(ctx, s, d.OrderID, in.Operator, now); err != nil {
			return err
		}
		track := &model.DeliveryTrack{
			DeliveryID: deliveryID, Action: model.TrackDeliver,
			FromStatus: model.DeliveryDeparted, ToStatus: model.DeliveryDelivered,
			CourierID: &d.CourierID, CourierName: d.CourierName, Note: in.Note,
			Operator: in.Operator, CreatedAt: now,
		}
		return s.CreateDeliveryTrack(ctx, track)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("delivery delivered", "id", deliveryID, "order", d.OrderID, "recipient", in.Recipient)
	return svc.GetDelivery(ctx, deliveryID)
}

// FailDelivery records a delivery failure. A reason is mandatory; the order and
// its tasks are left untouched so the delivery may be reassigned and retried.
func (svc *Service) FailDelivery(ctx context.Context, deliveryID int64, in FailInput) (*model.DeliveryBundle, error) {
	now := time.Now()
	if strings.TrimSpace(in.Reason) == "" {
		return nil, errs.InvalidArgument("fail reason is required")
	}
	d, err := svc.store.GetDelivery(ctx, deliveryID)
	if err != nil {
		return nil, err
	}
	if err := ValidateDeliveryTransition(d.Status, model.DeliveryFailed); err != nil {
		return nil, err
	}
	err = svc.store.Tx(ctx, func(s store.Store) error {
		if err := s.FailDelivery(ctx, deliveryID, in.Reason, now); err != nil {
			return err
		}
		track := &model.DeliveryTrack{
			DeliveryID: deliveryID, Action: model.TrackFail,
			FromStatus: d.Status, ToStatus: model.DeliveryFailed,
			CourierID: &d.CourierID, CourierName: d.CourierName, Reason: in.Reason,
			Note: in.Note, Operator: in.Operator, CreatedAt: now,
		}
		return s.CreateDeliveryTrack(ctx, track)
	})
	if err != nil {
		return nil, err
	}
	svc.log.Info("delivery failed", "id", deliveryID, "reason", in.Reason)
	return svc.GetDelivery(ctx, deliveryID)
}

// completeOrderForDelivery marks every pending_delivery task of the order as
// completed and advances the order from confirmed to completed, writing a
// status record. Runs on the tx-bound store so it is atomic with the delivery
// update.
func (svc *Service) completeOrderForDelivery(ctx context.Context, s store.Store, orderID int64, operator string, now time.Time) error {
	tasks, err := s.GetOrderTasks(ctx, orderID)
	if err != nil {
		return err
	}
	if len(tasks) == 0 {
		return errs.FailedPrecondition("order has no production tasks to complete")
	}
	for _, tk := range tasks {
		if tk.Status != model.TaskPendingDelivery {
			return errs.FailedPrecondition("all production tasks must be at pending_delivery before delivery completion")
		}
	}
	moved, err := s.SetOrderTasksCompleted(ctx, orderID, now)
	if err != nil {
		return err
	}
	if moved != len(tasks) {
		return errs.Conflict("production tasks changed state during delivery completion")
	}
	o, err := s.GetOrder(ctx, orderID)
	if err != nil {
		return err
	}
	if o.ProcessStatus != model.OrderConfirmed {
		return errs.FailedPrecondition("order is not in the confirmed status")
	}
	if err := s.UpdateOrderStatus(ctx, orderID, model.OrderConfirmed, model.OrderCompleted, nil); err != nil {
		return err
	}
	return s.CreateStatusRecord(ctx, &model.StatusRecord{
		Action: model.ActionStatusChange, OrderID: orderID, FromStatus: model.OrderConfirmed,
		ToStatus: model.OrderCompleted, Operator: operator,
		Note: "completed on delivery", CreatedAt: now,
	})
}

// resolveCourierAndZone loads the courier, verifies it is enabled and not
// archived, confirms its service zones cover the order's customer address, and
// returns the matching zone snapshot plus the address.
func (svc *Service) resolveCourierAndZone(ctx context.Context, courierID, customerID int64) (*model.Courier, *model.DeliveryZone, string, error) {
	courier, err := svc.store.GetCourier(ctx, courierID)
	if err != nil {
		return nil, nil, "", err
	}
	if !IsCourierUsable(courier) {
		if courier.ArchivedAt != nil {
			return nil, nil, "", errs.FailedPrecondition("courier is archived")
		}
		return nil, nil, "", errs.FailedPrecondition("courier is not enabled")
	}
	cust, err := svc.store.GetCustomer(ctx, customerID)
	if err != nil {
		return nil, nil, "", err
	}
	if cust.ArchivedAt != nil {
		return nil, nil, "", errs.FailedPrecondition("customer is archived")
	}
	zones, err := svc.store.GetCourierZones(ctx, courierID)
	if err != nil {
		return nil, nil, "", err
	}
	zone, ok := CourierCoversAddress(zones, cust.Address)
	if !ok {
		return nil, nil, "", errs.FailedPrecondition("courier service zones do not cover the order address")
	}
	return courier, zone, cust.Address, nil
}

// ---------------- reads ----------------

func (svc *Service) GetDelivery(ctx context.Context, id int64) (*model.DeliveryBundle, error) {
	d, err := svc.store.GetDelivery(ctx, id)
	if err != nil {
		return nil, err
	}
	tracks, err := svc.store.ListDeliveryTracks(ctx, id)
	if err != nil {
		return nil, err
	}
	if tracks == nil {
		tracks = []model.DeliveryTrack{}
	}
	return &model.DeliveryBundle{Delivery: *d, Tracks: tracks}, nil
}

func (svc *Service) ListDeliveries(ctx context.Context, f store.DeliveryFilter) ([]model.DeliveryOrder, int, error) {
	return svc.store.ListDeliveries(ctx, f)
}

// GetOrderDelivery returns the latest delivery for an order (active or
// historical), with its full trajectory.
func (svc *Service) GetOrderDelivery(ctx context.Context, orderID int64) (*model.DeliveryBundle, error) {
	d, err := svc.store.GetLatestDeliveryByOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	tracks, err := svc.store.ListDeliveryTracks(ctx, d.ID)
	if err != nil {
		return nil, err
	}
	if tracks == nil {
		tracks = []model.DeliveryTrack{}
	}
	return &model.DeliveryBundle{Delivery: *d, Tracks: tracks}, nil
}

func (svc *Service) ListDeliveryTracks(ctx context.Context, deliveryID int64) ([]model.DeliveryTrack, error) {
	return svc.store.ListDeliveryTracks(ctx, deliveryID)
}

// ---------------- stats ----------------

func (svc *Service) StatsTodayDeliveries(ctx context.Context) ([]model.DeliveryOrder, error) {
	return svc.store.StatsTodayDeliveries(ctx)
}

func (svc *Service) StatsOverdueDeliveries(ctx context.Context) ([]model.DeliveryOrder, error) {
	return svc.store.StatsOverdueDeliveries(ctx)
}

func (svc *Service) StatsCourierCompletions(ctx context.Context) ([]model.CourierStat, error) {
	return svc.store.StatsCourierCompletions(ctx)
}

// ptrIfTime returns a pointer to t when t is non-zero, else nil.
func ptrIfTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	tt := t
	return &tt
}
