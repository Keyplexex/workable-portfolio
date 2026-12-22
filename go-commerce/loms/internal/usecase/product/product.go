package product

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
)

type repository interface {
	Create(context.Context, entity.Product) error
	Get(context.Context, string) (entity.Product, error)
	Update(context.Context, entity.Product) error
	List(context.Context, string, uint32) ([]entity.Product, string)
}

type Service struct {
	repository repository
}

func New(repository repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) Create(ctx context.Context, product entity.Product) error {
	return s.repository.Create(ctx, product)
}

func (s *Service) Get(ctx context.Context, sku string) (entity.Product, error) {
	return s.repository.Get(ctx, sku)
}

func (s *Service) Update(ctx context.Context, product entity.Product) error {
	return s.repository.Update(ctx, product)
}

func (s *Service) List(ctx context.Context, after string, limit uint32) ([]entity.Product, string) {
	return s.repository.List(ctx, after, limit)
}
