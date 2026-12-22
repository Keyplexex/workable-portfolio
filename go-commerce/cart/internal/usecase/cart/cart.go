package cart

import (
	"context"
	"math"
	"sort"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
)

type cartRepository interface {
	Add(context.Context, string, string, uint32) error
	Set(context.Context, string, string, uint32) error
	Delete(context.Context, string, string) error
	Clear(context.Context, string) error
	Items(context.Context, string) ([]entity.Item, error)
}

type checkoutRepository interface {
	BeginCheckout(context.Context, string, string, []entity.Item) (string, entity.Checkout, error)
	CompleteCheckout(context.Context, string, string, string, string, []entity.Item) error
}

type catalogClient interface {
	Product(context.Context, string) (entity.Item, bool, error)
	Stock(context.Context, string) (uint64, error)
}

type lomsClient interface {
	CreateOrder(context.Context, string, string, []entity.Item) (string, error)
}

type Service struct {
	carts    cartRepository
	attempts checkoutRepository
	catalog  catalogClient
	loms     lomsClient
}

func New(carts cartRepository, attempts checkoutRepository, catalog catalogClient, loms lomsClient) *Service {
	return &Service{carts: carts, attempts: attempts, catalog: catalog, loms: loms}
}

func (s *Service) Add(ctx context.Context, userID, sku string, count uint32) error {
	items, err := s.carts.Items(ctx, userID)
	if err != nil {
		return err
	}
	total := uint64(count)
	for _, item := range items {
		if item.SKU == sku {
			total += uint64(item.Count)
			break
		}
	}
	if total > math.MaxUint32 {
		return entity.ErrConflict
	}
	if err = s.available(ctx, sku, uint32(total)); err != nil {
		return err
	}
	return s.carts.Add(ctx, userID, sku, count)
}

func (s *Service) Set(ctx context.Context, userID, sku string, count uint32) error {
	if err := s.available(ctx, sku, count); err != nil {
		return err
	}
	return s.carts.Set(ctx, userID, sku, count)
}

func (s *Service) Delete(ctx context.Context, userID, sku string) {
	_ = s.carts.Delete(ctx, userID, sku)
}

func (s *Service) Clear(ctx context.Context, userID string) {
	_ = s.carts.Clear(ctx, userID)
}

func (s *Service) List(ctx context.Context, userID string) ([]entity.Item, uint32, error) {
	items, err := s.carts.Items(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].SKU < items[j].SKU })
	var total uint64
	for index := range items {
		product, _, err := s.catalog.Product(ctx, items[index].SKU)
		if err != nil {
			return nil, 0, err
		}
		items[index].Name = product.Name
		items[index].Price = product.Price
		total += uint64(product.Price) * uint64(items[index].Count)
		if total > math.MaxUint32 {
			return nil, 0, entity.ErrConflict
		}
	}
	return items, uint32(total), nil
}

func (s *Service) Checkout(ctx context.Context, userID, requestID string) (string, error) {
	items, err := s.carts.Items(ctx, userID)
	if err != nil {
		return "", err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].SKU < items[j].SKU })
	attemptID, attempt, err := s.attempts.BeginCheckout(ctx, userID, requestID, items)
	if err != nil {
		return "", err
	}
	if attempt.OrderID != "" {
		return attempt.OrderID, nil
	}
	return s.finishCheckout(ctx, userID, attemptID, requestID, attempt, items)
}

func (s *Service) finishCheckout(ctx context.Context, userID, attemptRequestID, responseRequestID string, attempt entity.Checkout, currentItems []entity.Item) (string, error) {
	orderID, err := s.loms.CreateOrder(ctx, userID, attemptRequestID, attempt.Items)
	if err != nil {
		return "", err
	}
	if err = s.attempts.CompleteCheckout(ctx, userID, attemptRequestID, responseRequestID, orderID, currentItems); err != nil {
		return "", err
	}
	return orderID, nil
}

func (s *Service) available(ctx context.Context, sku string, count uint32) error {
	_, active, err := s.catalog.Product(ctx, sku)
	if err != nil {
		return err
	}
	if !active {
		return entity.ErrConflict
	}
	available, err := s.catalog.Stock(ctx, sku)
	if err != nil {
		return err
	}
	if available < uint64(count) {
		return entity.ErrConflict
	}
	return nil
}
