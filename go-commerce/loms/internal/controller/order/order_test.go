package order

import (
	"context"
	"testing"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	lomspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/loms/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeOrders struct {
	createID  string
	createErr error
	order     entity.Order
	getErr    error
	list      []entity.Order
	next      string
	payErr    error
	cancelErr error

	lastUser, lastRequest string
	lastItems             []entity.Item
}

func (f *fakeOrders) Create(_ context.Context, user, request string, items []entity.Item) (string, error) {
	f.lastUser, f.lastRequest, f.lastItems = user, request, items
	return f.createID, f.createErr
}
func (f *fakeOrders) Get(context.Context, string) (entity.Order, error) {
	return f.order, f.getErr
}
func (f *fakeOrders) List(context.Context, string, string, uint32) ([]entity.Order, string) {
	return f.list, f.next
}
func (f *fakeOrders) Pay(context.Context, string) error    { return f.payErr }
func (f *fakeOrders) Cancel(context.Context, string) error { return f.cancelErr }

func newUUID() string { return identity.New() }

func TestCreateOrder(t *testing.T) {
	user, request := newUUID(), newUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	t.Run("ok", func(t *testing.T) {
		f := &fakeOrders{createID: "oid"}
		c := New(f)
		resp, err := c.CreateOrder(ctx, &lomspb.CreateOrderRequest{
			UserId: user, RequestId: request,
			Items: []*lomspb.CreateOrderItem{{Sku: "abc", Count: 2}},
		})
		require.NoError(t, err)
		require.Equal(t, "oid", resp.GetOrderId())
		require.Equal(t, "ABC", f.lastItems[0].SKU)
	})

	t.Run("invalid user", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.CreateOrder(ctx, &lomspb.CreateOrderRequest{UserId: "bad", RequestId: request, Items: []*lomspb.CreateOrderItem{{Sku: "a", Count: 1}}})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("no items", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.CreateOrder(ctx, &lomspb.CreateOrderRequest{UserId: user, RequestId: request})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("bad item", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.CreateOrder(ctx, &lomspb.CreateOrderRequest{UserId: user, RequestId: request, Items: []*lomspb.CreateOrderItem{{Sku: "a", Count: 0}}})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("duplicate sku", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.CreateOrder(ctx, &lomspb.CreateOrderRequest{UserId: user, RequestId: request, Items: []*lomspb.CreateOrderItem{{Sku: "a", Count: 1}, {Sku: "A", Count: 1}}})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("service error", func(t *testing.T) {
		c := New(&fakeOrders{createErr: entity.ErrStock})
		_, err := c.CreateOrder(ctx, &lomspb.CreateOrderRequest{UserId: user, RequestId: request, Items: []*lomspb.CreateOrderItem{{Sku: "a", Count: 1}}})
		require.Equal(t, codes.FailedPrecondition, status.Code(err))
	})
}

func TestGetOrder(t *testing.T) {
	ctx := context.Background()
	id := newUUID()

	t.Run("ok", func(t *testing.T) {
		now := time.Now().UTC()
		f := &fakeOrders{order: entity.Order{
			ID: id, UserID: "u", Status: "ORDER_STATUS_PAID", Total: 100, Currency: "RUB",
			Items:    []entity.Item{{SKU: "A", Count: 1, Name: "A", Price: 100}},
			Payments: []entity.Payment{{ExternalID: "ext", Status: "PAYMENT_STATUS_SUCCEEDED", Resolved: true, RiskScore: 0.1}},
			History:  []entity.Transition{{Status: "ORDER_STATUS_AWAITING_PAYMENT", OccurredAt: now}, {Status: "ORDER_STATUS_PAID", OccurredAt: now}},
		}}
		c := New(f)
		resp, err := c.GetOrder(ctx, &lomspb.GetOrderRequest{OrderId: id})
		require.NoError(t, err)
		require.Equal(t, lomspb.OrderStatus_ORDER_STATUS_PAID, resp.GetOrder().GetStatus())
		require.Len(t, resp.GetOrder().GetItems(), 1)
		require.NotNil(t, resp.GetOrder().GetPayment())
		require.Len(t, resp.GetOrder().GetHistory(), 2)
	})

	t.Run("invalid id", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.GetOrder(ctx, &lomspb.GetOrderRequest{OrderId: "bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("not found", func(t *testing.T) {
		c := New(&fakeOrders{getErr: entity.ErrMissing})
		_, err := c.GetOrder(ctx, &lomspb.GetOrderRequest{OrderId: id})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestListOrders(t *testing.T) {
	user := newUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	t.Run("ok", func(t *testing.T) {
		f := &fakeOrders{list: []entity.Order{{ID: newUUID(), Status: "ORDER_STATUS_AWAITING_PAYMENT"}}, next: "nxt"}
		c := New(f)
		resp, err := c.ListOrders(ctx, &lomspb.ListOrdersRequest{UserId: user, Limit: 10})
		require.NoError(t, err)
		require.Len(t, resp.GetOrders(), 1)
		require.Equal(t, "nxt", resp.GetNextAfterOrderId())
	})

	t.Run("invalid user", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.ListOrders(ctx, &lomspb.ListOrdersRequest{UserId: "bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("invalid cursor", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.ListOrders(ctx, &lomspb.ListOrdersRequest{UserId: user, AfterOrderId: "bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("limit too big", func(t *testing.T) {
		c := New(&fakeOrders{})
		_, err := c.ListOrders(ctx, &lomspb.ListOrdersRequest{UserId: user, Limit: 10000})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
}

func TestPayOrder(t *testing.T) {
	ctx := context.Background()
	id := newUUID()

	t.Run("ok", func(t *testing.T) {
		_, err := New(&fakeOrders{}).PayOrder(ctx, &lomspb.PayOrderRequest{OrderId: id})
		require.NoError(t, err)
	})
	t.Run("invalid", func(t *testing.T) {
		_, err := New(&fakeOrders{}).PayOrder(ctx, &lomspb.PayOrderRequest{OrderId: "bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("error", func(t *testing.T) {
		_, err := New(&fakeOrders{payErr: entity.ErrState}).PayOrder(ctx, &lomspb.PayOrderRequest{OrderId: id})
		require.Equal(t, codes.FailedPrecondition, status.Code(err))
	})
}

func TestCancelOrder(t *testing.T) {
	ctx := context.Background()
	id := newUUID()

	t.Run("ok", func(t *testing.T) {
		_, err := New(&fakeOrders{}).CancelOrder(ctx, &lomspb.CancelOrderRequest{OrderId: id})
		require.NoError(t, err)
	})
	t.Run("invalid", func(t *testing.T) {
		_, err := New(&fakeOrders{}).CancelOrder(ctx, &lomspb.CancelOrderRequest{OrderId: "bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("error", func(t *testing.T) {
		_, err := New(&fakeOrders{cancelErr: entity.ErrMissing}).CancelOrder(ctx, &lomspb.CancelOrderRequest{OrderId: id})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}
