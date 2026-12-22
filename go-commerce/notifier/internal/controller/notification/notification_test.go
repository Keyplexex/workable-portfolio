package notification

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	notifierpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/notifier/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	validUser  = "01900000-0000-7000-8000-000000000011"
	validOrder = "01900000-0000-7000-8000-000000000012"
	validEvent = "01900000-0000-7000-8000-000000000010"
)

type fakeService struct {
	bindErr   error
	notifyErr error
	bound     bool
	notified  entity.Event
}

func (f *fakeService) Bind(args ...any) error {
	f.bound = true
	return f.bindErr
}

func (f *fakeService) Notify(_ context.Context, event entity.Event) error {
	f.notified = event
	return f.notifyErr
}

func TestBindTelegramValid(t *testing.T) {
	svc := &fakeService{}
	_, err := New(svc).BindTelegram(authn.WithPrincipal(t.Context(), authn.Principal{UserID: validUser, Roles: []string{authn.Customer}}, ""), &notifierpb.BindTelegramRequest{UserId: validUser, ChatId: "1001"})
	require.NoError(t, err)
	require.True(t, svc.bound)
}

func TestBindTelegramInvalid(t *testing.T) {
	_, err := New(&fakeService{}).BindTelegram(context.Background(), &notifierpb.BindTelegramRequest{UserId: "nope", ChatId: "0"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestBindTelegramServiceError(t *testing.T) {
	svc := &fakeService{bindErr: errors.New("db connection details")}
	_, err := New(svc).BindTelegram(authn.WithPrincipal(t.Context(), authn.Principal{UserID: validUser, Roles: []string{authn.Customer}}, ""), &notifierpb.BindTelegramRequest{UserId: validUser, ChatId: "1001"})
	require.Equal(t, codes.Internal, status.Code(err))
	require.Equal(t, "internal error", status.Convert(err).Message())
}

func TestSendNotificationValid(t *testing.T) {
	svc := &fakeService{}
	_, err := New(svc).SendOrderStatusChangedNotification(context.Background(), &notifierpb.OrderStatusChangedNotificationRequest{
		EventId: validEvent, OrderId: validOrder, UserId: validUser, Status: "paid", Sequence: 1,
	})
	require.NoError(t, err)
	require.Equal(t, "paid", svc.notified.Status)
	require.EqualValues(t, 1, svc.notified.Sequence)
}

func TestSendNotificationInvalid(t *testing.T) {
	for _, req := range []*notifierpb.OrderStatusChangedNotificationRequest{
		{EventId: "x", OrderId: validOrder, UserId: validUser, Status: "paid", Sequence: 1},
		{EventId: validEvent, OrderId: validOrder, UserId: validUser, Status: "unknown", Sequence: 1},
		{EventId: validEvent, OrderId: validOrder, UserId: validUser, Status: "paid", Sequence: 0},
		{EventId: validEvent, OrderId: validOrder, UserId: validUser, Status: "paid", Sequence: -1},
	} {
		_, err := New(&fakeService{}).SendOrderStatusChangedNotification(context.Background(), req)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
}

func TestSendNotificationErrorMapping(t *testing.T) {
	cases := []struct {
		cause   error
		code    codes.Code
		message string
	}{
		{entity.ErrConflict, codes.AlreadyExists, entity.ErrConflict.Error()},
		{entity.ErrUnavailable, codes.Unavailable, entity.ErrUnavailable.Error()},
		{entity.ErrInvalid, codes.Internal, "internal error"},
	}
	for _, test := range cases {
		svc := &fakeService{notifyErr: fmt.Errorf("db connection details: %w", test.cause)}
		_, err := New(svc).SendOrderStatusChangedNotification(context.Background(), &notifierpb.OrderStatusChangedNotificationRequest{
			EventId: validEvent, OrderId: validOrder, UserId: validUser, Status: "paid", Sequence: 1,
		})
		result := status.Convert(err)
		require.Equal(t, test.code, result.Code())
		require.Equal(t, test.message, result.Message())
	}
}

func TestValidStatus(t *testing.T) {
	for _, s := range []string{"awaiting_payment", "paid", "cancelled", "failed"} {
		require.True(t, validStatus(s))
	}
	require.False(t, validStatus("bogus"))
}
