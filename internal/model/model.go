// Package model defines the domain entities and status enums for the
// community flower shop order-fulfillment service. Monetary values are stored
// as the smallest currency unit (cents) using int64.
package model

import "time"

const (
	ProductOnSale       = "on_sale"
	ProductOffShelf     = "off_shelf"
	OrderPending        = "pending"
	OrderConfirmed      = "confirmed"
	OrderCompleted      = "completed"
	OrderCancelled      = "cancelled"
	PayUnpaid           = "unpaid"
	PayPartial          = "partial"
	PayPaid             = "paid"
	TaskPendingMaking   = "pending_making"
	TaskMaking          = "making"
	TaskPendingDelivery = "pending_delivery"
	TaskCompleted       = "completed"
	ActionCreate        = "create"
	ActionConfirm       = "confirm"
	ActionCancel        = "cancel"
	ActionPayment       = "payment"
	ActionStatusChange  = "status_change"

	// Delivery order lifecycle: assigned -> departed -> (delivered | failed).
	// A failed delivery may be reassigned, spawning a fresh "assigned" attempt
	// while the prior attempt is retained as permanent history.
	DeliveryAssigned  = "assigned"
	DeliveryDeparted  = "departed"
	DeliveryDelivered = "delivered"
	DeliveryFailed    = "failed"

	// Delivery trajectory (track) actions, written as an immutable log per
	// state change on a delivery order.
	TrackDispatch = "dispatch"
	TrackReassign = "reassign"
	TrackDepart   = "depart"
	TrackDeliver  = "deliver"
	TrackFail     = "fail"
)

// DeliveryStatusOrder maps a delivery status to its lifecycle position; a
// transition is legal only along assigned->departed->{delivered,failed}.
var DeliveryStatusOrder = map[string]int{
	DeliveryAssigned: 0, DeliveryDeparted: 1, DeliveryDelivered: 2, DeliveryFailed: 2,
}

// TaskStatusOrder maps a task status to its lifecycle position; a transition
// is legal only when the target position is exactly +1.
var TaskStatusOrder = map[string]int{
	TaskPendingMaking: 0, TaskMaking: 1, TaskPendingDelivery: 2, TaskCompleted: 3,
}

