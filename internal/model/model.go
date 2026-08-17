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

const (
	ReviewPending  = "pending"
	ReviewApproved = "approved"
	ReviewHidden   = "hidden"
	ReviewRejected = "rejected"
)

type Review struct {
	ID                   int64     `json:"id"`
	OrderID              int64     `json:"order_id"`
	OrderNumber          string    `json:"order_number"`
	CustomerID           int64     `json:"customer_id"`
	CustomerName         string    `json:"customer_name"`
	OverallScore         int       `json:"overall_score"`
	Content              string    `json:"content"`
	Images               []string  `json:"images"`
	Status               string    `json:"status"`
	Version              int       `json:"version"`
	CreatedAt, UpdatedAt time.Time `json:"-"`
}

type ReviewDetail struct {
	ID            int64    `json:"id"`
	ReviewID      int64    `json:"review_id"`
	OrderDetailID int64    `json:"order_detail_id"`
	ProductID     int64    `json:"product_id"`
	ProductName   string   `json:"product_name"`
	Score         int      `json:"score"`
	Content       string   `json:"content"`
	Images        []string `json:"images"`
	Tags          []string `json:"tags"`
}

type ReviewReply struct {
	ID, ReviewID int64     `json:"-"`
	Content      string    `json:"content"`
	Operator     string    `json:"operator"`
	CreatedAt    time.Time `json:"created_at"`
}

type ReviewAudit struct {
	ID, ReviewID int64     `json:"-"`
	FromStatus   string    `json:"from_status"`
	ToStatus     string    `json:"to_status"`
	Reason       string    `json:"reason"`
	Operator     string    `json:"operator"`
	CreatedAt    time.Time `json:"created_at"`
}

type ReviewBundle struct {
	Review  Review         `json:"review"`
	Details []ReviewDetail `json:"details"`
	Replies []ReviewReply  `json:"replies"`
	Audits  []ReviewAudit  `json:"audits"`
}

type ProductRatingStat struct {
	ProductID   int64   `json:"product_id"`
	ProductName string  `json:"product_name"`
	Average     float64 `json:"average_score"`
	Count       int     `json:"rating_count"`
}

type RatingDistribution struct {
	Score int `json:"score"`
	Count int `json:"count"`
}

type ReviewTagStat struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type PendingFeedbackStat struct {
	PendingReviews    int `json:"pending_reviews"`
	UnrepliedApproved int `json:"unreplied_approved"`
	Total             int `json:"total"`
}
