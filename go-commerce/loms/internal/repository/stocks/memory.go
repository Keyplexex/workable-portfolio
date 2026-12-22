package stocks

import (
	"context"
	"sync"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
)

type receipt struct {
	SKU   string
	Count uint64
}

type Repository struct {
	mu       sync.RWMutex
	stock    map[string]uint64
	reserved map[string]uint64
	receipts map[string]receipt
}

func New() *Repository {
	return &Repository{
		stock:    make(map[string]uint64),
		reserved: make(map[string]uint64),
		receipts: make(map[string]receipt),
	}
}

func (r *Repository) Get(_ context.Context, sku string) uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.stock[sku]
}

func (r *Repository) Set(_ context.Context, sku string, count uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if count > validation.MaxStockCount-r.reserved[sku] {
		return entity.ErrState
	}
	r.stock[sku] = count
	return nil
}

func (r *Repository) Receipt(_ context.Context, operationID string) (string, uint64, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	value, exists := r.receipts[operationID]
	return value.SKU, value.Count, exists
}

func (r *Repository) Receive(_ context.Context, operationID, sku string, count uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if previous, exists := r.receipts[operationID]; exists {
		if previous.SKU == sku && previous.Count == count {
			return nil
		}
		return entity.ErrConflict
	}
	current := r.stock[sku]
	used := current + r.reserved[sku]
	if used > validation.MaxStockCount || count > validation.MaxStockCount-used {
		return entity.ErrState
	}
	r.stock[sku] = current + count
	r.receipts[operationID] = receipt{SKU: sku, Count: count}
	return nil
}

func (r *Repository) Reserve(_ context.Context, items []entity.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	requested := make(map[string]uint64, len(items))
	for _, item := range items {
		count := uint64(item.Count)
		if count > validation.MaxStockCount-requested[item.SKU] {
			return entity.ErrStock
		}
		requested[item.SKU] += count
	}
	for sku, count := range requested {
		if r.stock[sku] < count {
			return entity.ErrStock
		}
	}
	for sku, count := range requested {
		r.stock[sku] -= count
		r.reserved[sku] += count
	}
	return nil
}

func (r *Repository) Release(_ context.Context, items []entity.Item) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range items {
		count := uint64(item.Count)
		r.reserved[item.SKU] -= count
		r.stock[item.SKU] += count
	}
}