type Customer struct {
	ID                   int64      `json:"id"`
	Name                 string     `json:"name"`
	Phone                string     `json:"phone"`
	Address              string     `json:"address"`
	Note                 string     `json:"note"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

type Flower struct {
	ID                   int64      `json:"id"`
	Name                 string     `json:"name"`
	Color                string     `json:"color"`
	Season               string     `json:"season"`
	Unit                 string     `json:"unit"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

type Product struct {
	ID                   int64      `json:"id"`
	Name                 string     `json:"name"`
	FlowerID             int64      `json:"flower_id"`
	FlowerName           string     `json:"flower_name"`
	Price                int64      `json:"price"`
	Status               string     `json:"status"`
	Description          string     `json:"description"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

type Florist struct {
	ID                   int64      `json:"id"`
	Name                 string     `json:"name"`
	Phone                string     `json:"phone"`
	Enabled              bool       `json:"enabled"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

// Order is the aggregate root; it is never soft-deleted.
type Order struct {
	ID                           int64      `json:"id"`
	Number                       string     `json:"number"`
	CustomerID                   int64      `json:"customer_id"`
	CustomerName                 string     `json:"customer_name"`
	FloristID                    *int64     `json:"florist_id,omitempty"`
	FloristName                  string     `json:"florist_name"`
	DeliveryAt                   time.Time  `json:"delivery_at"`
	ProcessStatus, PaymentStatus string     `json:"-"`
	TotalAmount, PaidAmount      int64      `json:"-"`
	CancelReason                 string     `json:"cancel_reason,omitempty"`
	Note                         string     `json:"note,omitempty"`
	ConfirmedAt                  *time.Time `json:"confirmed_at,omitempty"`
	Version                      int        `json:"version"`
	CreatedAt, UpdatedAt         time.Time  `json:"-"`
}

// OrderDetail snapshots product/flower name and unit price at order creation.
type OrderDetail struct {
	ID          int64     `json:"id"`
	OrderID     int64     `json:"order_id"`
	ProductID   int64     `json:"product_id"`
	ProductName string    `json:"product_name"`
	FlowerName  string    `json:"flower_name"`
	UnitPrice   int64     `json:"unit_price"`
	Quantity    int       `json:"quantity"`
	Subtotal    int64     `json:"subtotal"`
	CreatedAt   time.Time `json:"created_at"`
}

// ProductionTask is generated per order detail when an order is confirmed.
type ProductionTask struct {
	ID                   int64      `json:"id"`
	OrderID              int64      `json:"order_id"`
	DetailID             int64      `json:"detail_id"`
	OrderNumber          string     `json:"order_number"`
	ProductName          string     `json:"product_name"`
	Quantity             int        `json:"quantity"`
	FloristID            *int64     `json:"florist_id,omitempty"`
	FloristName          string     `json:"florist_name"`
	Status               string     `json:"status"`
	AssignedAt           *time.Time `json:"assigned_at,omitempty"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

// StatusRecord is an immutable, permanent operation-log entry.
type StatusRecord struct {
	ID         int64     `json:"id"`
	OrderID    int64     `json:"order_id"`
	Action     string    `json:"action"`
	FromStatus string    `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status,omitempty"`
	Amount     int64     `json:"amount,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Note       string    `json:"note,omitempty"`
	Operator   string    `json:"operator,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type OrderBundle struct {
	Order   Order            `json:"order"`
	Details []OrderDetail    `json:"details"`
	Tasks   []ProductionTask `json:"tasks"`
	Records []StatusRecord   `json:"records"`
}

type Page struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

type ListResult[T any] struct {
	Items []T  `json:"items"`
	Page  Page `json:"page"`
}

type ProductStat struct {
	ProductID   int64  `json:"product_id"`
	ProductName string `json:"product_name"`
	FlowerName  string `json:"flower_name"`
	Quantity    int    `json:"quantity"`
	Revenue     int64  `json:"revenue"`
}

type OrderBrief struct {
	ID           int64     `json:"id"`
	Number       string    `json:"number"`
	CustomerName string    `json:"customer_name"`
	TotalAmount  int64     `json:"total_amount"`
	PaidAmount   int64     `json:"paid_amount"`
	Outstanding  int64     `json:"outstanding"`
	DeliveryAt   time.Time `json:"delivery_at"`
}

type OutstandingSummary struct {
	TotalOutstanding int64        `json:"total_outstanding"`
	OrderCount       int          `json:"order_count"`
	Orders           []OrderBrief `json:"orders"`
}

// Courier is a delivery staff member; mirrors the Florist pattern (enabled
// flag, soft-delete, optimistic version).
type Courier struct {
	ID                   int64      `json:"id"`
	Name                 string     `json:"name"`
	Phone                string     `json:"phone"`
	Enabled              bool       `json:"enabled"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

// DeliveryZone groups addresses by comma-separated keywords; a zone "covers"
// an address when any keyword appears as a substring of the address.
type DeliveryZone struct {
	ID                   int64      `json:"id"`
	Name                 string     `json:"name"`
	Keywords             string     `json:"keywords"`
	Description          string     `json:"description"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

// DeliveryOrder is the dispatch ticket for one order. It is never soft-deleted
// (permanent history); each reassigned attempt is a new row while the previous
// failed row is retained. Only one active (assigned/departed) row may exist
// per order, enforced by a partial unique index.
type DeliveryOrder struct {
	ID                   int64      `json:"id"`
	Number               string     `json:"number"`
	OrderID              int64      `json:"order_id"`
	OrderNumber          string     `json:"order_number"`
	CourierID            int64      `json:"courier_id"`
	CourierName          string     `json:"courier_name"`
	ZoneID               *int64     `json:"zone_id,omitempty"`
	ZoneName             string     `json:"zone_name"`
	Address              string     `json:"address"`
	Status               string     `json:"status"`
	EstimatedAt          *time.Time `json:"estimated_at,omitempty"`
	DepartedAt           *time.Time `json:"departed_at,omitempty"`
	DeliveredAt          *time.Time `json:"delivered_at,omitempty"`
	Recipient            string     `json:"recipient,omitempty"`
	SignedAt             *time.Time `json:"signed_at,omitempty"`
	VoucherURL           string     `json:"voucher_url,omitempty"`
	FailReason           string     `json:"fail_reason,omitempty"`
	Note                 string     `json:"note,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

// DeliveryTrack is an immutable trajectory entry recording each state change
// or courier change on a delivery order. Permanent history.
type DeliveryTrack struct {
	ID          int64     `json:"id"`
	DeliveryID  int64     `json:"delivery_id"`
	Action      string    `json:"action"`
	FromStatus  string    `json:"from_status,omitempty"`
	ToStatus    string    `json:"to_status,omitempty"`
	CourierID   *int64    `json:"courier_id,omitempty"`
	CourierName string    `json:"courier_name,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	Note        string    `json:"note,omitempty"`
	Operator    string    `json:"operator,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// DeliveryBundle is the read model for a single delivery order plus its
// immutable trajectory.
type DeliveryBundle struct {
	Delivery DeliveryOrder   `json:"delivery"`
	Tracks   []DeliveryTrack `json:"tracks"`
}

// CourierStat summarizes a courier's delivered volumes.
type CourierStat struct {
	CourierID      int64  `json:"courier_id"`
	CourierName    string `json:"courier_name"`
	TotalDelivered int    `json:"total_delivered"`
	TodayDelivered int    `json:"today_delivered"`
}
