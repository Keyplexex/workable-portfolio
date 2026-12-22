package notification

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/repository/postgres"
	"github.com/stretchr/testify/require"
)

type fakeSender struct {
	calls int
	err   error
}

func (f *fakeSender) Send(context.Context, string, string) error {
	f.calls++
	return f.err
}

type fakeRepo struct {
	accepted  []entity.Event
	acceptErr error
	bound     [][2]string
	bindErr   error
	queue     []postgres.Delivery
	claimErr  error
	done      []string
	retried   []string
}

func (f *fakeRepo) Bind(_ context.Context, userID, chatID string) error {
	f.bound = append(f.bound, [2]string{userID, chatID})
	return f.bindErr
}

func (f *fakeRepo) Accept(_ context.Context, event entity.Event) error {
	if f.acceptErr != nil {
		return f.acceptErr
	}
	f.accepted = append(f.accepted, event)
	return nil
}

func (f *fakeRepo) Claim(context.Context, time.Duration) (postgres.Delivery, bool, error) {
	if f.claimErr != nil {
		return postgres.Delivery{}, false, f.claimErr
	}
	if len(f.queue) == 0 {
		return postgres.Delivery{}, false, nil
	}
	d := f.queue[0]
	f.queue = f.queue[1:]
	return d, true, nil
}

func (f *fakeRepo) Done(_ context.Context, id string) error {
	f.done = append(f.done, id)
	return nil
}

func (f *fakeRepo) Retry(_ context.Context, id string, _ time.Duration) error {
	f.retried = append(f.retried, id)
	return nil
}

func TestRepositoryModeNotifyDelegatesToAccept(t *testing.T) {
	repo := &fakeRepo{}
	service := New(&fakeSender{}, repo)
	event := entity.Event{ID: "e", UserID: "u", OrderID: "o", Status: "paid"}
	require.NoError(t, service.Notify(context.Background(), event))
	require.Equal(t, []entity.Event{event}, repo.accepted)
}

func TestRepositoryModeBindDelegates(t *testing.T) {
	repo := &fakeRepo{}
	service := New(&fakeSender{}, repo)
	require.NoError(t, service.Bind(context.Background(), "user", "42"))
	require.Equal(t, [][2]string{{"user", "42"}}, repo.bound)
}

func TestDeliverSuccessMarksDone(t *testing.T) {
	repo := &fakeRepo{queue: []postgres.Delivery{{Event: entity.Event{ID: "e1", OrderID: "o", UserID: "u", Status: "paid"}, Chat: "1001"}}}
	sender := &fakeSender{}
	service := New(sender, repo)
	service.deliver(context.Background())
	require.Equal(t, 1, sender.calls)
	require.Equal(t, []string{"e1"}, repo.done)
	require.Empty(t, repo.retried)
}

func TestDeliverFailureSchedulesRetry(t *testing.T) {
	repo := &fakeRepo{queue: []postgres.Delivery{{Event: entity.Event{ID: "e2"}, Chat: "1001"}}}
	sender := &fakeSender{err: errors.New("boom")}
	service := New(sender, repo)
	service.deliver(context.Background())
	require.Equal(t, []string{"e2"}, repo.retried)
	require.Empty(t, repo.done)
}

func TestDeliverNoWorkIsNoop(t *testing.T) {
	repo := &fakeRepo{}
	sender := &fakeSender{}
	service := New(sender, repo)
	service.deliver(context.Background())
	require.Zero(t, sender.calls)
	require.Empty(t, repo.done)
	require.Empty(t, repo.retried)
}

func TestDeliverClaimErrorIsNoop(t *testing.T) {
	repo := &fakeRepo{claimErr: errors.New("db down")}
	sender := &fakeSender{}
	service := New(sender, repo)
	service.deliver(context.Background())
	require.Zero(t, sender.calls)
}

func TestRunDeliversThenStopsOnCancel(t *testing.T) {
	repo := &fakeRepo{queue: []postgres.Delivery{{Event: entity.Event{ID: "e3"}, Chat: "1001"}}}
	sender := &fakeSender{}
	service := New(sender, repo)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	service.Run(ctx)
	require.Equal(t, []string{"e3"}, repo.done)
}

func TestRunLegacyIsNoop(t *testing.T) {

	service := New(&fakeSender{}, &legacyStub{})
	service.Run(context.Background())
}

type legacyStub struct{}

func (legacyStub) Bind(string, string)        {}
func (legacyStub) Chat(string) (string, bool) { return "", false }
func (legacyStub) Sent(string) bool           { return false }
func (legacyStub) MarkSent(string)            {}
