package entity

import "errors"

var (
	ErrInvalid  = errors.New("invalid input")
	ErrMissing  = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

type Item struct {
	SKU   string
	Count uint32
	Name  string
	Price uint32
}

type Checkout struct {
	UserID  string
	Items   []Item
	OrderID string
}
