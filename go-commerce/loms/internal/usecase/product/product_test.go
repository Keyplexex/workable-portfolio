package product

import (
	"context"
	"errors"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/stretchr/testify/require"
)

type fakeRepo struct {
	created   entity.Product
	createErr error
	product   entity.Product
	getErr    error
	updated   entity.Product
	updateErr error
	list      []entity.Product
	next      string
}

func (f *fakeRepo) Create(_ context.Context, p entity.Product) error {
	f.created = p
	return f.createErr
}
func (f *fakeRepo) Get(context.Context, string) (entity.Product, error) { return f.product, f.getErr }
func (f *fakeRepo) Update(_ context.Context, p entity.Product) error {
	f.updated = p
	return f.updateErr
}
func (f *fakeRepo) List(context.Context, string, uint32) ([]entity.Product, string) {
	return f.list, f.next
}

func TestServiceProduct(t *testing.T) {
	ctx := context.Background()
	p := entity.Product{SKU: "A", Name: "n", Price: 1, Active: true}

	t.Run("create", func(t *testing.T) {
		f := &fakeRepo{}
		require.NoError(t, New(f).Create(ctx, p))
		require.Equal(t, p, f.created)
	})
	t.Run("create error", func(t *testing.T) {
		f := &fakeRepo{createErr: entity.ErrDuplicateSKU}
		require.ErrorIs(t, New(f).Create(ctx, p), entity.ErrDuplicateSKU)
	})
	t.Run("get", func(t *testing.T) {
		f := &fakeRepo{product: p}
		got, err := New(f).Get(ctx, "A")
		require.NoError(t, err)
		require.Equal(t, p, got)
	})
	t.Run("get error", func(t *testing.T) {
		f := &fakeRepo{getErr: errors.New("x")}
		_, err := New(f).Get(ctx, "A")
		require.Error(t, err)
	})
	t.Run("update", func(t *testing.T) {
		f := &fakeRepo{}
		require.NoError(t, New(f).Update(ctx, p))
		require.Equal(t, p, f.updated)
	})
	t.Run("list", func(t *testing.T) {
		f := &fakeRepo{list: []entity.Product{p}, next: "A"}
		got, next := New(f).List(ctx, "", 10)
		require.Len(t, got, 1)
		require.Equal(t, "A", next)
	})
}
