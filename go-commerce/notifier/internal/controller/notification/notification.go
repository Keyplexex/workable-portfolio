package notification

import (
	"context"
	"errors"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	notifierpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/notifier/api/v1"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

const internalError = "internal error"

type notificationService interface {
	Bind(...any) error
	Notify(context.Context, entity.Event) error
}

type Controller struct {
	service notificationService
}

func New(service notificationService) *Controller {
	return &Controller{service: service}
}

func (c *Controller) BindTelegram(ctx context.Context, request *notifierpb.BindTelegramRequest) (*emptypb.Empty, error) {
	if !validation.UUID(request.GetUserId()) || !validation.ChatID(request.GetChatId()) {
		return nil, status.Error(codes.InvalidArgument, "invalid Telegram binding")
	}
	userID, err := authn.OwnUser(ctx, request.GetUserId())
	if err != nil {
		return nil, err
	}
	if err = c.service.Bind(ctx, userID, request.GetChatId()); err != nil {
		return nil, status.Error(codes.Internal, internalError)
	}
	return &emptypb.Empty{}, nil
}

func (c *Controller) SendOrderStatusChangedNotification(ctx context.Context, request *notifierpb.OrderStatusChangedNotificationRequest) (*emptypb.Empty, error) {
	if !validation.UUID(request.GetEventId()) || !validation.UUID(request.GetOrderId()) || !validation.UUID(request.GetUserId()) || !validStatus(request.GetStatus()) || request.GetSequence() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid notification")
	}
	err := c.service.Notify(ctx, entity.Event{ID: identity.Normalize(request.GetEventId()), OrderID: identity.Normalize(request.GetOrderId()), UserID: identity.Normalize(request.GetUserId()), Sequence: request.GetSequence(), Status: request.GetStatus()})
	if err != nil {
		if errors.Is(err, entity.ErrConflict) {
			return nil, status.Error(codes.AlreadyExists, entity.ErrConflict.Error())
		}
		if errors.Is(err, entity.ErrUnavailable) {
			return nil, status.Error(codes.Unavailable, entity.ErrUnavailable.Error())
		}
		return nil, status.Error(codes.Internal, internalError)
	}
	return &emptypb.Empty{}, nil
}

func validStatus(value string) bool {
	switch value {
	case "awaiting_payment", "paid", "cancelled", "failed":
		return true
	default:
		return false
	}
}
