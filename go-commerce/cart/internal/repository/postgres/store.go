package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/repository/postgres/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errInvalidCheckoutPayload = errors.New("invalid checkout payload")

type Store struct {
	pool *pgxpool.Pool
	q    *sqlc.Queries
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

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) Add(ctx context.Context, userID, sku string, count uint32) error {
	affected, err := s.q.Add(ctx, sqlc.AddParams{UserID: userID, Sku: sku, Count: int64(count)})
	if err != nil {
		return err
	}
	if affected == 0 {
		return entity.ErrConflict
	}
	return nil
}

func (s *Store) Set(ctx context.Context, userID, sku string, count uint32) error {
	return s.q.Set(ctx, sqlc.SetParams{UserID: userID, Sku: sku, Count: int64(count)})
}

func (s *Store) Delete(ctx context.Context, userID, sku string) error {
	return s.q.Delete(ctx, sqlc.DeleteParams{UserID: userID, Sku: sku})
}

func (s *Store) Clear(ctx context.Context, userID string) error {
	return s.q.Clear(ctx, userID)
}

func (s *Store) Items(ctx context.Context, userID string) ([]entity.Item, error) {
	rows, err := s.q.Items(ctx, userID)
	if err != nil {
		return nil, err
	}
	items := make([]entity.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, entity.Item{SKU: row.Sku, Count: uint32(row.Count)})
	}
	return items, nil
}

func (s *Store) BeginCheckout(ctx context.Context, userID, requestID string, current []entity.Item) (string, entity.Checkout, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", entity.Checkout{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if err = lockCartTx(ctx, q, userID); err != nil {
		return "", entity.Checkout{}, err
	}
	row, err := q.GetCheckoutByRequest(ctx, sqlc.GetCheckoutByRequestParams{UserID: userID, RequestID: requestID})
	if err == nil {
		var items []entity.Item
		if json.Unmarshal(row.Items, &items) != nil {
			return "", entity.Checkout{}, errInvalidCheckoutPayload
		}
		if row.OrderID != "" {
			return requestID, entity.Checkout{UserID: userID, Items: items, OrderID: row.OrderID}, tx.Commit(ctx)
		}
		if !sameItems(items, current) {
			return "", entity.Checkout{}, entity.ErrConflict
		}
		return requestID, entity.Checkout{UserID: userID, Items: items}, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", entity.Checkout{}, err
	}
	pending, err := q.GetPendingCheckout(ctx, userID)
	if err == nil {
		var items []entity.Item
		if json.Unmarshal(pending.Items, &items) != nil {
			return "", entity.Checkout{}, errInvalidCheckoutPayload
		}
		return pending.RequestID, entity.Checkout{UserID: userID, Items: items}, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", entity.Checkout{}, err
	}
	if len(current) == 0 {
		return "", entity.Checkout{}, entity.ErrConflict
	}
	payload, err := json.Marshal(current)
	if err != nil {
		return "", entity.Checkout{}, err
	}
	if err = q.InsertCheckout(ctx, sqlc.InsertCheckoutParams{UserID: userID, RequestID: requestID, Items: payload}); err != nil {
		return "", entity.Checkout{}, err
	}
	return requestID, entity.Checkout{UserID: userID, Items: current}, tx.Commit(ctx)
}

func (s *Store) CompleteCheckout(ctx context.Context, userID, attemptID, responseID, orderID string, items []entity.Item) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if err = lockCartTx(ctx, q, userID); err != nil {
		return err
	}
	existing, err := q.GetCheckoutOrderForUpdate(ctx, sqlc.GetCheckoutOrderForUpdateParams{UserID: userID, RequestID: attemptID})
	if err != nil {
		return err
	}
	if existing != "" {
		if existing != orderID {
			return entity.ErrConflict
		}
		return tx.Commit(ctx)
	}
	rows, err := q.ItemsForUpdate(ctx, userID)
	if err != nil {
		return err
	}
	current := make([]entity.Item, 0, len(rows))
	for _, row := range rows {
		current = append(current, entity.Item{SKU: row.Sku, Count: uint32(row.Count)})
	}
	if !sameItems(items, current) {
		return entity.ErrConflict
	}
	if err = q.SetCheckoutOrder(ctx, sqlc.SetCheckoutOrderParams{UserID: userID, RequestID: attemptID, OrderID: &orderID}); err != nil {
		return err
	}
	if responseID != attemptID {
		payload, marshalErr := json.Marshal(items)
		if marshalErr != nil {
			return marshalErr
		}
		if err = q.InsertCompletedCheckout(ctx, sqlc.InsertCompletedCheckoutParams{UserID: userID, RequestID: responseID, Items: payload, OrderID: &orderID}); err != nil {
			return err
		}
	}
	if err = q.Clear(ctx, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func lockCartTx(ctx context.Context, q *sqlc.Queries, userID string) error {
	if err := q.LockCart(ctx, userID); err != nil {
		return err
	}
	_, err := q.AcquireCartLock(ctx, userID)
	return err
}

func sameItems(left, right []entity.Item) bool {
	left, right = slices.Clone(left), slices.Clone(right)
	sort.Slice(left, func(i, j int) bool { return left[i].SKU < left[j].SKU })
	sort.Slice(right, func(i, j int) bool { return right[i].SKU < right[j].SKU })
	return slices.EqualFunc(left, right, func(a, b entity.Item) bool { return a.SKU == b.SKU && a.Count == b.Count })
}
