package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

var testDSN string

func TestMain(m *testing.M) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("notifier"),
		tcpostgres.WithUsername("test"),
		tcpostgres.WithPassword("test"),
		tcpostgres.BasicWaitStrategies(),
	)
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
	_, err = s.pool.Exec(context.Background(), `TRUNCATE notifier.inbox, notifier.bindings`)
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

func state(t *testing.T, s *Store, eventID string) (string, *string) {
	t.Helper()
	var st string
	var chat *string
	err := s.pool.QueryRow(context.Background(), `SELECT state, chat_id::text FROM notifier.inbox WHERE event_id=$1`, eventID).Scan(&st, &chat)
	require.NoError(t, err)
	return st, chat
}

func TestStoreBindAndRebind(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	user := uid(t)
	require.NoError(t, s.Bind(ctx, user, "100"))
	var chat string
	require.NoError(t, s.pool.QueryRow(ctx, `SELECT chat_id::text FROM notifier.bindings WHERE user_id=$1`, user).Scan(&chat))
	require.Equal(t, "100", chat)

	require.NoError(t, s.Bind(ctx, user, "200"))
	require.NoError(t, s.pool.QueryRow(ctx, `SELECT chat_id::text FROM notifier.bindings WHERE user_id=$1`, user).Scan(&chat))
	require.Equal(t, "200", chat)
}

func TestStoreAcceptWithBindingIsDeliverable(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	user := uid(t)
	require.NoError(t, s.Bind(ctx, user, "777"))
	event := entity.Event{ID: uid(t), UserID: user, OrderID: uid(t), Sequence: 1, Status: "paid"}
	require.NoError(t, s.Accept(ctx, event))

	st, chat := state(t, s, event.ID)
	require.Equal(t, "pending", st)
	require.NotNil(t, chat)
	require.Equal(t, "777", *chat)

	d, ok, err := s.Claim(ctx, 10*time.Second)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, d.Event.ID)
	require.Equal(t, "777", d.Chat)

	require.NoError(t, s.Done(ctx, event.ID))
	st, _ = state(t, s, event.ID)
	require.Equal(t, "processed", st)
}

func TestStoreAcceptWithoutBindingIsSkipped(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	event := entity.Event{ID: uid(t), UserID: uid(t), OrderID: uid(t), Sequence: 1, Status: "paid"}
	require.NoError(t, s.Accept(ctx, event))

	st, chat := state(t, s, event.ID)
	require.Equal(t, "processed", st)
	require.Nil(t, chat)

	require.NoError(t, s.Bind(ctx, event.UserID, "900"))
	_, ok, err := s.Claim(ctx, 10*time.Second)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestStoreAcceptReplayIsIdempotentAndRejectsChangedPayload(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	user := uid(t)
	require.NoError(t, s.Bind(ctx, user, "555"))
	event := entity.Event{ID: uid(t), UserID: user, OrderID: uid(t), Sequence: 1, Status: "paid"}
	require.NoError(t, s.Accept(ctx, event))

	require.NoError(t, s.Accept(ctx, event))

	changed := event
	changed.OrderID = uid(t)
	require.ErrorIs(t, s.Accept(ctx, changed), entity.ErrConflict)
}

func TestStoreClaimRetryReleasesForRedelivery(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	user := uid(t)
	require.NoError(t, s.Bind(ctx, user, "321"))
	event := entity.Event{ID: uid(t), UserID: user, OrderID: uid(t), Sequence: 1, Status: "paid"}
	require.NoError(t, s.Accept(ctx, event))

	_, ok, err := s.Claim(ctx, 10*time.Second)
	require.NoError(t, err)
	require.True(t, ok)

	_, ok, err = s.Claim(ctx, 10*time.Second)
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, s.Retry(ctx, event.ID, 0))
	d, ok, err := s.Claim(ctx, 10*time.Second)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, d.Event.ID)
}

func TestStoreClaimReclaimsExpiredLease(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	user := uid(t)
	require.NoError(t, s.Bind(ctx, user, "111"))
	event := entity.Event{ID: uid(t), UserID: user, OrderID: uid(t), Sequence: 1, Status: "paid"}
	require.NoError(t, s.Accept(ctx, event))

	_, ok, err := s.Claim(ctx, -time.Second)
	require.NoError(t, err)
	require.True(t, ok)

	d, ok, err := s.Claim(ctx, 10*time.Second)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, event.ID, d.Event.ID)
}

func TestStoreNewRejectsBadDSN(t *testing.T) {
	_, err := New(context.Background(), "postgres://bad:bad@127.0.0.1:1/none?sslmode=disable&connect_timeout=1")
	require.Error(t, err)
	require.False(t, errors.Is(err, pgx.ErrNoRows))
}
