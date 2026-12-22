package stocks

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"github.com/stretchr/testify/require"
)

func TestMemoryStocks(t *testing.T) {
	ctx := context.Background()
	r := New()

	require.Equal(t, uint64(0), r.Get(ctx, "A"))

	require.NoError(t, r.Set(ctx, "A", 100))
	require.Equal(t, uint64(100), r.Get(ctx, "A"))

	require.ErrorIs(t, r.Set(ctx, "A", validation.MaxStockCount+1), entity.ErrState)

	_, _, ok := r.Receipt(ctx, "op")
	require.False(t, ok)

	require.NoError(t, r.Receive(ctx, "op", "A", 5))
	require.Equal(t, uint64(105), r.Get(ctx, "A"))
	sku, count, ok := r.Receipt(ctx, "op")
	require.True(t, ok)
	require.Equal(t, "A", sku)
	require.Equal(t, uint64(5), count)

	require.NoError(t, r.Receive(ctx, "op", "A", 5))
	require.Equal(t, uint64(105), r.Get(ctx, "A"))

	require.ErrorIs(t, r.Receive(ctx, "op", "A", 9), entity.ErrConflict)

	require.ErrorIs(t, r.Receive(ctx, "op2", "A", validation.MaxStockCount), entity.ErrState)
}

func TestMemoryReserveRelease(t *testing.T) {
	ctx := context.Background()
	r := New()
	require.NoError(t, r.Set(ctx, "A", 10))
	require.NoError(t, r.Set(ctx, "B", 10))

	require.ErrorIs(t, r.Reserve(ctx, []entity.Item{{SKU: "A", Count: 100}}), entity.ErrStock)

	require.NoError(t, r.Reserve(ctx, []entity.Item{{SKU: "A", Count: 3}, {SKU: "B", Count: 2}}))
	require.Equal(t, uint64(7), r.Get(ctx, "A"))
	require.Equal(t, uint64(8), r.Get(ctx, "B"))

	r.Release(ctx, []entity.Item{{SKU: "A", Count: 3}, {SKU: "B", Count: 2}})
	require.Equal(t, uint64(10), r.Get(ctx, "A"))
	require.Equal(t, uint64(10), r.Get(ctx, "B"))

	require.ErrorIs(t, r.Reserve(ctx, []entity.Item{{SKU: "A", Count: uint32(validation.MaxItemCount)}, {SKU: "A", Count: uint32(validation.MaxItemCount)}}), entity.ErrStock)
}
