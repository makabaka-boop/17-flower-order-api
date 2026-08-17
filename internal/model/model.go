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

// Stock-ledger movement types and reservation lifecycle statuses for the
// flower-material inventory module.
const (
	LedgerStockIn = "stock_in"
	LedgerReserve = "reserve"
	LedgerConsume = "consume"
	LedgerRelease = "release"
	LedgerScrap   = "scrap"
)

const (
	ResvActive   = "active"
	ResvConsumed = "consumed"
	ResvReleased = "released"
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

// PurchaseBatch is a single stock-in event for a flower material. Quantity is
// the original received amount; available+reserved is the on-hand stock still
// owned (available may be reserved for pending tasks or consumed/scrapped).
type PurchaseBatch struct {
	ID                   int64     `json:"id"`
	FlowerID             int64     `json:"flower_id"`
	FlowerName           string    `json:"flower_name"`
	Quantity             int       `json:"quantity"`
	Available            int       `json:"available"`
	Reserved             int       `json:"reserved"`
	UnitCost             int64     `json:"unit_cost"`
	ExpiryDate           time.Time `json:"expiry_date"`
	ReceivedAt           time.Time `json:"received_at"`
	Note                 string    `json:"note"`
	Version              int       `json:"version"`
	CreatedAt, UpdatedAt time.Time `json:"-"`
}

// RecipeItem binds one flower material to a product with the quantity needed
// per single product unit.
type RecipeItem struct {
	ID         int64  `json:"id,omitempty"`
	ProductID  int64  `json:"product_id,omitempty"`
	FlowerID   int64  `json:"flower_id"`
	FlowerName string `json:"flower_name,omitempty"`
	Quantity   int    `json:"quantity"`
}

// StockReservation records flower material reserved against a production task.
type StockReservation struct {
	ID         int64      `json:"id"`
	FlowerID   int64      `json:"flower_id"`
	BatchID    int64      `json:"batch_id"`
	OrderID    int64      `json:"order_id"`
	TaskID     int64      `json:"task_id"`
	Quantity   int        `json:"quantity"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
}

// StockLedger is an immutable inventory movement entry.
type StockLedger struct {
	ID         int64     `json:"id"`
	FlowerID   int64     `json:"flower_id"`
	FlowerName string    `json:"flower_name,omitempty"`
	BatchID    *int64    `json:"batch_id,omitempty"`
	Type       string    `json:"type"`
	Quantity   int       `json:"quantity"`
	RefType    string    `json:"ref_type,omitempty"`
	RefID      int64     `json:"ref_id,omitempty"`
	Note       string    `json:"note,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Scrap is a record of damaged/expired material being written off a batch.
type Scrap struct {
	ID         int64     `json:"id"`
	FlowerID   int64     `json:"flower_id"`
	FlowerName string    `json:"flower_name"`
	BatchID    int64     `json:"batch_id"`
	Quantity   int       `json:"quantity"`
	Reason     string    `json:"reason"`
	Operator   string    `json:"operator"`
	CreatedAt  time.Time `json:"created_at"`
}

// FlowerStock is the aggregated stock view for one flower material.
type FlowerStock struct {
	FlowerID   int64  `json:"flower_id"`
	FlowerName string `json:"flower_name"`
	Unit       string `json:"unit"`
	Available  int    `json:"available"`
	Reserved   int    `json:"reserved"`
	OnHand     int    `json:"on_hand"`
	BatchCount int    `json:"batch_count"`
	IsLow      bool   `json:"is_low"`
}

// ProductMakable reports how many units of a product can be built from the
// current non-expired available stock given its recipe.
type ProductMakable struct {
	ProductID      int64  `json:"product_id"`
	ProductName    string `json:"product_name"`
	HasRecipe      bool   `json:"has_recipe"`
	Makable        int    `json:"makable"`
	LimitingFlower string `json:"limiting_flower,omitempty"`
}

// NearExpiryBatch is a purchase batch close to its expiry date.
type NearExpiryBatch struct {
	PurchaseBatch
	DaysToExpiry int `json:"days_to_expiry"`
}
