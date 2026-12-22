package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	gatewayauth "github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/authn"
	"github.com/igoroutine-courses/microservices.ecommerce.gateway/internal/httpapi"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	cartpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/cart/api/cart/v1"
	lomspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/loms/v1"
	productpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/product/v1"
	stockspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/stocks/v1"
	notifierpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/notifier/api/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type backend struct {
	cart     cartpb.CartClient
	loms     lomspb.LomsClient
	products productpb.ProductServiceClient
	stocks   stockspb.StocksClient
	notifier notifierpb.NotifierClient
}

const invalidRequest = "invalid request"

type Backend interface {
	Call(context.Context, string, json.RawMessage) (json.RawMessage, error)
}

var _ Backend = (*backend)(nil)

func New(cartAddress, lomsAddress, notifierAddress string) (*backend, func(), error) {
	cartConnection, err := grpc.NewClient(cartAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, err
	}
	lomsConnection, err := grpc.NewClient(lomsAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		cartConnection.Close()
		return nil, nil, err
	}
	notifierConnection, err := grpc.NewClient(notifierAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		cartConnection.Close()
		lomsConnection.Close()
		return nil, nil, err
	}
	closeConnections := func() {
		cartConnection.Close()
		lomsConnection.Close()
		notifierConnection.Close()
	}
	return &backend{
		cart:     cartpb.NewCartClient(cartConnection),
		loms:     lomspb.NewLomsClient(lomsConnection),
		products: productpb.NewProductServiceClient(lomsConnection),
		stocks:   stockspb.NewStocksClient(lomsConnection),
		notifier: notifierpb.NewNotifierClient(notifierConnection),
	}, closeConnections, nil
}

func (b *backend) Call(ctx context.Context, path string, raw json.RawMessage) (json.RawMessage, error) {
	ctx = authn.WithBearer(ctx, gatewayauth.Token(ctx))
	switch path {
	case "/v1/cart/item/add":
		return unary(ctx, raw, &cartpb.AddItemRequest{}, b.cart.AddItem)
	case "/v1/cart/item/set":
		return unary(ctx, raw, &cartpb.SetItemQuantityRequest{}, b.cart.SetItemQuantity)
	case "/v1/cart/item/delete":
		return unary(ctx, raw, &cartpb.DeleteItemRequest{}, b.cart.DeleteItem)
	case "/v1/cart/list":
		return b.listCart(ctx, raw)
	case "/v1/cart/clear":
		return unary(ctx, raw, &cartpb.ClearCartRequest{}, b.cart.ClearCart)
	case "/v1/cart/checkout":
		return unary(ctx, raw, &cartpb.CheckoutCartRequest{}, b.cart.CheckoutCart)
	case "/v1/product/create":
		return unary(ctx, raw, &productpb.CreateProductRequest{}, b.products.CreateProduct)
	case "/v1/product/info":
		return unary(ctx, raw, &productpb.GetProductRequest{}, b.products.GetProduct)
	case "/v1/product/list":
		return unary(ctx, raw, &productpb.ListProductsRequest{}, b.products.ListProducts)
	case "/v1/product/update":
		return unary(ctx, raw, &productpb.UpdateProductRequest{}, b.products.UpdateProduct)
	case "/v1/stock/info":
		return unary(ctx, raw, &stockspb.GetStockRequest{}, b.stocks.GetStock)
	case "/v1/stock/set":
		return unary(ctx, raw, &stockspb.SetStockRequest{}, b.stocks.SetStock)
	case "/v1/stock/receive":
		return unary(ctx, raw, &stockspb.ReceiveStockRequest{}, b.stocks.ReceiveStock)
	case "/v1/order/create":
		return unary(ctx, raw, &lomspb.CreateOrderRequest{}, b.loms.CreateOrder)
	case "/v1/order/info":
		return unary(ctx, raw, &lomspb.GetOrderRequest{}, b.loms.GetOrder)
	case "/v1/order/list":
		return unary(ctx, raw, &lomspb.ListOrdersRequest{}, b.loms.ListOrders)
	case "/v1/order/pay":
		return unary(ctx, raw, &lomspb.PayOrderRequest{}, b.loms.PayOrder)
	case "/v1/order/cancel":
		return unary(ctx, raw, &lomspb.CancelOrderRequest{}, b.loms.CancelOrder)
	case "/v1/notifications/telegram/bind":
		return unary(ctx, raw, &notifierpb.BindTelegramRequest{}, b.notifier.BindTelegram)
	case "/v1/notifications/send":
		if !hasPositiveIntegerSequence(raw) {
			return nil, &httpapi.Error{Code: httpapi.InvalidArgument, Message: invalidRequest}
		}
		return unary(ctx, raw, &notifierpb.OrderStatusChangedNotificationRequest{}, b.notifier.SendOrderStatusChangedNotification)
	default:
		return nil, &httpapi.Error{Code: httpapi.Unimplemented, Message: "operation is not implemented"}
	}
}

func hasPositiveIntegerSequence(raw json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false
	}
	value, ok := fields["sequence"]
	if !ok {
		return false
	}
	value = bytes.TrimSpace(value)
	if len(value) == 0 || value[0] == '0' {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func unary[Request proto.Message, Response proto.Message](ctx context.Context, raw json.RawMessage, request Request, call func(context.Context, Request, ...grpc.CallOption) (Response, error)) (json.RawMessage, error) {
	if err := protojson.Unmarshal(raw, request); err != nil {
		return nil, &httpapi.Error{Code: httpapi.InvalidArgument, Message: invalidRequest}
	}
	response, err := call(ctx, request)
	if err != nil {
		return nil, publicError(err)
	}
	encoded, err := marshal(response)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func (b *backend) listCart(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	request := &cartpb.ListCartRequest{}
	if err := protojson.Unmarshal(raw, request); err != nil {
		return nil, &httpapi.Error{Code: httpapi.InvalidArgument, Message: invalidRequest}
	}
	stream, err := b.cart.ListCart(ctx, request)
	if err != nil {
		return nil, publicError(err)
	}
	var result bytes.Buffer
	for {
		frame, receiveErr := stream.Recv()
		if receiveErr == io.EOF {
			break
		}
		if receiveErr != nil {
			return nil, publicError(receiveErr)
		}
		encoded, marshalErr := marshal(frame)
		if marshalErr != nil {
			return nil, marshalErr
		}
		result.WriteString(`{"result":`)
		result.Write(encoded)
		result.WriteString("}\n")
	}
	return result.Bytes(), nil
}

func marshal(message proto.Message) ([]byte, error) {
	return (protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}).Marshal(message)
}

func publicError(err error) error {
	value, ok := status.FromError(err)
	if !ok {
		return err
	}
	return &httpapi.Error{Code: int(value.Code()), Message: value.Message()}
}
