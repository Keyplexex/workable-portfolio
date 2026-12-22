package product

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/controller/converter"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	productpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/product/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type productService interface {
	Create(context.Context, entity.Product) error
	Get(context.Context, string) (entity.Product, error)
	Update(context.Context, entity.Product) error
	List(context.Context, string, uint32) ([]entity.Product, string)
}

type Controller struct {
	service productService
}

func New(service productService) *Controller {
	return &Controller{service: service}
}

func (c *Controller) CreateProduct(ctx context.Context, request *productpb.CreateProductRequest) (*productpb.CreateProductResponse, error) {
	if !validation.SKU(request.GetSku()) || !validation.Product(request.GetName(), request.GetPrice()) {
		return nil, status.Error(codes.InvalidArgument, "invalid product")
	}
	sku := validation.NormalizeSKU(request.GetSku())
	err := c.service.Create(ctx, entity.Product{SKU: sku, Name: request.GetName(), Price: request.GetPrice(), Active: true})
	if err != nil {
		return nil, converter.Error(err)
	}
	return &productpb.CreateProductResponse{Sku: sku}, nil
}

func (c *Controller) GetProduct(ctx context.Context, request *productpb.GetProductRequest) (*productpb.GetProductResponse, error) {
	if !validation.SKU(request.GetSku()) {
		return nil, status.Error(codes.InvalidArgument, "invalid SKU")
	}
	value, err := c.service.Get(ctx, validation.NormalizeSKU(request.GetSku()))
	if err != nil {
		return nil, converter.Error(err)
	}
	return &productpb.GetProductResponse{Sku: value.SKU, Name: value.Name, Price: value.Price, Active: value.Active}, nil
}

func (c *Controller) ListProducts(ctx context.Context, request *productpb.ListProductsRequest) (*productpb.ListProductsResponse, error) {
	if request.GetAfterSku() != "" && !validation.SKU(request.GetAfterSku()) || request.GetLimit() > validation.MaxPageSize {
		return nil, status.Error(codes.InvalidArgument, "invalid pagination")
	}
	values, next := c.service.List(ctx, validation.NormalizeSKU(request.GetAfterSku()), converter.PageSize(request.GetLimit()))
	products := make([]*productpb.Product, 0, len(values))
	for _, value := range values {
		products = append(products, &productpb.Product{Sku: value.SKU, Name: value.Name, Price: value.Price, Active: value.Active})
	}
	return &productpb.ListProductsResponse{Products: products, NextAfterSku: next}, nil
}

func (c *Controller) UpdateProduct(ctx context.Context, request *productpb.UpdateProductRequest) (*emptypb.Empty, error) {
	if request.Active == nil || !validation.SKU(request.GetSku()) || !validation.Product(request.GetName(), request.GetPrice()) {
		return nil, status.Error(codes.InvalidArgument, "invalid product")
	}
	err := c.service.Update(ctx, entity.Product{SKU: validation.NormalizeSKU(request.GetSku()), Name: request.GetName(), Price: request.GetPrice(), Active: request.GetActive()})
	if err != nil {
		return nil, converter.Error(err)
	}
	return &emptypb.Empty{}, nil
}
