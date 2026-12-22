package order

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/controller/converter"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	lomspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/loms/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type orderService interface {
	Create(context.Context, string, string, []entity.Item) (string, error)
	Get(context.Context, string) (entity.Order, error)
	List(context.Context, string, string, uint32) ([]entity.Order, string)
	Pay(context.Context, string) error
	Cancel(context.Context, string) error
}

type Controller struct {
	service orderService
}

func New(service orderService) *Controller {
	return &Controller{service: service}
}

func (c *Controller) CreateOrder(ctx context.Context, request *lomspb.CreateOrderRequest) (*lomspb.CreateOrderResponse, error) {
	if !validation.UUID(request.GetUserId()) || !validation.UUID(request.GetRequestId()) || len(request.GetItems()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid order")
	}
	items := make([]entity.Item, 0, len(request.GetItems()))
	seen := make(map[string]struct{}, len(request.GetItems()))
	for _, item := range request.GetItems() {
		sku := validation.NormalizeSKU(item.GetSku())
		if !validation.SKU(item.GetSku()) || !validation.ItemCount(item.GetCount()) {
			return nil, status.Error(codes.InvalidArgument, "invalid order item")
		}
		if _, exists := seen[sku]; exists {
			return nil, status.Error(codes.InvalidArgument, "duplicate SKU")
		}
		seen[sku] = struct{}{}
		items = append(items, entity.Item{SKU: sku, Count: item.GetCount()})
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	id, err := c.service.Create(ctx, userID, identity.Normalize(request.GetRequestId()), items)
	if err != nil {
		return nil, converter.Error(err)
	}
	return &lomspb.CreateOrderResponse{OrderId: id}, nil
}

func (c *Controller) GetOrder(ctx context.Context, request *lomspb.GetOrderRequest) (*lomspb.GetOrderResponse, error) {
	if !validation.UUID(request.GetOrderId()) {
		return nil, status.Error(codes.InvalidArgument, "invalid order ID")
	}
	value, err := c.service.Get(ctx, identity.Normalize(request.GetOrderId()))
	if err != nil {
		return nil, converter.Error(err)
	}
	return &lomspb.GetOrderResponse{Order: toProto(value)}, nil
}

func (c *Controller) ListOrders(ctx context.Context, request *lomspb.ListOrdersRequest) (*lomspb.ListOrdersResponse, error) {
	validCursor := request.GetAfterOrderId() == "" || validation.UUID(request.GetAfterOrderId())
	if !validation.UUID(request.GetUserId()) || !validCursor || request.GetLimit() > validation.MaxPageSize {
		return nil, status.Error(codes.InvalidArgument, "invalid pagination")
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	values, next := c.service.List(ctx, userID, identity.Normalize(request.GetAfterOrderId()), converter.PageSize(request.GetLimit()))
	orders := make([]*lomspb.Order, 0, len(values))
	for _, value := range values {
		orders = append(orders, toProto(value))
	}
	return &lomspb.ListOrdersResponse{Orders: orders, NextAfterOrderId: next}, nil
}

func (c *Controller) PayOrder(ctx context.Context, request *lomspb.PayOrderRequest) (*emptypb.Empty, error) {
	if !validation.UUID(request.GetOrderId()) {
		return nil, status.Error(codes.InvalidArgument, "invalid order ID")
	}
	err := c.service.Pay(ctx, identity.Normalize(request.GetOrderId()))
	if err != nil {
		return nil, converter.Error(err)
	}
	return &emptypb.Empty{}, nil
}

func (c *Controller) CancelOrder(ctx context.Context, request *lomspb.CancelOrderRequest) (*emptypb.Empty, error) {
	if !validation.UUID(request.GetOrderId()) {
		return nil, status.Error(codes.InvalidArgument, "invalid order ID")
	}
	err := c.service.Cancel(ctx, identity.Normalize(request.GetOrderId()))
	if err != nil {
		return nil, converter.Error(err)
	}
	return &emptypb.Empty{}, nil
}

func toProto(value entity.Order) *lomspb.Order {
	items := make([]*lomspb.Item, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, &lomspb.Item{Sku: item.SKU, Count: item.Count, Name: item.Name, Price: item.Price})
	}
	payments := make([]*lomspb.Payment, 0, len(value.Payments))
	for _, payment := range value.Payments {
		payments = append(payments, paymentToProto(payment))
	}
	history := make([]*lomspb.OrderTransition, 0, len(value.History))
	for _, transition := range value.History {
		history = append(history, &lomspb.OrderTransition{Status: orderStatus(transition.Status), OccurredAt: timestamppb.New(transition.OccurredAt)})
	}
	var payment *lomspb.Payment
	if len(payments) > 0 {
		payment = payments[len(payments)-1]
	}
	return &lomspb.Order{OrderId: value.ID, UserId: value.UserID, Status: orderStatus(value.Status), Items: items, TotalAmountMinor: value.Total, Currency: value.Currency, Payment: payment, Payments: payments, History: history, CreatedAt: timestamppb.New(value.CreatedAt), UpdatedAt: timestamppb.New(value.UpdatedAt)}
}

func paymentToProto(value entity.Payment) *lomspb.Payment {
	var antifraud *lomspb.Antifraud
	if value.Resolved {
		antifraud = &lomspb.Antifraud{RiskScore: value.RiskScore, ModelVersion: value.ModelVersion, DeclineReason: value.DeclineReason}
	}
	return &lomspb.Payment{PaymentId: value.PaymentID, ExternalId: value.ExternalID, AmountMinor: value.AmountMinor, Currency: value.Currency, Status: paymentStatus(value.Status), Antifraud: antifraud}
}

func orderStatus(value string) lomspb.OrderStatus {
	return map[string]lomspb.OrderStatus{
		"ORDER_STATUS_AWAITING_PAYMENT": lomspb.OrderStatus_ORDER_STATUS_AWAITING_PAYMENT,
		"ORDER_STATUS_PAYMENT_PENDING":  lomspb.OrderStatus_ORDER_STATUS_PAYMENT_PENDING,
		"ORDER_STATUS_PAID":             lomspb.OrderStatus_ORDER_STATUS_PAID,
		"ORDER_STATUS_CANCELLED":        lomspb.OrderStatus_ORDER_STATUS_CANCELLED,
		"ORDER_STATUS_FAILED":           lomspb.OrderStatus_ORDER_STATUS_FAILED,
	}[value]
}

func paymentStatus(value string) lomspb.PaymentStatus {
	return map[string]lomspb.PaymentStatus{
		"PAYMENT_STATUS_PENDING":   lomspb.PaymentStatus_PAYMENT_STATUS_PENDING,
		"PAYMENT_STATUS_SUCCEEDED": lomspb.PaymentStatus_PAYMENT_STATUS_SUCCEEDED,
		"PAYMENT_STATUS_DECLINED":  lomspb.PaymentStatus_PAYMENT_STATUS_DECLINED,
	}[value]
}
