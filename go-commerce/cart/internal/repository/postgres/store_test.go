package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

var testDSN string

func TestMain(m *testing.M) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("cart"), tcpostgres.WithUsername("test"), tcpostgres.WithPassword("test"),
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
	_, err = s.pool.Exec(context.Background(), `TRUNCATE cart.items, cart.checkouts`)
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

func TestNew_BadDSN(t *testing.T) {
	_, err := New(context.Background(), "postgres://bad:bad@127.0.0.1:1/none?sslmode=disable&connect_timeout=1")
	require.Error(t, err)
}

func TestNew_InvalidDSN(t *testing.T) {
	_, err := New(context.Background(), "::::not-a-valid-dsn::::")
	require.Error(t, err)
}

func TestAdd(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)

	require.NoError(t, s.Add(ctx, user, "SKU1", 3))
	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, uint32(3), items[0].Count)

	require.NoError(t, s.Add(ctx, user, "SKU1", 5))
	items, err = s.Items(ctx, user)
	require.NoError(t, err)
	require.Equal(t, uint32(8), items[0].Count)

	require.NoError(t, s.Set(ctx, user, "SKU1", 4294967295))
	err = s.Add(ctx, user, "SKU1", 1)
	require.ErrorIs(t, err, entity.ErrConflict)
	items, err = s.Items(ctx, user)
	require.NoError(t, err)
	require.Equal(t, uint32(4294967295), items[0].Count)
}

func TestSet(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)

	require.NoError(t, s.Set(ctx, user, "SKU1", 10))
	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Equal(t, uint32(10), items[0].Count)

	require.NoError(t, s.Set(ctx, user, "SKU1", 2))
	items, err = s.Items(ctx, user)
	require.NoError(t, err)
	require.Equal(t, uint32(2), items[0].Count)
}

func TestDelete(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)

	require.NoError(t, s.Set(ctx, user, "SKU1", 1))
	require.NoError(t, s.Set(ctx, user, "SKU2", 2))
	require.NoError(t, s.Delete(ctx, user, "SKU1"))
	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "SKU2", items[0].SKU)

	require.NoError(t, s.Delete(ctx, user, "NOPE"))
}

func TestClear(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)

	require.NoError(t, s.Set(ctx, user, "SKU1", 1))
	require.NoError(t, s.Set(ctx, user, "SKU2", 2))
	require.NoError(t, s.Clear(ctx, user))
	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestItems_Ordering(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)

	require.NoError(t, s.Set(ctx, user, "CCC", 1))
	require.NoError(t, s.Set(ctx, user, "AAA", 2))
	require.NoError(t, s.Set(ctx, user, "BBB", 3))
	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Equal(t, "AAA", items[0].SKU)
	require.Equal(t, "BBB", items[1].SKU)
	require.Equal(t, "CCC", items[2].SKU)

	other := uid(t)
	items, err = s.Items(ctx, other)
	require.NoError(t, err)
	require.NotNil(t, items)
	require.Empty(t, items)
}

func TestBeginCheckout_NewAttempt(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}, {SKU: "B", Count: 2}}

	id, co, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)
	require.Equal(t, req, id)
	require.Equal(t, user, co.UserID)
	require.Empty(t, co.OrderID)
	require.ElementsMatch(t, current, co.Items)
}

func TestBeginCheckout_EmptyCartConflict(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)

	_, _, err := s.BeginCheckout(ctx, user, req, nil)
	require.ErrorIs(t, err, entity.ErrConflict)
}

func TestBeginCheckout_ReplaySameRequest(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	_, _, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)

	id, co, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)
	require.Equal(t, req, id)
	require.Empty(t, co.OrderID)
	require.ElementsMatch(t, current, co.Items)
}

func TestBeginCheckout_ReplayChangedItemsConflict(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)

	_, _, err := s.BeginCheckout(ctx, user, req, []entity.Item{{SKU: "A", Count: 1}})
	require.NoError(t, err)

	_, _, err = s.BeginCheckout(ctx, user, req, []entity.Item{{SKU: "A", Count: 9}})
	require.ErrorIs(t, err, entity.ErrConflict)
}

