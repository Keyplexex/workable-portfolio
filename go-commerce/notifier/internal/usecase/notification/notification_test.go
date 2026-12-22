package notification_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/repository/binding"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/usecase/notification"
)

type delivery struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (d *delivery) Send(_ context.Context, _, _ string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	return d.err
}

func TestFailedDeliveryCanBeRetried(t *testing.T) {
	t.Parallel()
	repository := binding.New()
	sender := &delivery{err: errors.New("telegram unavailable")}
	service := notification.New(sender, repository)
	service.Bind("user", "1001")
	event := entity.Event{ID: "event", UserID: "user", OrderID: "order", Status: "paid"}
	if err := service.Notify(t.Context(), event); err == nil {
		t.Fatal("expected delivery failure")
	}
	if repository.Sent(event.ID) {
		t.Fatal("failed delivery was marked sent")
	}
	sender.err = nil
	for range 2 {
		if err := service.Notify(t.Context(), event); err != nil {
			t.Fatal(err)
		}
	}
	if sender.calls != 2 || !repository.Sent(event.ID) {
		t.Fatalf("expected one failure and one successful delivery, got %d calls", sender.calls)
	}
}

func TestConcurrentRetriesSendOnce(t *testing.T) {
	t.Parallel()
	sender := &delivery{}
	service := notification.New(sender, binding.New())
	service.Bind("user", "1001")
	event := entity.Event{ID: "event", UserID: "user", OrderID: "order", Status: "paid"}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := service.Notify(t.Context(), event); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if sender.calls != 1 {
		t.Fatalf("expected one delivery, got %d", sender.calls)
	}
}

func TestUnboundUserDoesNotConsumeEvent(t *testing.T) {
	t.Parallel()
	sender := &delivery{}
	service := notification.New(sender, binding.New())
	event := entity.Event{ID: "event", UserID: "user", OrderID: "order", Status: "paid"}
	if err := service.Notify(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 {
		t.Fatal("sent notification without a binding")
	}
	service.Bind("user", "1001")
	if err := service.Notify(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 1 {
		t.Fatal("event could not be delivered after binding")
	}
}
