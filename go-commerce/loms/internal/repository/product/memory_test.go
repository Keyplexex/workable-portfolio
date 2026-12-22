package product

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/stretchr/testify/require"
)

func TestMemoryProduct(t *testing.T) {
	ctx := context.Background()
	r := New()

	p := entity.Product{SKU: "A", Name: "a", Price: 1, Active: true}
	require.NoError(t, r.Create(ctx, p))
	require.ErrorIs(t, r.Create(ctx, p), entity.ErrDuplicateSKU)

	got, err := r.Get(ctx, "A")
	require.NoError(t, err)
	require.Equal(t, p, got)

	_, err = r.Get(ctx, "Z")
	require.ErrorIs(t, err, entity.ErrMissing)

	p.Name = "updated"
	require.NoError(t, r.Update(ctx, p))
	require.ErrorIs(t, r.Update(ctx, entity.Product{SKU: "Z"}), entity.ErrMissing)
	got, _ = r.Get(ctx, "A")
	require.Equal(t, "updated", got.Name)

	require.NoError(t, r.Create(ctx, entity.Product{SKU: "B", Name: "b", Price: 1, Active: true}))
	require.NoError(t, r.Create(ctx, entity.Product{SKU: "C", Name: "c", Price: 1, Active: true}))

	page, next := r.List(ctx, "", 2)
	require.Len(t, page, 2)
	require.Equal(t, "B", next)

	page, next = r.List(ctx, next, 2)
	require.Len(t, page, 1)
	require.Equal(t, "", next)
}
