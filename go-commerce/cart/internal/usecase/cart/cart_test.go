package cart

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/stretchr/testify/require"
)

var errBoom = errors.New("boom")

type fakeCarts struct {
	items     []entity.Item
	itemsErr  error
	addErr    error
	setErr    error
	deleteErr error
	clearErr  error

	addCalled    bool
	setCalled    bool
	deleteCalled bool
	clearCalled  bool
}

func (f *fakeCarts) Add(_ context.Context, _, _ string, _ uint32) error {
	f.addCalled = true
	return f.addErr
}

func (f *fakeCarts) Set(_ context.Context, _, _ string, _ uint32) error {
	f.setCalled = true
	return f.setErr
}

func (f *fakeCarts) Delete(_ context.Context, _, _ string) error {
	f.deleteCalled = true
	return f.deleteErr
}

func (f *fakeCarts) Clear(_ context.Context, _ string) error {
	f.clearCalled = true
	return f.clearErr
}

func (f *fakeCarts) Items(_ context.Context, _ string) ([]entity.Item, error) {
	return f.items, f.itemsErr
}

type fakeCheckout struct {
	beginID  string
	beginCO  entity.Checkout
	beginErr error

	completeErr error
	completed   bool
}

func (f *fakeCheckout) BeginCheckout(_ context.Context, _, _ string, _ []entity.Item) (string, entity.Checkout, error) {
	return f.beginID, f.beginCO, f.beginErr
}

func (f *fakeCheckout) CompleteCheckout(_ context.Context, _, _, _, _ string, _ []entity.Item) error {
	f.completed = true
	return f.completeErr
}

type fakeCatalog struct {
	product    entity.Item
	active     bool
	productErr error
	stock      uint64
	stockErr   error
}

func (f *fakeCatalog) Product(_ context.Context, _ string) (entity.Item, bool, error) {
	return f.product, f.active, f.productErr
}

func (f *fakeCatalog) Stock(_ context.Context, _ string) (uint64, error) {
	return f.stock, f.stockErr
}

type fakeLoms struct {
	orderID string
	err     error
}

func (f *fakeLoms) CreateOrder(_ context.Context, _, _ string, _ []entity.Item) (string, error) {
	return f.orderID, f.err
}

func TestAdd_Success(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 2}}}
	catalog := &fakeCatalog{active: true, stock: 100}
	s := New(carts, &fakeCheckout{}, catalog, &fakeLoms{})

	require.NoError(t, s.Add(context.Background(), "u", "A", 3))
	require.True(t, carts.addCalled)
}

func TestAdd_ItemsError(t *testing.T) {
	carts := &fakeCarts{itemsErr: errBoom}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 1), errBoom)
}

func TestAdd_OverflowConflict(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: math.MaxUint32}}}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true, stock: math.MaxUint64}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 1), entity.ErrConflict)
	require.False(t, carts.addCalled)
}

func TestAdd_NotActiveConflict(t *testing.T) {
	carts := &fakeCarts{items: nil}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: false}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 1), entity.ErrConflict)
}

func TestAdd_ProductError(t *testing.T) {
	carts := &fakeCarts{}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{productErr: errBoom}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 1), errBoom)
}

func TestAdd_StockError(t *testing.T) {
	carts := &fakeCarts{}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true, stockErr: errBoom}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 1), errBoom)
}

func TestAdd_InsufficientStockConflict(t *testing.T) {
	carts := &fakeCarts{}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true, stock: 0}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 5), entity.ErrConflict)
}

func TestAdd_AddError(t *testing.T) {
	carts := &fakeCarts{addErr: errBoom}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true, stock: 100}, &fakeLoms{})
	require.ErrorIs(t, s.Add(context.Background(), "u", "A", 1), errBoom)
}

func TestSet_Success(t *testing.T) {
	carts := &fakeCarts{}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true, stock: 10}, &fakeLoms{})
	require.NoError(t, s.Set(context.Background(), "u", "A", 5))
	require.True(t, carts.setCalled)
}

func TestSet_AvailableError(t *testing.T) {
	carts := &fakeCarts{}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: false}, &fakeLoms{})
	require.ErrorIs(t, s.Set(context.Background(), "u", "A", 5), entity.ErrConflict)
	require.False(t, carts.setCalled)
}

