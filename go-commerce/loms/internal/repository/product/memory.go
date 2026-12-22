package product

import (
	"context"
	"sort"
	"sync"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
)

type Repository struct {
	mu       sync.RWMutex
	products map[string]entity.Product
}

func New() *Repository {
	return &Repository{products: make(map[string]entity.Product)}
}

func (r *Repository) Create(_ context.Context, product entity.Product) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.products[product.SKU]; exists {
		return entity.ErrDuplicateSKU
	}
	r.products[product.SKU] = product
	return nil
}

func (r *Repository) Get(_ context.Context, sku string) (entity.Product, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	product, exists := r.products[sku]
	if !exists {
		return entity.Product{}, entity.ErrMissing
	}
	return product, nil
}

func (r *Repository) Update(_ context.Context, product entity.Product) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.products[product.SKU]; !exists {
		return entity.ErrMissing
	}
	r.products[product.SKU] = product
	return nil
}

func (r *Repository) List(_ context.Context, after string, limit uint32) ([]entity.Product, string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	keys := make([]string, 0, len(r.products))
	for sku := range r.products {
		if sku > after {
			keys = append(keys, sku)
		}
	}
	sort.Strings(keys)
	more := len(keys) > int(limit)
	if more {
		keys = keys[:limit]
	}
	result := make([]entity.Product, 0, len(keys))
	for _, sku := range keys {
		result = append(result, r.products[sku])
	}
	next := ""
	if more && len(keys) > 0 {
		next = keys[len(keys)-1]
	}
	return result, next
}
