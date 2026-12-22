package order

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/stretchr/testify/require"
)

func TestMemoryOrder(t *testing.T) {
	ctx := context.Background()
	r := New()

	_, err := r.Get(ctx, "nope")
	require.ErrorIs(t, err, entity.ErrMissing)

	_, ok := r.GetLocked("nope")
	require.False(t, ok)

	r.Lock()
	r.PutLocked(entity.Order{ID: "o1", UserID: "u", Items: []entity.Item{{SKU: "A", Count: 1}}})
	r.PutLocked(entity.Order{ID: "o2", UserID: "u"})
	r.PutLocked(entity.Order{ID: "o3", UserID: "u"})
	r.PutLocked(entity.Order{ID: "x1", UserID: "other"})
	r.PutRequestLocked("u", "req", entity.OrderRequest{UserID: "u", OrderID: "o1", Items: []entity.Item{{SKU: "A", Count: 1}}})
	got, ok := r.GetLocked("o1")
	require.True(t, ok)
	require.Equal(t, "o1", got.ID)
	req, ok := r.RequestLocked("u", "req")
	require.True(t, ok)
	require.Equal(t, "o1", req.OrderID)
	_, ok = r.RequestLocked("u", "missing")
	require.False(t, ok)
	r.Unlock()

	got, err = r.Get(ctx, "o1")
	require.NoError(t, err)
	require.Equal(t, "o1", got.ID)

	page, next := r.List(ctx, "u", "", 2)
	require.Len(t, page, 2)
	require.Equal(t, "o2", next)

	page, next = r.List(ctx, "u", next, 2)
	require.Len(t, page, 1)
	require.Equal(t, "", next)

	page, next = r.List(ctx, "u", "zzz", 2)
	require.Len(t, page, 0)
	require.Equal(t, "", next)

	page, _ = r.List(ctx, "u", "", 0)
	require.Len(t, page, 0)

	page, _ = r.List(ctx, "none", "", 10)
	require.Len(t, page, 0)
}
