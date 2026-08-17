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
)

// After-sales module (迭代二) status, reason, plan and record-action enums.
const (
	AftersalePendingReview = "pending_review"
	AftersaleProcessing    = "processing"
	AftersaleCompleted     = "completed"
	AftersaleRejected      = "rejected"

	AftersaleReasonShort   = "short"
	AftersaleReasonDamaged = "damaged"
	AftersaleReasonDelay   = "delay"
	AftersaleReasonOther   = "other"

	AftersalePlanRemake        = "remake"
	AftersalePlanPartialRefund = "partial_refund"
	AftersalePlanRecordOnly    = "record_only"

	AftersaleActionApply    = "apply"
	AftersaleActionAccept   = "accept"
	AftersaleActionReject   = "reject"
	AftersaleActionComplete = "complete"
	AftersaleActionRefund   = "refund"
	AftersaleActionRemake   = "remake"
)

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

// Aftersale is the after-sales ticket for a confirmed/completed order. It is
// never soft-deleted (it is an operation history record like the order itself).
type Aftersale struct {
	ID                   int64      `json:"id"`
	Number               string     `json:"number"`
	OrderID              int64      `json:"order_id"`
	OrderNumber          string     `json:"order_number"`
	CustomerID           int64      `json:"customer_id"`
	CustomerName         string     `json:"customer_name"`
	Status               string     `json:"-"`
	Reason               string     `json:"reason"`
	Description          string     `json:"description"`
	Plan                 string     `json:"plan,omitempty"`
	RefundAmount         int64      `json:"refund_amount"`
	Operator             string     `json:"operator,omitempty"`
	HandledAt            *time.Time `json:"handled_at,omitempty"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`
	Version              int        `json:"version"`
	CreatedAt, UpdatedAt time.Time  `json:"-"`
}

// AftersaleDetail snapshots the affected order detail and the problem quantity.
type AftersaleDetail struct {
	ID            int64     `json:"id"`
	AftersaleID   int64     `json:"aftersale_id"`
	OrderDetailID int64     `json:"order_detail_id"`
	ProductID     int64     `json:"product_id"`
	ProductName   string    `json:"product_name"`
	FlowerName    string    `json:"flower_name"`
	UnitPrice     int64     `json:"unit_price"`
	Quantity      int       `json:"quantity"`
	CreatedAt     time.Time `json:"created_at"`
}

// AftersaleRecord is the immutable processing-history log for an aftersale.
type AftersaleRecord struct {
	ID          int64     `json:"id"`
	AftersaleID int64     `json:"aftersale_id"`
	Action      string    `json:"action"`
	FromStatus  string    `json:"from_status,omitempty"`
	ToStatus    string    `json:"to_status,omitempty"`
	Amount      int64     `json:"amount,omitempty"`
	Plan        string    `json:"plan,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	Note        string    `json:"note,omitempty"`
	Operator    string    `json:"operator,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// AftersaleRefund is a single refund ledger entry. A plan=partial_refund
// aftersale may have several; their order-wide sum must not exceed the paid amount.
type AftersaleRefund struct {
	ID          int64     `json:"id"`
	AftersaleID int64     `json:"aftersale_id"`
	OrderID     int64     `json:"order_id"`
	Amount      int64     `json:"amount"`
	Reason      string    `json:"reason,omitempty"`
	Operator    string    `json:"operator,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// AftersaleBundle is the aggregate read model returned by detail/list queries.
type AftersaleBundle struct {
	Aftersale Aftersale         `json:"aftersale"`
	Details   []AftersaleDetail `json:"details"`
	Records   []AftersaleRecord `json:"records"`
	Refunds   []AftersaleRefund `json:"refunds"`
}

// AftersaleRateStat reports the after-sales rate: the share of eligible
// (confirmed/completed) orders that produced at least one aftersale.
type AftersaleRateStat struct {
	EligibleOrders  int     `json:"eligible_orders"`
	AftersaleOrders int     `json:"aftersale_orders"`
	AftersaleCount  int     `json:"aftersale_count"`
	Rate            float64 `json:"rate"`
}

// RefundStat reports the total refunded amount across all aftersales.
type RefundStat struct {
	TotalRefund int64 `json:"total_refund"`
	RefundCount int   `json:"refund_count"`
}

// ProblemProductStat ranks products by after-sales affected quantity.
type ProblemProductStat struct {
	ProductID         int64  `json:"product_id"`
	ProductName       string `json:"product_name"`
	FlowerName        string `json:"flower_name"`
	AftersaleQuantity int    `json:"aftersale_quantity"`
	AftersaleCount    int    `json:"aftersale_count"`
}
