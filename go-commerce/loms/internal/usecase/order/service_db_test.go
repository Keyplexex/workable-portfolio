package order_test

import (
	"context"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/usecase/order"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeOrderRepo struct {
	created       entity.Order
	createErr     error
	order         entity.Order
	orderErr      error
	list          []entity.Order
	next          string
	cancelErr     error
	prepOrder     entity.Order
	prepPayment   entity.Payment
	prepErr       error
	finishErr     error
	finishPayment entity.Payment
	finishCalled  bool
}

func (f *fakeOrderRepo) CreateOrder(context.Context, string, string, []entity.Item) (entity.Order, error) {
	return f.created, f.createErr
}
func (f *fakeOrderRepo) Order(context.Context, string) (entity.Order, error) {
	return f.order, f.orderErr
}
func (f *fakeOrderRepo) Orders(context.Context, string, string, uint32) ([]entity.Order, string) {
	return f.list, f.next
}
func (f *fakeOrderRepo) Cancel(context.Context, string) error { return f.cancelErr }
func (f *fakeOrderRepo) PreparePayment(context.Context, string) (entity.Order, entity.Payment, error) {
	return f.prepOrder, f.prepPayment, f.prepErr
}
func (f *fakeOrderRepo) FinishPayment(_ context.Context, _ string, p entity.Payment, _ int) error {
	f.finishCalled = true
	f.finishPayment = p
	return f.finishErr
}

type fakeBilling struct {
	getPayment    entity.Payment
	getErr        error
	createPayment entity.Payment
	createErr     error
	createCalled  bool
}

func (f *fakeBilling) Create(context.Context, string, string, uint64, string) (entity.Payment, error) {
	f.createCalled = true
	return f.createPayment, f.createErr
}
func (f *fakeBilling) Get(context.Context, string) (entity.Payment, error) {
	return f.getPayment, f.getErr
}

func TestServiceCreateDB(t *testing.T) {
	ctx := context.Background()
	repo := &fakeOrderRepo{created: entity.Order{ID: "oid"}}
	svc := order.New(repo, &fakeBilling{})
	id, err := svc.Create(ctx, "u", "r", []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	require.Equal(t, "oid", id)
}

func TestServiceGetListCancel(t *testing.T) {
	ctx := context.Background()

	t.Run("get", func(t *testing.T) {
		repo := &fakeOrderRepo{order: entity.Order{ID: "x"}}
		got, err := order.New(repo, &fakeBilling{}).Get(ctx, "x")
		require.NoError(t, err)
		require.Equal(t, "x", got.ID)
	})
	t.Run("list", func(t *testing.T) {
		repo := &fakeOrderRepo{list: []entity.Order{{ID: "x"}}, next: "n"}
		got, next := order.New(repo, &fakeBilling{}).List(ctx, "u", "", 10)
		require.Len(t, got, 1)
		require.Equal(t, "n", next)
	})
	t.Run("cancel", func(t *testing.T) {
		repo := &fakeOrderRepo{cancelErr: entity.ErrState}
		require.ErrorIs(t, order.New(repo, &fakeBilling{}).Cancel(ctx, "x"), entity.ErrState)
	})
}

func TestServicePay(t *testing.T) {
	ctx := context.Background()
	pending := entity.Payment{ExternalID: "ext"}

	t.Run("prepare error", func(t *testing.T) {
		repo := &fakeOrderRepo{prepErr: entity.ErrMissing}
		err := order.New(repo, &fakeBilling{}).Pay(ctx, "x")
		require.ErrorIs(t, err, entity.ErrMissing)
	})

	t.Run("already paid no pending", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: entity.Payment{}}
		err := order.New(repo, &fakeBilling{}).Pay(ctx, "x")
		require.NoError(t, err)
	})

	t.Run("get succeeds", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending}
		billing := &fakeBilling{getPayment: entity.Payment{ExternalID: "ext", Status: "PAYMENT_STATUS_SUCCEEDED"}}
		require.NoError(t, order.New(repo, billing).Pay(ctx, "x"))
		require.True(t, repo.finishCalled)
		require.False(t, billing.createCalled)
	})

	t.Run("get not found then create", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending}
		billing := &fakeBilling{
			getErr:        status.Error(codes.NotFound, "no"),
			createPayment: entity.Payment{ExternalID: "ext", Status: "PAYMENT_STATUS_SUCCEEDED"},
		}
		require.NoError(t, order.New(repo, billing).Pay(ctx, "x"))
		require.True(t, billing.createCalled)
	})

	t.Run("create error", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending}
		billing := &fakeBilling{getErr: status.Error(codes.NotFound, "no"), createErr: entity.ErrUnavailable}
		require.ErrorIs(t, order.New(repo, billing).Pay(ctx, "x"), entity.ErrUnavailable)
	})

	t.Run("get error", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending}
		billing := &fakeBilling{getErr: entity.ErrUnavailable}
		require.ErrorIs(t, order.New(repo, billing).Pay(ctx, "x"), entity.ErrUnavailable)
	})

	t.Run("declined", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending}
		billing := &fakeBilling{getPayment: entity.Payment{ExternalID: "ext", Status: "PAYMENT_STATUS_DECLINED"}}
		require.ErrorIs(t, order.New(repo, billing).Pay(ctx, "x"), entity.ErrDeclined)
	})

	t.Run("unknown status -> dependency", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending}
		billing := &fakeBilling{getPayment: entity.Payment{ExternalID: "ext", Status: "PAYMENT_STATUS_PENDING"}}
		require.ErrorIs(t, order.New(repo, billing).Pay(ctx, "x"), entity.ErrDependency)
	})

	t.Run("finish error", func(t *testing.T) {
		repo := &fakeOrderRepo{prepPayment: pending, finishErr: entity.ErrState}
		billing := &fakeBilling{getPayment: entity.Payment{ExternalID: "ext", Status: "PAYMENT_STATUS_SUCCEEDED"}}
		require.ErrorIs(t, order.New(repo, billing).Pay(ctx, "x"), entity.ErrState)
	})
}
