package checkout

import (
	"sync"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
)

type attemptKey struct {
	userID    string
	requestID string
}

type Repository struct {
	mu       sync.Mutex
	attempts map[attemptKey]entity.Checkout
	pending  map[string]string
}

func New() *Repository {
	return &Repository{
		attempts: make(map[attemptKey]entity.Checkout),
		pending:  make(map[string]string),
	}
}

func (r *Repository) Lock() {
	r.mu.Lock()
}

func (r *Repository) Unlock() {
	r.mu.Unlock()
}

func (r *Repository) GetLocked(userID, requestID string) (entity.Checkout, bool) {
	attempt, exists := r.attempts[attemptKey{userID: userID, requestID: requestID}]
	attempt.Items = append([]entity.Item(nil), attempt.Items...)
	return attempt, exists
}

func (r *Repository) PutLocked(userID, requestID string, attempt entity.Checkout) {
	attempt.Items = append([]entity.Item(nil), attempt.Items...)
	r.attempts[attemptKey{userID: userID, requestID: requestID}] = attempt
	if attempt.OrderID == "" {
		r.pending[userID] = requestID
	} else if r.pending[userID] == requestID {
		delete(r.pending, userID)
	}
}

func (r *Repository) PendingLocked(userID string) (string, entity.Checkout, bool) {
	requestID, exists := r.pending[userID]
	if !exists {
		return "", entity.Checkout{}, false
	}
	attempt, exists := r.attempts[attemptKey{userID: userID, requestID: requestID}]
	if !exists || attempt.OrderID != "" {
		delete(r.pending, userID)
		return "", entity.Checkout{}, false
	}
	attempt.Items = append([]entity.Item(nil), attempt.Items...)
	return requestID, attempt, true
}
