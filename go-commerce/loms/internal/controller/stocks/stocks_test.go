package stocks

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	stockspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/stocks/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeStocks struct {
	count      uint64
	getErr     error
	setErr     error
	receiveErr error
}

func (f *fakeStocks) Get(context.Context, string) (uint64, error) { return f.count, f.getErr }
func (f *fakeStocks) Set(context.Context, string, uint64) error   { return f.setErr }
func (f *fakeStocks) Receive(context.Context, string, string, uint64) error {
	return f.receiveErr
}

func TestGetStock(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		resp, err := New(&fakeStocks{count: 42}).GetStock(ctx, &stockspb.GetStockRequest{Sku: "abc"})
		require.NoError(t, err)
		require.Equal(t, uint64(42), resp.GetCount())
	})
	t.Run("invalid", func(t *testing.T) {
		_, err := New(&fakeStocks{}).GetStock(ctx, &stockspb.GetStockRequest{Sku: ""})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("error", func(t *testing.T) {
		_, err := New(&fakeStocks{getErr: entity.ErrMissing}).GetStock(ctx, &stockspb.GetStockRequest{Sku: "abc"})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestSetStock(t *testing.T) {
	ctx := context.Background()
	count := uint64(10)

	t.Run("ok", func(t *testing.T) {
		_, err := New(&fakeStocks{}).SetStock(ctx, &stockspb.SetStockRequest{Sku: "abc", Count: &count})
		require.NoError(t, err)
	})
	t.Run("nil count", func(t *testing.T) {
		_, err := New(&fakeStocks{}).SetStock(ctx, &stockspb.SetStockRequest{Sku: "abc"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("count too big", func(t *testing.T) {
		big := uint64(2_000_000_000)
		_, err := New(&fakeStocks{}).SetStock(ctx, &stockspb.SetStockRequest{Sku: "abc", Count: &big})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("error", func(t *testing.T) {
		_, err := New(&fakeStocks{setErr: entity.ErrState}).SetStock(ctx, &stockspb.SetStockRequest{Sku: "abc", Count: &count})
		require.Equal(t, codes.FailedPrecondition, status.Code(err))
	})
}

func TestReceiveStock(t *testing.T) {
	ctx := context.Background()
	op := identity.New()

	t.Run("ok", func(t *testing.T) {
		_, err := New(&fakeStocks{}).ReceiveStock(ctx, &stockspb.ReceiveStockRequest{Sku: "abc", OperationId: op, Count: 5})
		require.NoError(t, err)
	})
	t.Run("invalid sku", func(t *testing.T) {
		_, err := New(&fakeStocks{}).ReceiveStock(ctx, &stockspb.ReceiveStockRequest{Sku: "", OperationId: op, Count: 5})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("invalid op", func(t *testing.T) {
		_, err := New(&fakeStocks{}).ReceiveStock(ctx, &stockspb.ReceiveStockRequest{Sku: "abc", OperationId: "bad", Count: 5})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("zero count", func(t *testing.T) {
		_, err := New(&fakeStocks{}).ReceiveStock(ctx, &stockspb.ReceiveStockRequest{Sku: "abc", OperationId: op, Count: 0})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("error", func(t *testing.T) {
		_, err := New(&fakeStocks{receiveErr: entity.ErrConflict}).ReceiveStock(ctx, &stockspb.ReceiveStockRequest{Sku: "abc", OperationId: op, Count: 5})
		require.Equal(t, codes.AlreadyExists, status.Code(err))
	})
}
