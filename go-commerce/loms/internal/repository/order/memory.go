package order

import (
	"context"
	"slices"
	"sync"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
)

type requestKey struct {
	userID    string
	requestID string
}

type Repository struct {
	mu       sync.Mutex
	orders   map[string]entity.Order
	requests map[requestKey]entity.OrderRequest
}

func New() *Repository {
	return &Repository{orders: make(map[string]entity.Order), requests: make(map[requestKey]entity.OrderRequest)}
}

func (r *Repository) Lock() {
	r.mu.Lock()
}

func (r *Repository) Unlock() {
	r.mu.Unlock()
}

func (r *Repository) GetLocked(id string) (entity.Order, bool) {
	order, exists := r.orders[id]
	return cloneOrder(order), exists
}

func (r *Repository) PutLocked(order entity.Order) {
	r.orders[order.ID] = cloneOrder(order)
}

func (r *Repository) RequestLocked(userID, requestID string) (entity.OrderRequest, bool) {
	request, exists := r.requests[requestKey{userID: userID, requestID: requestID}]
	request.Items = append([]entity.Item(nil), request.Items...)
	return request, exists
}

func (r *Repository) PutRequestLocked(userID, requestID string, request entity.OrderRequest) {
	request.Items = append([]entity.Item(nil), request.Items...)
	r.requests[requestKey{userID: userID, requestID: requestID}] = request
}

func (r *Repository) Get(_ context.Context, id string) (entity.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	order, exists := r.orders[id]
	if !exists {
		return entity.Order{}, entity.ErrMissing
	}
	return cloneOrder(order), nil
}

func (r *Repository) List(_ context.Context, userID, after string, limit uint32) ([]entity.Order, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.orders))
	for id, order := range r.orders {
		if order.UserID == userID {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	start := 0
	if after != "" {
		index, exists := slices.BinarySearch(ids, after)
		if !exists {
			return []entity.Order{}, ""
		}
		start = index + 1
	}
	if start >= len(ids) || limit == 0 {
		return []entity.Order{}, ""
	}
	end := min(start+int(limit), len(ids))
	result := make([]entity.Order, 0, end-start)
	for _, id := range ids[start:end] {
		result = append(result, cloneOrder(r.orders[id]))
	}
	next := ""
	if end < len(ids) {
		next = result[len(result)-1].ID
	}
	return result, next
}

func cloneOrder(order entity.Order) entity.Order {
	order.Items = append([]entity.Item(nil), order.Items...)
	order.Payments = append([]entity.Payment(nil), order.Payments...)
	order.History = append([]entity.Transition(nil), order.History...)
	return order
}
