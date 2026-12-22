package entity

import (
	"errors"
	"time"
)

var (
	ErrMissing      = errors.New("not found")
	ErrInvalid      = errors.New("invalid input")
	ErrConflict     = errors.New("idempotency conflict")
	ErrDuplicateSKU = errors.New("SKU already exists")
	ErrState        = errors.New("operation not allowed")
	ErrStock        = errors.New("insufficient stock")
	ErrDeclined     = errors.New("payment declined")
	ErrUnavailable  = errors.New("dependency unavailable")
	ErrDependency   = errors.New("dependency failed")
)

type Product struct {
	SKU    string
	Name   string
	Price  uint32
	Active bool
}

type Item struct {
	SKU   string
	Count uint32
	Name  string
	Price uint32
}

type Payment struct {
	PaymentID     string
	ExternalID    string
	AmountMinor   uint64
	Currency      string
	Status        string
	RiskScore     float64
	ModelVersion  string
	DeclineReason string
	Resolved      bool
}

type Transition struct {
	Status     string
	OccurredAt time.Time
}

type Order struct {
	ID        string
	UserID    string
	Status    string
	Items     []Item
	Total     uint64
	Currency  string
	Payments  []Payment
	History   []Transition
	CreatedAt time.Time
	UpdatedAt time.Time
}

type OrderRequest struct {
	UserID  string
	Items   []Item
	OrderID string
}