func TestSet_SetError(t *testing.T) {
	carts := &fakeCarts{setErr: errBoom}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{active: true, stock: 10}, &fakeLoms{})
	require.ErrorIs(t, s.Set(context.Background(), "u", "A", 5), errBoom)
}

func TestDeleteAndClear(t *testing.T) {
	carts := &fakeCarts{deleteErr: errBoom, clearErr: errBoom}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{}, &fakeLoms{})
	s.Delete(context.Background(), "u", "A")
	s.Clear(context.Background(), "u")
	require.True(t, carts.deleteCalled)
	require.True(t, carts.clearCalled)
}

func TestList_Success(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "B", Count: 2}, {SKU: "A", Count: 3}}}
	catalog := &fakeCatalog{product: entity.Item{Name: "n", Price: 10}, active: true}
	s := New(carts, &fakeCheckout{}, catalog, &fakeLoms{})

	items, total, err := s.List(context.Background(), "u")
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "A", items[0].SKU)
	require.Equal(t, "n", items[0].Name)
	require.Equal(t, uint32(10), items[0].Price)
	require.Equal(t, uint32(50), total)
}

func TestList_ItemsError(t *testing.T) {
	carts := &fakeCarts{itemsErr: errBoom}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{}, &fakeLoms{})
	_, _, err := s.List(context.Background(), "u")
	require.ErrorIs(t, err, errBoom)
}

func TestList_ProductError(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 1}}}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{productErr: errBoom}, &fakeLoms{})
	_, _, err := s.List(context.Background(), "u")
	require.ErrorIs(t, err, errBoom)
}

func TestList_TotalOverflowConflict(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: math.MaxUint32}}}
	catalog := &fakeCatalog{product: entity.Item{Price: 2}, active: true}
	s := New(carts, &fakeCheckout{}, catalog, &fakeLoms{})
	_, _, err := s.List(context.Background(), "u")
	require.ErrorIs(t, err, entity.ErrConflict)
}

func TestCheckout_ItemsError(t *testing.T) {
	carts := &fakeCarts{itemsErr: errBoom}
	s := New(carts, &fakeCheckout{}, &fakeCatalog{}, &fakeLoms{})
	_, err := s.Checkout(context.Background(), "u", "r")
	require.ErrorIs(t, err, errBoom)
}

func TestCheckout_BeginError(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 1}}}
	s := New(carts, &fakeCheckout{beginErr: errBoom}, &fakeCatalog{}, &fakeLoms{})
	_, err := s.Checkout(context.Background(), "u", "r")
	require.ErrorIs(t, err, errBoom)
}

func TestCheckout_AlreadyCompleted(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 1}}}
	co := &fakeCheckout{beginID: "a", beginCO: entity.Checkout{OrderID: "order-1"}}
	s := New(carts, co, &fakeCatalog{}, &fakeLoms{})
	id, err := s.Checkout(context.Background(), "u", "r")
	require.NoError(t, err)
	require.Equal(t, "order-1", id)
	require.False(t, co.completed)
}

func TestCheckout_Success(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 1}}}
	co := &fakeCheckout{beginID: "a", beginCO: entity.Checkout{Items: []entity.Item{{SKU: "A", Count: 1}}}}
	loms := &fakeLoms{orderID: "order-2"}
	s := New(carts, co, &fakeCatalog{}, loms)
	id, err := s.Checkout(context.Background(), "u", "r")
	require.NoError(t, err)
	require.Equal(t, "order-2", id)
	require.True(t, co.completed)
}

func TestCheckout_LomsError(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 1}}}
	co := &fakeCheckout{beginID: "a"}
	s := New(carts, co, &fakeCatalog{}, &fakeLoms{err: errBoom})
	_, err := s.Checkout(context.Background(), "u", "r")
	require.ErrorIs(t, err, errBoom)
	require.False(t, co.completed)
}

func TestCheckout_CompleteError(t *testing.T) {
	carts := &fakeCarts{items: []entity.Item{{SKU: "A", Count: 1}}}
	co := &fakeCheckout{beginID: "a", completeErr: errBoom}
	s := New(carts, co, &fakeCatalog{}, &fakeLoms{orderID: "o"})
	_, err := s.Checkout(context.Background(), "u", "r")
	require.ErrorIs(t, err, errBoom)
}
