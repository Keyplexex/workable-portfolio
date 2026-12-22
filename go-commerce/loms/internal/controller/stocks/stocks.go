package stocks

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/controller/converter"
	stockspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/stocks/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type stocksService interface {
	Get(context.Context, string) (uint64, error)
	Set(context.Context, string, uint64) error
	Receive(context.Context, string, string, uint64) error
}

type Controller struct {
	service stocksService
}

func New(service stocksService) *Controller {
	return &Controller{service: service}
}

func (c *Controller) GetStock(ctx context.Context, request *stockspb.GetStockRequest) (*stockspb.GetStockResponse, error) {
	if !validation.SKU(request.GetSku()) {
		return nil, status.Error(codes.InvalidArgument, "invalid SKU")
	}
	count, err := c.service.Get(ctx, validation.NormalizeSKU(request.GetSku()))
	if err != nil {
		return nil, converter.Error(err)
	}
	return &stockspb.GetStockResponse{Count: count}, nil
}

func (c *Controller) SetStock(ctx context.Context, request *stockspb.SetStockRequest) (*emptypb.Empty, error) {
	if request.Count == nil || !validation.SKU(request.GetSku()) || request.GetCount() > validation.MaxStockCount {
		return nil, status.Error(codes.InvalidArgument, "invalid stock")
	}
	err := c.service.Set(ctx, validation.NormalizeSKU(request.GetSku()), request.GetCount())
	if err != nil {
		return nil, converter.Error(err)
	}
	return &emptypb.Empty{}, nil
}

func (c *Controller) ReceiveStock(ctx context.Context, request *stockspb.ReceiveStockRequest) (*emptypb.Empty, error) {
	if !validation.SKU(request.GetSku()) || !validation.UUID(request.GetOperationId()) || request.GetCount() == 0 || request.GetCount() > validation.MaxStockCount {
		return nil, status.Error(codes.InvalidArgument, "invalid receipt")
	}
	err := c.service.Receive(ctx, identity.Normalize(request.GetOperationId()), validation.NormalizeSKU(request.GetSku()), request.GetCount())
	if err != nil {
		return nil, converter.Error(err)
	}
	return &emptypb.Empty{}, nil
}
