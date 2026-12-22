package cart

import (
	"context"
	"errors"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	cartpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/cart/api/cart/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type cartService interface {
	Add(context.Context, string, string, uint32) error
	Set(context.Context, string, string, uint32) error
	Delete(context.Context, string, string)
	Clear(context.Context, string)
	List(context.Context, string) ([]entity.Item, uint32, error)
	Checkout(context.Context, string, string) (string, error)
}

type Controller struct {
	service cartService
}

func New(service cartService) *Controller {
	return &Controller{service: service}
}

func (c *Controller) AddItem(ctx context.Context, request *cartpb.AddItemRequest) (*emptypb.Empty, error) {
	if err := validateItem(request.GetUserId(), request.GetSku(), request.GetCount()); err != nil {
		return nil, err
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	err = c.service.Add(ctx, userID, validation.NormalizeSKU(request.GetSku()), request.GetCount())
	return empty(err)
}

func (c *Controller) SetItemQuantity(ctx context.Context, request *cartpb.SetItemQuantityRequest) (*emptypb.Empty, error) {
	if err := validateItem(request.GetUserId(), request.GetSku(), request.GetCount()); err != nil {
		return nil, err
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	err = c.service.Set(ctx, userID, validation.NormalizeSKU(request.GetSku()), request.GetCount())
	return empty(err)
}

func (c *Controller) DeleteItem(ctx context.Context, request *cartpb.DeleteItemRequest) (*emptypb.Empty, error) {
	if !validation.UUID(request.GetUserId()) || !validation.SKU(request.GetSku()) {
		return nil, status.Error(codes.InvalidArgument, "invalid cart item")
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	c.service.Delete(ctx, userID, validation.NormalizeSKU(request.GetSku()))
	return &emptypb.Empty{}, nil
}

func (c *Controller) ClearCart(ctx context.Context, request *cartpb.ClearCartRequest) (*emptypb.Empty, error) {
	if !validation.UUID(request.GetUserId()) {
		return nil, status.Error(codes.InvalidArgument, "invalid user ID")
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	c.service.Clear(ctx, userID)
	return &emptypb.Empty{}, nil
}

func (c *Controller) ListCart(request *cartpb.ListCartRequest, stream cartpb.Cart_ListCartServer) error {
	if !validation.UUID(request.GetUserId()) {
		return status.Error(codes.InvalidArgument, "invalid user ID")
	}
	ctx := stream.Context()
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return err
	}
	items, total, err := c.service.List(ctx, userID)
	if err != nil {
		return convertError(err)
	}
	result := make([]*cartpb.Item, 0, len(items))
	for _, item := range items {
		result = append(result, &cartpb.Item{Sku: item.SKU, Count: item.Count, Name: item.Name, Price: item.Price})
	}
	return stream.Send(&cartpb.ListCartResponse{Items: result, TotalPrice: total})
}

func (c *Controller) CheckoutCart(ctx context.Context, request *cartpb.CheckoutCartRequest) (*cartpb.CheckoutCartResponse, error) {
	if !validation.UUID(request.GetUserId()) || !validation.UUID(request.GetRequestId()) {
		return nil, status.Error(codes.InvalidArgument, "invalid checkout")
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	id, err := c.service.Checkout(ctx, userID, identity.Normalize(request.GetRequestId()))
	if err != nil {
		return nil, convertError(err)
	}
	return &cartpb.CheckoutCartResponse{OrderId: id}, nil
}

func validateItem(userID, sku string, count uint32) error {
	if !validation.UUID(userID) || !validation.SKU(sku) || !validation.ItemCount(count) {
		return status.Error(codes.InvalidArgument, "invalid cart item")
	}
	return nil
}

func empty(err error) (*emptypb.Empty, error) {
	if err != nil {
		return nil, convertError(err)
	}
	return &emptypb.Empty{}, nil
}

func convertError(err error) error {
	if status.Code(err) != codes.Unknown {
		return err
	}
	if errors.Is(err, entity.ErrMissing) {
		return status.Error(codes.NotFound, err.Error())
	}
	if errors.Is(err, entity.ErrConflict) {
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	return status.Error(codes.Internal, "internal error")
}
