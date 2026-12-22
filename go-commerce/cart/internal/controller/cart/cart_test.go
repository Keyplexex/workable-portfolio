package cart

import (
	"context"
	"errors"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	cartpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/cart/api/cart/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var errBoom = errors.New("boom")

type fakeService struct {
	addErr      error
	setErr      error
	listItems   []entity.Item
	listTotal   uint32
	listErr     error
	checkoutID  string
	checkoutErr error

	deleteCalled bool
	clearCalled  bool
}

func (f *fakeService) Add(_ context.Context, _, _ string, _ uint32) error { return f.addErr }
func (f *fakeService) Set(_ context.Context, _, _ string, _ uint32) error { return f.setErr }
func (f *fakeService) Delete(_ context.Context, _, _ string)              { f.deleteCalled = true }
func (f *fakeService) Clear(_ context.Context, _ string)                  { f.clearCalled = true }
func (f *fakeService) List(_ context.Context, _ string) ([]entity.Item, uint32, error) {
	return f.listItems, f.listTotal, f.listErr
}
func (f *fakeService) Checkout(_ context.Context, _, _ string) (string, error) {
	return f.checkoutID, f.checkoutErr
}

type fakeStream struct {
	grpc.ServerStream
	ctx  context.Context
	sent *cartpb.ListCartResponse
	err  error
}

func (s *fakeStream) Context() context.Context { return s.ctx }
func (s *fakeStream) Send(r *cartpb.ListCartResponse) error {
	s.sent = r
	return s.err
}

func validUUID() string { return identity.New() }

func codeOf(t *testing.T, err error) codes.Code {
	t.Helper()
	require.Error(t, err)
	return status.Code(err)
}

func TestAddItem(t *testing.T) {
	user := validUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	c := New(&fakeService{})
	_, err := c.AddItem(ctx, &cartpb.AddItemRequest{UserId: "bad", Sku: "A", Count: 1})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	_, err = c.AddItem(ctx, &cartpb.AddItemRequest{UserId: user, Sku: "A", Count: 0})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	_, err = c.AddItem(ctx, &cartpb.AddItemRequest{UserId: user, Sku: "A", Count: 2})
	require.NoError(t, err)

	c = New(&fakeService{addErr: entity.ErrConflict})
	_, err = c.AddItem(ctx, &cartpb.AddItemRequest{UserId: user, Sku: "A", Count: 2})
	require.Equal(t, codes.FailedPrecondition, codeOf(t, err))

	c = New(&fakeService{addErr: errBoom})
	_, err = c.AddItem(ctx, &cartpb.AddItemRequest{UserId: user, Sku: "A", Count: 2})
	require.Equal(t, codes.Internal, codeOf(t, err))
}

func TestSetItemQuantity(t *testing.T) {
	user := validUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	c := New(&fakeService{})
	_, err := c.SetItemQuantity(ctx, &cartpb.SetItemQuantityRequest{UserId: "bad", Sku: "A", Count: 1})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	_, err = c.SetItemQuantity(ctx, &cartpb.SetItemQuantityRequest{UserId: user, Sku: "A", Count: 3})
	require.NoError(t, err)

	c = New(&fakeService{setErr: entity.ErrMissing})
	_, err = c.SetItemQuantity(ctx, &cartpb.SetItemQuantityRequest{UserId: user, Sku: "A", Count: 3})
	require.Equal(t, codes.NotFound, codeOf(t, err))
}

func TestDeleteItem(t *testing.T) {
	user := validUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	c := New(&fakeService{})
	_, err := c.DeleteItem(ctx, &cartpb.DeleteItemRequest{UserId: "bad", Sku: "A"})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	svc := &fakeService{}
	c = New(svc)
	_, err = c.DeleteItem(ctx, &cartpb.DeleteItemRequest{UserId: user, Sku: "A"})
	require.NoError(t, err)
	require.True(t, svc.deleteCalled)
}

func TestClearCart(t *testing.T) {
	user := validUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	c := New(&fakeService{})
	_, err := c.ClearCart(ctx, &cartpb.ClearCartRequest{UserId: "bad"})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	svc := &fakeService{}
	c = New(svc)
	_, err = c.ClearCart(ctx, &cartpb.ClearCartRequest{UserId: user})
	require.NoError(t, err)
	require.True(t, svc.clearCalled)
}

func TestListCart(t *testing.T) {
	user := validUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")

	c := New(&fakeService{})
	err := c.ListCart(&cartpb.ListCartRequest{UserId: "bad"}, &fakeStream{ctx: ctx})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	c = New(&fakeService{listErr: entity.ErrConflict})
	err = c.ListCart(&cartpb.ListCartRequest{UserId: user}, &fakeStream{ctx: ctx})
	require.Equal(t, codes.FailedPrecondition, codeOf(t, err))

	svc := &fakeService{listItems: []entity.Item{{SKU: "A", Count: 2, Name: "n", Price: 5}}, listTotal: 10}
	c = New(svc)
	stream := &fakeStream{ctx: ctx}
	err = c.ListCart(&cartpb.ListCartRequest{UserId: user}, stream)
	require.NoError(t, err)
	require.NotNil(t, stream.sent)
	require.Len(t, stream.sent.GetItems(), 1)
	require.Equal(t, uint32(10), stream.sent.GetTotalPrice())
	require.Equal(t, "A", stream.sent.GetItems()[0].GetSku())
}

func TestCheckoutCart(t *testing.T) {
	user := validUUID()
	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: user, Roles: []string{authn.Customer}}, "")
	req := validUUID()

	c := New(&fakeService{})
	_, err := c.CheckoutCart(ctx, &cartpb.CheckoutCartRequest{UserId: "bad", RequestId: req})
	require.Equal(t, codes.InvalidArgument, codeOf(t, err))

	c = New(&fakeService{checkoutErr: entity.ErrMissing})
	_, err = c.CheckoutCart(ctx, &cartpb.CheckoutCartRequest{UserId: user, RequestId: req})
	require.Equal(t, codes.NotFound, codeOf(t, err))

	c = New(&fakeService{checkoutID: "order-9"})
	resp, err := c.CheckoutCart(ctx, &cartpb.CheckoutCartRequest{UserId: user, RequestId: req})
	require.NoError(t, err)
	require.Equal(t, "order-9", resp.GetOrderId())
}

func TestCheckoutValidatesRequestBeforeCheckingOwner(t *testing.T) {
	t.Parallel()

	ctx := authn.WithPrincipal(t.Context(), authn.Principal{UserID: validUUID(), Roles: []string{authn.Customer}}, "")
	controller := New(&fakeService{checkoutID: validUUID()})
	request := &cartpb.CheckoutCartRequest{UserId: validUUID(), RequestId: "invalid"}

	_, err := controller.CheckoutCart(ctx, request)
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	request.RequestId = validUUID()
	_, err = controller.CheckoutCart(ctx, request)
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestConvertError_PassThroughStatus(t *testing.T) {

	in := status.Error(codes.AlreadyExists, "x")
	out := convertError(in)
	require.Equal(t, codes.AlreadyExists, status.Code(out))
}
