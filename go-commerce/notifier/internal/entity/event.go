package entity

import "errors"

var (
	ErrInvalid     = errors.New("invalid notification")
	ErrUnavailable = errors.New("telegram unavailable")
	ErrDependency  = errors.New("telegram request failed")
	ErrConflict    = errors.New("event payload conflict")
)

type Event struct {
	ID       string
	OrderID  string
	UserID   string
	Sequence int64
	Status   string
}
