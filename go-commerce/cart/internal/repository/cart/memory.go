package cart

import (
	"sync"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
)

type Repository struct {
	mu    sync.Mutex
	carts map[string]map[string]uint32
}

func New() *Repository {
	return &Repository{carts: make(map[string]map[string]uint32)}
}

func (r *Repository) Lock() {
	r.mu.Lock()
}

func (r *Repository) Unlock() {
	r.mu.Unlock()
}

func (r *Repository) ItemsLocked(userID string) []entity.Item {
	items := make([]entity.Item, 0, len(r.carts[userID]))
	for sku, count := range r.carts[userID] {
		items = append(items, entity.Item{SKU: sku, Count: count})
	}
	return items
}

func (r *Repository) CountLocked(userID, sku string) uint32 {
	return r.carts[userID][sku]
}

func (r *Repository) SetLocked(userID, sku string, count uint32) {
	if r.carts[userID] == nil {
		r.carts[userID] = make(map[string]uint32)
	}
	r.carts[userID][sku] = count
}

func (r *Repository) DeleteLocked(userID, sku string) {
	delete(r.carts[userID], sku)
}

func (r *Repository) ClearLocked(userID string) {
	delete(r.carts, userID)
}
