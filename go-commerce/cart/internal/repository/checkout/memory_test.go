package checkout

import (
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/stretchr/testify/require"
)

func TestMemory_PutGetPending(t *testing.T) {
	r := New()
	r.Lock()
	defer r.Unlock()

	_, ok := r.GetLocked("u", "r1")
	require.False(t, ok)

	_, _, ok = r.PendingLocked("u")
	require.False(t, ok)

	attempt := entity.Checkout{UserID: "u", Items: []entity.Item{{SKU: "A", Count: 1}}}
	r.PutLocked("u", "r1", attempt)

	got, ok := r.GetLocked("u", "r1")
	require.True(t, ok)
	require.Equal(t, "u", got.UserID)
	require.Len(t, got.Items, 1)

	reqID, pending, ok := r.PendingLocked("u")
	require.True(t, ok)
	require.Equal(t, "r1", reqID)
	require.Len(t, pending.Items, 1)
}

func TestMemory_CompleteClearsPending(t *testing.T) {
	r := New()
	r.Lock()
	defer r.Unlock()

	r.PutLocked("u", "r1", entity.Checkout{UserID: "u"})

	r.PutLocked("u", "r1", entity.Checkout{UserID: "u", OrderID: "o1"})

	_, _, ok := r.PendingLocked("u")
	require.False(t, ok)

	got, ok := r.GetLocked("u", "r1")
	require.True(t, ok)
	require.Equal(t, "o1", got.OrderID)
}

func TestMemory_PendingPointsToCompletedAttempt(t *testing.T) {
	r := New()
	r.Lock()
	defer r.Unlock()

	r.PutLocked("u", "r1", entity.Checkout{UserID: "u"})

	r.attempts[attemptKey{userID: "u", requestID: "r1"}] = entity.Checkout{UserID: "u", OrderID: "o1"}

	_, _, ok := r.PendingLocked("u")
	require.False(t, ok)
}

func TestMemory_PendingMissingAttempt(t *testing.T) {
	r := New()
	r.Lock()
	defer r.Unlock()

	r.pending["u"] = "ghost"
	_, _, ok := r.PendingLocked("u")
	require.False(t, ok)
}
