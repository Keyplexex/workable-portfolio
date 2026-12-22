package stocks

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
)

type stocksRepository interface {
	Stock(context.Context, string) uint64
	SetStock(context.Context, string, uint64) error
	Receipt(context.Context, string) (string, uint64, bool)
	Receive(context.Context, string, string, uint64) error
}

type productsRepository interface {
	Get(context.Context, string) (entity.Product, error)
}

type Service struct {
	stocks   stocksRepository
	products productsRepository
}

func New(stocks stocksRepository, products productsRepository) *Service {
	return &Service{stocks: stocks, products: products}
}

func (s *Service) Get(ctx context.Context, sku string) (uint64, error) {
	return s.stocks.Stock(ctx, sku), nil
}

func (s *Service) Set(ctx context.Context, sku string, count uint64) error {
	if _, err := s.products.Get(ctx, sku); err != nil {
		return err
	}
	return s.stocks.SetStock(ctx, sku, count)
}

func (s *Service) Receive(ctx context.Context, operationID, sku string, count uint64) error {
	if previousSKU, previousCount, exists := s.stocks.Receipt(ctx, operationID); exists {
		if previousSKU == sku && previousCount == count {
			return nil
		}
		return entity.ErrConflict
	}
	if _, err := s.products.Get(ctx, sku); err != nil {
		return err
	}
	return s.stocks.Receive(ctx, operationID, sku, count)
}
