package cart

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMemory_SetGetDeleteClear(t *testing.T) {
	r := New()
	r.Lock()
	defer r.Unlock()

	require.Empty(t, r.ItemsLocked("u"))
	require.Equal(t, uint32(0), r.CountLocked("u", "A"))

	r.SetLocked("u", "A", 3)
	r.SetLocked("u", "B", 5)
	require.Equal(t, uint32(3), r.CountLocked("u", "A"))
	require.Len(t, r.ItemsLocked("u"), 2)

	r.SetLocked("u", "A", 7)
	require.Equal(t, uint32(7), r.CountLocked("u", "A"))

	r.DeleteLocked("u", "A")
	require.Equal(t, uint32(0), r.CountLocked("u", "A"))
	require.Len(t, r.ItemsLocked("u"), 1)

	r.ClearLocked("u")
	require.Empty(t, r.ItemsLocked("u"))
}