func TestBeginCheckout_ResumeExistingPending(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req1 := uid(t)
	req2 := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	_, _, err := s.BeginCheckout(ctx, user, req1, current)
	require.NoError(t, err)

	id, co, err := s.BeginCheckout(ctx, user, req2, current)
	require.NoError(t, err)
	require.Equal(t, req1, id)
	require.Empty(t, co.OrderID)
	require.ElementsMatch(t, current, co.Items)
}

func TestBeginCheckout_CompletedReturnsOrderID(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	require.NoError(t, s.Set(ctx, user, "A", 1))
	_, _, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)

	orderID := uid(t)
	require.NoError(t, s.CompleteCheckout(ctx, user, req, req, orderID, current))

	id, co, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)
	require.Equal(t, req, id)
	require.Equal(t, orderID, co.OrderID)
	require.ElementsMatch(t, current, co.Items)
}

func TestCompleteCheckout_Success(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}, {SKU: "B", Count: 2}}

	require.NoError(t, s.Set(ctx, user, "A", 1))
	require.NoError(t, s.Set(ctx, user, "B", 2))
	_, _, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)

	orderID := uid(t)
	require.NoError(t, s.CompleteCheckout(ctx, user, req, req, orderID, current))

	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestCompleteCheckout_IdempotentSameOrderID(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	require.NoError(t, s.Set(ctx, user, "A", 1))
	_, _, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)

	orderID := uid(t)
	require.NoError(t, s.CompleteCheckout(ctx, user, req, req, orderID, current))

	require.NoError(t, s.CompleteCheckout(ctx, user, req, req, orderID, current))
}

func TestCompleteCheckout_ConflictDifferentOrderID(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	require.NoError(t, s.Set(ctx, user, "A", 1))
	_, _, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)

	require.NoError(t, s.CompleteCheckout(ctx, user, req, req, uid(t), current))

	err = s.CompleteCheckout(ctx, user, req, req, uid(t), current)
	require.ErrorIs(t, err, entity.ErrConflict)
}

func TestCompleteCheckout_ConflictItemsChanged(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	req := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	require.NoError(t, s.Set(ctx, user, "A", 1))
	_, _, err := s.BeginCheckout(ctx, user, req, current)
	require.NoError(t, err)

	require.NoError(t, s.Set(ctx, user, "A", 7))
	err = s.CompleteCheckout(ctx, user, req, req, uid(t), current)
	require.ErrorIs(t, err, entity.ErrConflict)
}

func TestCompleteCheckout_DistinctResponseID(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)
	attempt := uid(t)
	response := uid(t)
	current := []entity.Item{{SKU: "A", Count: 1}}

	require.NoError(t, s.Set(ctx, user, "A", 1))
	_, _, err := s.BeginCheckout(ctx, user, attempt, current)
	require.NoError(t, err)

	orderID := uid(t)
	require.NoError(t, s.CompleteCheckout(ctx, user, attempt, response, orderID, current))

	items, err := s.Items(ctx, user)
	require.NoError(t, err)
	require.Empty(t, items)

	id, co, err := s.BeginCheckout(ctx, user, response, current)
	require.NoError(t, err)
	require.Equal(t, response, id)
	require.Equal(t, orderID, co.OrderID)
}

func TestCompleteCheckout_MissingAttempt(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := uid(t)

	err := s.CompleteCheckout(ctx, user, uid(t), uid(t), uid(t), nil)
	require.Error(t, err)
}

func TestOperations_ClosedPoolError(t *testing.T) {
	s, err := New(context.Background(), testDSN)
	require.NoError(t, err)
	s.Close()
	ctx := context.Background()
	user := uid(t)

	require.Error(t, s.Add(ctx, user, "A", 1))
	require.Error(t, s.Set(ctx, user, "A", 1))
	require.Error(t, s.Delete(ctx, user, "A"))
	require.Error(t, s.Clear(ctx, user))
	_, err = s.Items(ctx, user)
	require.Error(t, err)
	_, _, err = s.BeginCheckout(ctx, user, uid(t), nil)
	require.Error(t, err)
	err = s.CompleteCheckout(ctx, user, uid(t), uid(t), uid(t), nil)
	require.Error(t, err)
	require.True(t, errors.Is(err, err))
}
