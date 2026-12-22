package postgres

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

var testDSN string

func TestMain(m *testing.M) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("loms"), tcpostgres.WithUsername("test"), tcpostgres.WithPassword("test"),
		tcpostgres.BasicWaitStrategies())
	if err != nil {
		panic(err)
	}
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		panic(err)
	}
	testDSN = dsn
	code := m.Run()
	_ = container.Terminate(ctx)
	os.Exit(code)
}

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(context.Background(), testDSN)
	require.NoError(t, err)
	t.Cleanup(s.Close)
	_, err = s.pool.Exec(context.Background(), `TRUNCATE loms.outbox, loms.order_requests, loms.orders, loms.receipts, loms.stocks, loms.products CASCADE`)
	require.NoError(t, err)
	return s
}

func uid(t *testing.T) string {
	t.Helper()
	var b [16]byte
	_, err := rand.Read(b[:])
	require.NoError(t, err)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func seed(t *testing.T, s *Store, sku string, price uint32, stock uint64) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, s.Create(ctx, entity.Product{SKU: sku, Name: sku, Price: price, Active: true}))
	if stock > 0 {
		require.NoError(t, s.SetStock(ctx, sku, stock))
	}
}

func TestNewBadDSN(t *testing.T) {
	_, err := New(context.Background(), "postgres://bad dsn")
	require.Error(t, err)
}

func TestProductCRUD(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	p := entity.Product{SKU: "SKU1", Name: "Widget", Price: 100, Active: true}
	require.NoError(t, s.Create(ctx, p))
	require.Equal(t, uint64(0), s.Stock(ctx, "SKU1"))

	require.ErrorIs(t, s.Create(ctx, p), entity.ErrDuplicateSKU)

	got, err := s.Get(ctx, "SKU1")
	require.NoError(t, err)
	require.Equal(t, p, got)

	_, err = s.Get(ctx, "NOPE")
	require.ErrorIs(t, err, entity.ErrMissing)

	p.Name = "Gadget"
	p.Price = 200
	p.Active = false
	require.NoError(t, s.Update(ctx, p))
	got, err = s.Get(ctx, "SKU1")
	require.NoError(t, err)
	require.Equal(t, "Gadget", got.Name)
	require.False(t, got.Active)

	require.ErrorIs(t, s.Update(ctx, entity.Product{SKU: "NOPE", Name: "x", Price: 1, Active: true}), entity.ErrMissing)
}

func TestList(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	for _, sku := range []string{"A", "B", "C", "D"} {
		seed(t, s, sku, 10, 0)
	}

	page, next := s.List(ctx, "", 2)
	require.Len(t, page, 2)
	require.Equal(t, "A", page[0].SKU)
	require.Equal(t, "B", next)

	page, next = s.List(ctx, next, 2)
	require.Len(t, page, 2)
	require.Equal(t, "C", page[0].SKU)
	require.Equal(t, "", next)

	page, next = s.List(ctx, "D", 2)
	require.Len(t, page, 0)
	require.Equal(t, "", next)
}

func TestStockAndSetStock(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "S1", 10, 0)

	require.NoError(t, s.SetStock(ctx, "S1", 50))
	require.Equal(t, uint64(50), s.Stock(ctx, "S1"))

	require.ErrorIs(t, s.SetStock(ctx, "S1", 1_000_000_001), entity.ErrState)

	require.ErrorIs(t, s.SetStock(ctx, "NOPE", 1), entity.ErrState)

	require.Equal(t, uint64(0), s.Stock(ctx, "NOPE"))
}

func TestReceiveAndReceipt(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "R1", 10, 5)

	op := uid(t)
	require.NoError(t, s.Receive(ctx, op, "R1", 7))
	require.Equal(t, uint64(12), s.Stock(ctx, "R1"))

	sku, count, ok := s.Receipt(ctx, op)
	require.True(t, ok)
	require.Equal(t, "R1", sku)
	require.Equal(t, uint64(7), count)

	require.NoError(t, s.Receive(ctx, op, "R1", 7))
	require.Equal(t, uint64(12), s.Stock(ctx, "R1"))

	require.ErrorIs(t, s.Receive(ctx, op, "R1", 9), entity.ErrConflict)

	_, _, ok = s.Receipt(ctx, uid(t))
	require.False(t, ok)
}

func TestCreateOrder(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	seed(t, s, "B", 50, 10)

	user := uid(t)
	req := uid(t)
	items := []entity.Item{{SKU: "A", Count: 2}, {SKU: "B", Count: 1}}

	order, err := s.CreateOrder(ctx, user, req, items)
	require.NoError(t, err)
	require.Equal(t, statusAwaiting, order.Status)
	require.Equal(t, uint64(250), order.Total)
	require.Equal(t, currencyRUB, order.Currency)
	require.Len(t, order.Items, 2)
	require.Equal(t, uint64(8), s.Stock(ctx, "A"))
	require.Equal(t, uint64(9), s.Stock(ctx, "B"))

	replay, err := s.CreateOrder(ctx, user, req, []entity.Item{{SKU: "B", Count: 1}, {SKU: "A", Count: 2}})
	require.NoError(t, err)
	require.Equal(t, order.ID, replay.ID)
	require.Equal(t, uint64(8), s.Stock(ctx, "A"))

	_, err = s.CreateOrder(ctx, user, req, []entity.Item{{SKU: "A", Count: 5}})
	require.ErrorIs(t, err, entity.ErrConflict)

	_, err = s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "MISSING", Count: 1}})
	require.ErrorIs(t, err, entity.ErrMissing)

	_, err = s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1000}})
	require.ErrorIs(t, err, entity.ErrStock)

	require.NoError(t, s.Create(ctx, entity.Product{SKU: "INACT", Name: "x", Price: 10, Active: false}))
	require.NoError(t, s.SetStock(ctx, "INACT", 10))
	_, err = s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "INACT", Count: 1}})
	require.ErrorIs(t, err, entity.ErrState)
}

