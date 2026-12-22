package stocks

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/stretchr/testify/require"
)

type fakeStocksRepo struct {
	stock      uint64
	setErr     error
	receiptSKU string
	receiptCnt uint64
	receiptOK  bool
	receiveErr error

	lastSetSKU    string
	lastSetCount  uint64
	receiveCalled bool
}

func (f *fakeStocksRepo) Stock(context.Context, string) uint64 { return f.stock }
func (f *fakeStocksRepo) SetStock(_ context.Context, sku string, count uint64) error {
	f.lastSetSKU, f.lastSetCount = sku, count
	return f.setErr
}
func (f *fakeStocksRepo) Receipt(context.Context, string) (string, uint64, bool) {
	return f.receiptSKU, f.receiptCnt, f.receiptOK
}
func (f *fakeStocksRepo) Receive(context.Context, string, string, uint64) error {
	f.receiveCalled = true
	return f.receiveErr
}

type fakeProductsRepo struct {
	product entity.Product
	getErr  error
}

func (f *fakeProductsRepo) Get(context.Context, string) (entity.Product, error) {
	return f.product, f.getErr
}

func TestGet(t *testing.T) {
	ctx := context.Background()
	s := New(&fakeStocksRepo{stock: 7}, &fakeProductsRepo{})
	got, err := s.Get(ctx, "A")
	require.NoError(t, err)
	require.Equal(t, uint64(7), got)
}

func TestSet(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		st := &fakeStocksRepo{}
		require.NoError(t, New(st, &fakeProductsRepo{}).Set(ctx, "A", 5))
		require.Equal(t, uint64(5), st.lastSetCount)
	})
	t.Run("missing product", func(t *testing.T) {
		err := New(&fakeStocksRepo{}, &fakeProductsRepo{getErr: entity.ErrMissing}).Set(ctx, "A", 5)
		require.ErrorIs(t, err, entity.ErrMissing)
	})
	t.Run("set error", func(t *testing.T) {
		err := New(&fakeStocksRepo{setErr: entity.ErrState}, &fakeProductsRepo{}).Set(ctx, "A", 5)
		require.ErrorIs(t, err, entity.ErrState)
	})
}

func TestReceive(t *testing.T) {
	ctx := context.Background()

	t.Run("new ok", func(t *testing.T) {
		st := &fakeStocksRepo{receiptOK: false}
		require.NoError(t, New(st, &fakeProductsRepo{}).Receive(ctx, "op", "A", 5))
		require.True(t, st.receiveCalled)
	})
	t.Run("replay same", func(t *testing.T) {
		st := &fakeStocksRepo{receiptOK: true, receiptSKU: "A", receiptCnt: 5}
		require.NoError(t, New(st, &fakeProductsRepo{}).Receive(ctx, "op", "A", 5))
		require.False(t, st.receiveCalled)
	})
	t.Run("replay conflict", func(t *testing.T) {
		st := &fakeStocksRepo{receiptOK: true, receiptSKU: "A", receiptCnt: 9}
		err := New(st, &fakeProductsRepo{}).Receive(ctx, "op", "A", 5)
		require.ErrorIs(t, err, entity.ErrConflict)
	})
	t.Run("missing product", func(t *testing.T) {
		err := New(&fakeStocksRepo{}, &fakeProductsRepo{getErr: entity.ErrMissing}).Receive(ctx, "op", "A", 5)
		require.ErrorIs(t, err, entity.ErrMissing)
	})
}
