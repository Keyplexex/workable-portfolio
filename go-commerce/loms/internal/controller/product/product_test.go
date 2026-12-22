package product

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	productpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/product/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeProducts struct {
	createErr error
	product   entity.Product
	getErr    error
	updateErr error
	list      []entity.Product
	next      string

	lastProduct entity.Product
}

func (f *fakeProducts) Create(_ context.Context, p entity.Product) error {
	f.lastProduct = p
	return f.createErr
}
func (f *fakeProducts) Get(context.Context, string) (entity.Product, error) {
	return f.product, f.getErr
}
func (f *fakeProducts) Update(_ context.Context, p entity.Product) error {
	f.lastProduct = p
	return f.updateErr
}
func (f *fakeProducts) List(context.Context, string, uint32) ([]entity.Product, string) {
	return f.list, f.next
}

func TestCreateProduct(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		f := &fakeProducts{}
		resp, err := New(f).CreateProduct(ctx, &productpb.CreateProductRequest{Sku: "abc", Name: "Widget", Price: 100})
		require.NoError(t, err)
		require.Equal(t, "ABC", resp.GetSku())
		require.True(t, f.lastProduct.Active)
	})
	t.Run("invalid sku", func(t *testing.T) {
		_, err := New(&fakeProducts{}).CreateProduct(ctx, &productpb.CreateProductRequest{Sku: "", Name: "x", Price: 1})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("invalid product", func(t *testing.T) {
		_, err := New(&fakeProducts{}).CreateProduct(ctx, &productpb.CreateProductRequest{Sku: "abc", Name: "", Price: 0})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("duplicate", func(t *testing.T) {
		_, err := New(&fakeProducts{createErr: entity.ErrDuplicateSKU}).CreateProduct(ctx, &productpb.CreateProductRequest{Sku: "abc", Name: "x", Price: 1})
		require.Equal(t, codes.AlreadyExists, status.Code(err))
	})
}

func TestGetProduct(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		f := &fakeProducts{product: entity.Product{SKU: "ABC", Name: "Widget", Price: 100, Active: true}}
		resp, err := New(f).GetProduct(ctx, &productpb.GetProductRequest{Sku: "abc"})
		require.NoError(t, err)
		require.Equal(t, "ABC", resp.GetSku())
		require.Equal(t, uint32(100), resp.GetPrice())
	})
	t.Run("invalid", func(t *testing.T) {
		_, err := New(&fakeProducts{}).GetProduct(ctx, &productpb.GetProductRequest{Sku: ""})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("missing", func(t *testing.T) {
		_, err := New(&fakeProducts{getErr: entity.ErrMissing}).GetProduct(ctx, &productpb.GetProductRequest{Sku: "abc"})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestListProducts(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		f := &fakeProducts{list: []entity.Product{{SKU: "A"}, {SKU: "B"}}, next: "B"}
		resp, err := New(f).ListProducts(ctx, &productpb.ListProductsRequest{Limit: 10})
		require.NoError(t, err)
		require.Len(t, resp.GetProducts(), 2)
		require.Equal(t, "B", resp.GetNextAfterSku())
	})
	t.Run("invalid cursor", func(t *testing.T) {
		_, err := New(&fakeProducts{}).ListProducts(ctx, &productpb.ListProductsRequest{AfterSku: "!bad"})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("limit too big", func(t *testing.T) {
		_, err := New(&fakeProducts{}).ListProducts(ctx, &productpb.ListProductsRequest{Limit: 10000})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
}

func TestUpdateProduct(t *testing.T) {
	ctx := context.Background()
	active := true

	t.Run("ok", func(t *testing.T) {
		f := &fakeProducts{}
		_, err := New(f).UpdateProduct(ctx, &productpb.UpdateProductRequest{Sku: "abc", Name: "x", Price: 1, Active: &active})
		require.NoError(t, err)
		require.Equal(t, "ABC", f.lastProduct.SKU)
	})
	t.Run("nil active", func(t *testing.T) {
		_, err := New(&fakeProducts{}).UpdateProduct(ctx, &productpb.UpdateProductRequest{Sku: "abc", Name: "x", Price: 1})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("invalid", func(t *testing.T) {
		_, err := New(&fakeProducts{}).UpdateProduct(ctx, &productpb.UpdateProductRequest{Sku: "", Name: "x", Price: 1, Active: &active})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
	t.Run("missing", func(t *testing.T) {
		_, err := New(&fakeProducts{updateErr: entity.ErrMissing}).UpdateProduct(ctx, &productpb.UpdateProductRequest{Sku: "abc", Name: "x", Price: 1, Active: &active})
		require.Equal(t, codes.NotFound, status.Code(err))
	})
}