func TestOrderAndOrders(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 100)
	user := uid(t)

	var ids []string
	for i := 0; i < 3; i++ {
		o, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
		require.NoError(t, err)
		ids = append(ids, o.ID)
	}

	got, err := s.Order(ctx, ids[0])
	require.NoError(t, err)
	require.Equal(t, ids[0], got.ID)

	_, err = s.Order(ctx, uid(t))
	require.ErrorIs(t, err, entity.ErrMissing)

	page, next := s.Orders(ctx, user, "", 2)
	require.Len(t, page, 2)
	require.NotEmpty(t, next)

	page2, next2 := s.Orders(ctx, user, next, 2)
	require.Len(t, page2, 1)
	require.Equal(t, "", next2)

	empty, _ := s.Orders(ctx, uid(t), "", 10)
	require.Len(t, empty, 0)
}

func TestCancel(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	order, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 3}})
	require.NoError(t, err)
	require.Equal(t, uint64(7), s.Stock(ctx, "A"))

	require.NoError(t, s.Cancel(ctx, order.ID))
	require.Equal(t, uint64(10), s.Stock(ctx, "A"))
	got, _ := s.Order(ctx, order.ID)
	require.Equal(t, statusCanceled, got.Status)

	require.ErrorIs(t, s.Cancel(ctx, order.ID), entity.ErrState)

	require.ErrorIs(t, s.Cancel(ctx, uid(t)), entity.ErrMissing)
}

func TestPreparePayment(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	order, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)

	prepared, payment, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, statusPending, prepared.Status)
	require.NotEmpty(t, payment.ExternalID)
	require.Equal(t, paymentPending, payment.Status)

	prepared2, payment2, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, statusPending, prepared2.Status)
	require.Equal(t, payment.ExternalID, payment2.ExternalID)
	require.Len(t, prepared2.Payments, 1)

	cancelled, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	require.NoError(t, s.Cancel(ctx, cancelled.ID))
	_, _, err = s.PreparePayment(ctx, cancelled.ID)
	require.ErrorIs(t, err, entity.ErrState)
}

func TestFinishPaymentSucceeded(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	order, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	_, payment, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)

	payment.Status = paymentSucceeded
	require.NoError(t, s.FinishPayment(ctx, order.ID, payment, 3))
	got, _ := s.Order(ctx, order.ID)
	require.Equal(t, statusPaid, got.Status)

	require.NoError(t, s.FinishPayment(ctx, order.ID, payment, 3))

	o, p, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, statusPaid, o.Status)
	require.Empty(t, p.ExternalID)
}

func TestFinishPaymentDeclinedRetry(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	order, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	_, payment, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)

	payment.Status = paymentDeclined

	require.NoError(t, s.FinishPayment(ctx, order.ID, payment, 3))
	got, _ := s.Order(ctx, order.ID)
	require.Equal(t, statusAwaiting, got.Status)
	require.Equal(t, uint64(9), s.Stock(ctx, "A"))
}

func TestFinishPaymentDeclinedFailed(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	order, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 2}})
	require.NoError(t, err)
	require.Equal(t, uint64(8), s.Stock(ctx, "A"))
	_, payment, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)

	payment.Status = paymentDeclined

	require.NoError(t, s.FinishPayment(ctx, order.ID, payment, 1))
	got, _ := s.Order(ctx, order.ID)
	require.Equal(t, statusFailed, got.Status)
	require.Equal(t, uint64(10), s.Stock(ctx, "A"))
}

func TestFinishPaymentErrors(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	order, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	_, payment, err := s.PreparePayment(ctx, order.ID)
	require.NoError(t, err)
	wrong := payment
	wrong.ExternalID = uid(t)
	wrong.Status = paymentSucceeded
	require.ErrorIs(t, s.FinishPayment(ctx, order.ID, wrong, 3), entity.ErrState)

	awaiting, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	require.ErrorIs(t, s.FinishPayment(ctx, awaiting.ID, entity.Payment{ExternalID: "x", Status: paymentSucceeded}, 3), entity.ErrState)

	order2, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)
	_, pay2, err := s.PreparePayment(ctx, order2.ID)
	require.NoError(t, err)
	pay2.Status = "PAYMENT_STATUS_UNKNOWN"
	require.ErrorIs(t, s.FinishPayment(ctx, order2.ID, pay2, 3), entity.ErrDependency)

	require.ErrorIs(t, s.FinishPayment(ctx, uid(t), entity.Payment{ExternalID: "x", Status: paymentSucceeded}, 3), entity.ErrMissing)
}

func TestOutbox(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	_, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)

	event, ok, err := s.ClaimEvent(ctx, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotEmpty(t, event.ID)
	require.Equal(t, "awaiting_payment", event.Status)

	_, ok, err = s.ClaimEvent(ctx, time.Minute)
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, s.EventRetry(ctx, event.ID, 0))
	again, ok, err := s.ClaimEvent(ctx, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, again.ID)

	require.NoError(t, s.EventSent(ctx, event.ID))
	_, ok, err = s.ClaimEvent(ctx, time.Minute)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestOutboxExpiredLease(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	seed(t, s, "A", 100, 10)
	user := uid(t)

	_, err := s.CreateOrder(ctx, user, uid(t), []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)

	event, ok, err := s.ClaimEvent(ctx, -time.Second)
	require.NoError(t, err)
	require.True(t, ok)

	again, ok, err := s.ClaimEvent(ctx, -time.Second)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, again.ID)
}
