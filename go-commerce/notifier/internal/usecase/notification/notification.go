package notification

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/repository/postgres"
)

const (
	pollInterval = 50 * time.Millisecond
	claimLease   = 10 * time.Second
	sendTimeout  = 5 * time.Second
	retryDelay   = 500 * time.Millisecond
)

type sender interface {
	Send(context.Context, string, string) error
}
type repository interface {
	Bind(context.Context, string, string) error
	Accept(context.Context, entity.Event) error
	Claim(context.Context, time.Duration) (postgres.Delivery, bool, error)
	Done(context.Context, string) error
	Retry(context.Context, string, time.Duration) error
}
type legacyRepository interface {
	Bind(string, string)
	Chat(string) (string, bool)
	Sent(string) bool
	MarkSent(string)
}

type Service struct {
	sender     sender
	repository repository
	legacy     legacyRepository
	mu         sync.Mutex
}

func New(sender sender, value any) *Service {
	if repo, ok := value.(repository); ok {
		return &Service{sender: sender, repository: repo}
	}
	return &Service{sender: sender, legacy: value.(legacyRepository)}
}
func (s *Service) Bind(arguments ...any) error {
	if s.legacy != nil {
		s.legacy.Bind(arguments[0].(string), arguments[1].(string))
		return nil
	}
	return s.repository.Bind(arguments[0].(context.Context), arguments[1].(string), arguments[2].(string))
}
func (s *Service) Notify(ctx context.Context, event entity.Event) error {
	if s.legacy == nil {
		return s.repository.Accept(ctx, event)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	chat, exists := s.legacy.Chat(event.UserID)
	if !exists || s.legacy.Sent(event.ID) {
		return nil
	}
	message := fmt.Sprintf("order_id=%s user_id=%s status=%s", event.OrderID, event.UserID, event.Status)
	if err := s.sender.Send(ctx, chat, message); err != nil {
		return err
	}
	s.legacy.MarkSent(event.ID)
	return nil
}
func (s *Service) Run(ctx context.Context) {
	if s.repository == nil {
		return
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.deliver(ctx)
		}
	}
}
func (s *Service) deliver(ctx context.Context) {
	delivery, ok, err := s.repository.Claim(ctx, claimLease)
	if err != nil || !ok || delivery.Event.ID == "" {
		return
	}
	message := fmt.Sprintf("order_id=%s user_id=%s status=%s", delivery.Event.OrderID, delivery.Event.UserID, delivery.Event.Status)
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	err = s.sender.Send(sendCtx, delivery.Chat, message)
	cancel()
	if err == nil {
		_ = s.repository.Done(ctx, delivery.Event.ID)
		return
	}
	_ = s.repository.Retry(ctx, delivery.Event.ID, retryDelay)
}
