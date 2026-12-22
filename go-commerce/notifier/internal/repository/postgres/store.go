package postgres

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/repository/postgres/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
	q    *sqlc.Queries
}

type Delivery struct {
	Event entity.Event
	Chat  string
}

func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err = runMigrations(ctx, dsn); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool, q: sqlc.New(pool)}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Bind(ctx context.Context, userID, chatID string) error {
	return s.q.Bind(ctx, sqlc.BindParams{UserID: userID, ChatID: chatID})
}

func (s *Store) Accept(ctx context.Context, event entity.Event) error {
	affected, err := s.q.AcceptEvent(ctx, sqlc.AcceptEventParams{
		EventID:  event.ID,
		UserID:   event.UserID,
		OrderID:  event.OrderID,
		Sequence: strconv.FormatInt(event.Sequence, 10),
		Status:   event.Status,
	})
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	old, err := s.q.GetInboxEvent(ctx, event.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return entity.ErrConflict
	}
	if err != nil {
		return err
	}
	sequence, err := strconv.ParseInt(old.Sequence, 10, 64)
	if err != nil {
		return err
	}
	stored := entity.Event{ID: old.EventID, UserID: old.UserID, OrderID: old.OrderID, Sequence: sequence, Status: old.Status}
	if stored != event {
		return entity.ErrConflict
	}
	return nil
}

func (s *Store) Claim(ctx context.Context, lease time.Duration) (Delivery, bool, error) {
	row, err := s.q.ClaimEvent(ctx, lease.Seconds())
	if errors.Is(err, pgx.ErrNoRows) {
		return Delivery{}, false, nil
	}
	if err != nil {
		return Delivery{}, false, err
	}
	if row.Chat == "" {
		return Delivery{}, true, nil
	}
	sequence, err := strconv.ParseInt(row.Sequence, 10, 64)
	if err != nil {
		return Delivery{}, false, err
	}
	return Delivery{
		Event: entity.Event{ID: row.EventID, UserID: row.UserID, OrderID: row.OrderID, Sequence: sequence, Status: row.Status},
		Chat:  row.Chat,
	}, true, nil
}

func (s *Store) Done(ctx context.Context, id string) error {
	return s.q.MarkDone(ctx, id)
}

func (s *Store) Retry(ctx context.Context, id string, delay time.Duration) error {
	return s.q.MarkRetry(ctx, sqlc.MarkRetryParams{EventID: id, DelaySeconds: delay.Seconds()})
}
