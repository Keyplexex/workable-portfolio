package postgres

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/repository/postgres/sqlc"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/validation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	statusAwaiting = "ORDER_STATUS_AWAITING_PAYMENT"
	statusPending  = "ORDER_STATUS_PAYMENT_PENDING"
	statusPaid     = "ORDER_STATUS_PAID"
	statusCanceled = "ORDER_STATUS_CANCELLED"
	statusFailed   = "ORDER_STATUS_FAILED"
	currencyRUB    = "RUB"

	paymentPending   = "PAYMENT_STATUS_PENDING"
	paymentSucceeded = "PAYMENT_STATUS_SUCCEEDED"
	paymentDeclined  = "PAYMENT_STATUS_DECLINED"

	maxOrderTotal = 4294967295
)

type Store struct {
	pool *pgxpool.Pool
	q    *sqlc.Queries
}

type Event struct {
	ID       string
	OrderID  string
	UserID   string
	Sequence int64
	Status   string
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

func (s *Store) Create(ctx context.Context, product entity.Product) error {
	affected, err := s.q.CreateProduct(ctx, sqlc.CreateProductParams{Sku: product.SKU, Name: product.Name, Price: int64(product.Price), Active: product.Active})
	if err != nil {
		return err
	}
	if affected == 0 {
		return entity.ErrDuplicateSKU
	}
	return s.q.CreateStock(ctx, product.SKU)
}

func (s *Store) Get(ctx context.Context, sku string) (entity.Product, error) {
	p, err := s.q.GetProduct(ctx, sku)
	if errors.Is(err, pgx.ErrNoRows) {
		return entity.Product{}, entity.ErrMissing
	}
	if err != nil {
		return entity.Product{}, err
	}
	return entity.Product{SKU: p.Sku, Name: p.Name, Price: uint32(p.Price), Active: p.Active}, nil
}

func (s *Store) Update(ctx context.Context, p entity.Product) error {
	affected, err := s.q.UpdateProduct(ctx, sqlc.UpdateProductParams{Sku: p.SKU, Name: p.Name, Price: int64(p.Price), Active: p.Active})
	if err != nil {
		return err
	}
	if affected == 0 {
		return entity.ErrMissing
	}
	return nil
}

func (s *Store) List(ctx context.Context, after string, limit uint32) ([]entity.Product, string) {
	rows, err := s.q.ListProducts(ctx, sqlc.ListProductsParams{After: after, PageLimit: int32(limit + 1)})
	if err != nil {
		return nil, ""
	}
	result := make([]entity.Product, 0, len(rows))
	for _, p := range rows {
		result = append(result, entity.Product{SKU: p.Sku, Name: p.Name, Price: uint32(p.Price), Active: p.Active})
	}
	next := ""
	if len(result) > int(limit) {
		result = result[:limit]
		next = result[len(result)-1].SKU
	}
	return result, next
}

func (s *Store) Stock(ctx context.Context, sku string) uint64 {
	count, err := s.q.Stock(ctx, sku)
	if err != nil {
		return 0
	}
	return uint64(count)
}

func (s *Store) SetStock(ctx context.Context, sku string, count uint64) error {
	affected, err := s.q.SetStock(ctx, sqlc.SetStockParams{Available: int64(count), Sku: sku, MaxStock: int64(validation.MaxStockCount)})
	if err != nil {
		return err
	}
	if affected == 0 {
		return entity.ErrState
	}
	return nil
}

func (s *Store) Receipt(ctx context.Context, operationID string) (string, uint64, bool) {
	row, err := s.q.GetReceipt(ctx, operationID)
	if err != nil {
		return "", 0, false
	}
	return row.Sku, uint64(row.Count), true
}

func (s *Store) Receive(ctx context.Context, operationID, sku string, count uint64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	affected, err := q.InsertReceipt(ctx, sqlc.InsertReceiptParams{OperationID: operationID, Sku: sku, Count: int64(count)})
	if err != nil {
		return err
	}
	if affected == 0 {
		old, oldErr := q.GetReceipt(ctx, operationID)
		if oldErr != nil {
			return oldErr
		}
		if old.Sku != sku || uint64(old.Count) != count {
			return entity.ErrConflict
		}
		return tx.Commit(ctx)
	}
	affected, err = q.ReceiveStock(ctx, sqlc.ReceiveStockParams{Count: int64(count), Sku: sku, MaxStock: int64(validation.MaxStockCount)})
	if err != nil {
		return err
	}
	if affected == 0 {
		return entity.ErrState
	}
	return tx.Commit(ctx)
}

func (s *Store) CreateOrder(ctx context.Context, userID, requestID string, requested []entity.Item) (entity.Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return entity.Order{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	payload, _ := json.Marshal(requested)
	affected, err := q.InsertOrderRequest(ctx, sqlc.InsertOrderRequestParams{UserID: userID, RequestID: requestID, Items: payload})
	if err != nil {
		return entity.Order{}, err
	}
	if affected == 0 {
		stored, storedErr := q.GetOrderRequestForUpdate(ctx, sqlc.GetOrderRequestForUpdateParams{UserID: userID, RequestID: requestID})
		if storedErr != nil {
			return entity.Order{}, storedErr
		}
		var previous []entity.Item
		if json.Unmarshal(stored.Items, &previous) != nil || !sameItems(previous, requested) {
			return entity.Order{}, entity.ErrConflict
		}
		if stored.OrderID == "" {
			return entity.Order{}, entity.ErrConflict
		}
		order, loadErr := loadOrder(ctx, q, stored.OrderID, false)
		if loadErr != nil {
			return entity.Order{}, loadErr
		}
		return order, tx.Commit(ctx)
	}
	items := make([]entity.Item, 0, len(requested))
	var total uint64
	for _, item := range requested {
		p, getErr := q.GetProduct(ctx, item.SKU)
		if errors.Is(getErr, pgx.ErrNoRows) {
			return entity.Order{}, entity.ErrMissing
		} else if getErr != nil {
			return entity.Order{}, getErr
		}
		if !p.Active {
			return entity.Order{}, entity.ErrState
		}
		line := uint64(p.Price) * uint64(item.Count)
		if total+line > maxOrderTotal {
			return entity.Order{}, entity.ErrState
		}
		total += line
		items = append(items, entity.Item{SKU: item.SKU, Count: item.Count, Name: p.Name, Price: uint32(p.Price)})
	}
	slices.SortFunc(items, func(a, b entity.Item) int { return cmp.Compare(a.SKU, b.SKU) })
	for _, item := range items {
		reserved, reserveErr := q.ReserveStock(ctx, sqlc.ReserveStockParams{Count: int64(item.Count), Sku: item.SKU})
		if reserveErr != nil {
			return entity.Order{}, reserveErr
		}
		if reserved == 0 {
			return entity.Order{}, entity.ErrStock
		}
	}
	now := time.Now().UTC()
	order := entity.Order{ID: identity.New(), UserID: userID, Status: statusAwaiting, Items: items, Total: total, Currency: currencyRUB, CreatedAt: now, UpdatedAt: now, History: []entity.Transition{{Status: statusAwaiting, OccurredAt: now}}}
	if err = saveOrder(ctx, q, order); err != nil {
		return entity.Order{}, err
	}
	orderID := order.ID
	if err = q.SetOrderRequestOrderID(ctx, sqlc.SetOrderRequestOrderIDParams{UserID: userID, RequestID: requestID, OrderID: &orderID}); err != nil {
		return entity.Order{}, err
	}
	if err = insertEvent(ctx, q, order, "awaiting_payment"); err != nil {
		return entity.Order{}, err
	}
	return order, tx.Commit(ctx)
}

func (s *Store) OwnsOrder(ctx context.Context, userID, orderID string) (bool, error) {
	const query = `SELECT EXISTS (SELECT 1 FROM loms.orders WHERE user_id = $1 AND id = $2)`
	var owns bool
	err := s.pool.QueryRow(ctx, query, userID, orderID).Scan(&owns)
	return owns, err
}

func (s *Store) Order(ctx context.Context, id string) (entity.Order, error) {
	return loadOrder(ctx, s.q, id, false)
}

func (s *Store) Orders(ctx context.Context, userID, after string, limit uint32) ([]entity.Order, string) {
	rows, err := s.q.ListOrders(ctx, sqlc.ListOrdersParams{UserID: userID, After: after, PageLimit: int32(limit + 1)})
	if err != nil {
		return nil, ""
	}
	result := make([]entity.Order, 0, len(rows))
	for _, data := range rows {
		var order entity.Order
		if json.Unmarshal(data, &order) == nil {
			result = append(result, order)
		}
	}
	next := ""
	if len(result) > int(limit) {
		result = result[:limit]
		next = result[len(result)-1].ID
	}
	return result, next
}

func (s *Store) Cancel(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	order, err := loadOrder(ctx, q, id, true)
	if err != nil {
		return err
	}
	if order.Status != statusAwaiting {
		return entity.ErrState
	}
	for _, item := range order.Items {
		if err = q.RestoreStock(ctx, sqlc.RestoreStockParams{Count: int64(item.Count), Sku: item.SKU}); err != nil {
			return err
		}
	}
	transition(&order, statusCanceled)
	if err = saveOrder(ctx, q, order); err != nil {
		return err
	}
	if err = insertEvent(ctx, q, order, "cancelled"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) PreparePayment(ctx context.Context, id string) (entity.Order, entity.Payment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return entity.Order{}, entity.Payment{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	order, err := loadOrder(ctx, q, id, true)
	if err != nil {
		return entity.Order{}, entity.Payment{}, err
	}
	if order.Status == statusPaid {
		return order, entity.Payment{}, tx.Commit(ctx)
	}
	if order.Status != statusAwaiting && order.Status != statusPending {
		return entity.Order{}, entity.Payment{}, entity.ErrState
	}
	if order.Status == statusAwaiting {
		payment := entity.Payment{ExternalID: identity.New(), AmountMinor: order.Total, Currency: order.Currency, Status: paymentPending}
		order.Payments = append(order.Payments, payment)
		transition(&order, statusPending)
		if err = saveOrder(ctx, q, order); err != nil {
			return entity.Order{}, entity.Payment{}, err
		}
	}
	payment := order.Payments[len(order.Payments)-1]
	return order, payment, tx.Commit(ctx)
}

func (s *Store) FinishPayment(ctx context.Context, id string, payment entity.Payment, maxAttempts int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	order, err := loadOrder(ctx, q, id, true)
	if err != nil {
		return err
	}
	if order.Status == statusPaid {
		return tx.Commit(ctx)
	}
	if order.Status != statusPending {
		return entity.ErrState
	}
	last := len(order.Payments) - 1
	if order.Payments[last].ExternalID != payment.ExternalID {
		return entity.ErrState
	}
	order.Payments[last] = payment
	order.UpdatedAt = time.Now().UTC()
	switch payment.Status {
	case paymentSucceeded:
		transition(&order, statusPaid)
		if err = insertEvent(ctx, q, order, "paid"); err != nil {
			return err
		}
	case paymentDeclined:
		declines := 0
		for _, p := range order.Payments {
			if p.Status == paymentDeclined {
				declines++
			}
		}
		if declines >= maxAttempts {
			for _, item := range order.Items {
				if err = q.RestoreStock(ctx, sqlc.RestoreStockParams{Count: int64(item.Count), Sku: item.SKU}); err != nil {
					return err
				}
			}
			transition(&order, statusFailed)
			if err = insertEvent(ctx, q, order, "failed"); err != nil {
				return err
			}
		} else {
			transition(&order, statusAwaiting)
		}
	default:
		return entity.ErrDependency
	}
	if err = saveOrder(ctx, q, order); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ClaimEvent(ctx context.Context, lease time.Duration) (Event, bool, error) {
	row, err := s.q.ClaimOutbox(ctx, lease.Seconds())
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, err
	}
	return Event{ID: row.ID, OrderID: row.OrderID, UserID: row.UserID, Sequence: row.Sequence, Status: row.Status}, true, nil
}

func (s *Store) EventSent(ctx context.Context, id string) error {
	return s.q.MarkOutboxSent(ctx, id)
}

func (s *Store) EventRetry(ctx context.Context, id string, delay time.Duration) error {
	return s.q.MarkOutboxRetry(ctx, sqlc.MarkOutboxRetryParams{DelaySeconds: delay.Seconds(), ID: id})
}

func loadOrder(ctx context.Context, q *sqlc.Queries, id string, locked bool) (entity.Order, error) {
	var data []byte
	var err error
	if locked {
		data, err = q.GetOrderForUpdate(ctx, id)
	} else {
		data, err = q.GetOrder(ctx, id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return entity.Order{}, entity.ErrMissing
	}
	if err != nil {
		return entity.Order{}, err
	}
	var order entity.Order
	if err = json.Unmarshal(data, &order); err != nil {
		return entity.Order{}, err
	}
	return order, nil
}

func saveOrder(ctx context.Context, q *sqlc.Queries, order entity.Order) error {
	data, err := json.Marshal(order)
	if err != nil {
		return err
	}
	return q.SaveOrder(ctx, sqlc.SaveOrderParams{ID: order.ID, UserID: order.UserID, Data: data})
}

func insertEvent(ctx context.Context, q *sqlc.Queries, order entity.Order, status string) error {
	return q.InsertOutbox(ctx, sqlc.InsertOutboxParams{ID: identity.New(), OrderID: order.ID, UserID: order.UserID, Status: status})
}

func transition(order *entity.Order, status string) {
	now := time.Now().UTC()
	order.Status = status
	order.UpdatedAt = now
	order.History = append(order.History, entity.Transition{Status: status, OccurredAt: now})
}

func sameItems(left, right []entity.Item) bool {
	left, right = slices.Clone(left), slices.Clone(right)
	sort.Slice(left, func(i, j int) bool { return left[i].SKU < left[j].SKU })
	sort.Slice(right, func(i, j int) bool { return right[i].SKU < right[j].SKU })
	return slices.EqualFunc(left, right, func(a, b entity.Item) bool { return a.SKU == b.SKU && a.Count == b.Count })
}
