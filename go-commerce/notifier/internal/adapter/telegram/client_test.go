package telegram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/stretchr/testify/require"
)

func TestSendSuccess(t *testing.T) {
	var gotPath string
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		gotBody = string(buf)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := New(server.URL+"/", "tok")
	require.NoError(t, client.Send(context.Background(), "1001", "hello"))
	require.Equal(t, "/bottok/sendMessage", gotPath)
	require.Contains(t, gotBody, "1001")
	require.Contains(t, gotBody, "hello")
}

func TestSendNon2xxIsDependencyError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	client := New(server.URL, "tok")
	require.ErrorIs(t, client.Send(context.Background(), "1001", "hi"), entity.ErrDependency)
}

func TestSendTransportErrorIsUnavailable(t *testing.T) {
	client := New("http://127.0.0.1:1", "tok")
	require.ErrorIs(t, client.Send(context.Background(), "1001", "hi"), entity.ErrUnavailable)
}

func TestSendCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := New("http://127.0.0.1:1", "tok")
	err := client.Send(ctx, "1001", "hi")
	require.Error(t, err)
	require.False(t, errors.Is(err, entity.ErrInvalid))
}
