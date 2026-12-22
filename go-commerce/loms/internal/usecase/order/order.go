package order

import (
	"cmp"
	"context"
	"log"
	"slices"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/repository/postgres"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/identity"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	paymentSuccess     = "PAYMENT_STATUS_SUCCEEDED"
	paymentDecline     = "PAYMENT_STATUS_DECLINED"
	statusAwaiting     = "ORDER_STATUS_AWAITING_PAYMENT"
	currencyRUB        = "RUB"
	maxAttempts        = 3
	externalRPCTimeout = 5 * time.Second

	outboxPollInterval = 100 * time.Millisecond
	outboxLease        = 10 * time.Second
	outboxSendTimeout  = 3 * time.Second
	outboxRetryDelay   = 500 * time.Millisecond
)

type orderRepository interface {
	CreateOrder(context.Context, string, string, []entity.Item) (entity.Order, error)
	Order(context.Context, string) (entity.Order, error)
	Orders(context.Context, string, string, uint32) ([]entity.Order, string)
	Cancel(context.Context, string) error
	PreparePayment(context.Context, string) (entity.Order, entity.Payment, error)
	FinishPayment(context.Context, string, entity.Payment, int) error
}

type billingClient interface {
	Create(context.Context, string, string, uint64, string) (entity.Payment, error)
	Get(context.Context, string) (entity.Payment, error)
}

type notificationClient interface {
	Send(ctx context.Context, eventID, orderID, userID string, sequence int64, status string) error
}

type Service struct {
	orders         orderRepository
	billing        billingClient
	legacyOrders   legacyOrders
	legacyProducts legacyProducts
	legacyStocks   legacyStocks
	legacyNotifier legacyNotifier
}

type legacyOrders interface {
	Lock()
	Unlock()
	RequestLocked(string, string) (entity.OrderRequest, bool)
	PutLocked(entity.Order)
	PutRequestLocked(string, string, entity.OrderRequest)
}
type legacyProducts interface {
	Get(context.Context, string) (entity.Product, error)
}
type legacyStocks interface {
	Reserve(context.Context, []entity.Item) error
}
type legacyNotifier interface {
	Send(context.Context, string, string, string) error
}

func New(arguments ...any) *Service {
	if len(arguments) == 2 {
		return &Service{orders: arguments[0].(orderRepository), billing: arguments[1].(billingClient)}
	}
	return &Service{legacyOrders: arguments[0].(legacyOrders), legacyProducts: arguments[1].(legacyProducts), legacyStocks: arguments[2].(legacyStocks), billing: asBilling(arguments[3]), legacyNotifier: arguments[4].(legacyNotifier)}
}

func asBilling(value any) billingClient {
	if value == nil {
		return nil
	}
	return value.(billingClient)
}

func (s *Service) Create(ctx context.Context, userID, requestID string, items []entity.Item) (string, error) {
	if s.legacyOrders != nil {
		return s.createLegacy(ctx, userID, requestID, items)
	}
	order, err := s.orders.CreateOrder(ctx, userID, requestID, items)
	return order.ID, err
}

func (s *Service) createLegacy(ctx context.Context, userID, requestID string, requested []entity.Item) (string, error) {
	s.legacyOrders.Lock()
	defer s.legacyOrders.Unlock()
	if previous, exists := s.legacyOrders.RequestLocked(userID, requestID); exists {
		if !sameLegacy(previous.Items, requested) {
			return "", entity.ErrConflict
		}
		return previous.OrderID, nil
	}
	items := make([]entity.Item, 0, len(requested))
	var total uint64
	for _, item := range requested {
		product, err := s.legacyProducts.Get(ctx, item.SKU)
		if err != nil {
			return "", err
		}
		items = append(items, entity.Item{SKU: item.SKU, Count: item.Count, Name: product.Name, Price: product.Price})
		total += uint64(product.Price) * uint64(item.Count)
	}
	if err := s.legacyStocks.Reserve(ctx, items); err != nil {
		return "", err
	}
	now := time.Now().UTC()
	created := entity.Order{ID: identity.New(), UserID: userID, Status: statusAwaiting, Items: items, Total: total, Currency: currencyRUB, CreatedAt: now, UpdatedAt: now, History: []entity.Transition{{Status: statusAwaiting, OccurredAt: now}}}
	s.legacyOrders.PutLocked(created)
	s.legacyOrders.PutRequestLocked(userID, requestID, entity.OrderRequest{UserID: userID, Items: requested, OrderID: created.ID})
	_ = s.legacyNotifier.Send(ctx, created.ID, userID, "awaiting_payment")
	return created.ID, nil
}
func sameLegacy(left, right []entity.Item) bool {
	left, right = slices.Clone(left), slices.Clone(right)
	slices.SortFunc(left, func(a, b entity.Item) int { return cmp.Compare(a.SKU, b.SKU) })
	slices.SortFunc(right, func(a, b entity.Item) int { return cmp.Compare(a.SKU, b.SKU) })
	return slices.EqualFunc(left, right, func(a, b entity.Item) bool { return a.SKU == b.SKU && a.Count == b.Count })
}

func (s *Service) Get(ctx context.Context, id string) (entity.Order, error) {
	return s.orders.Order(ctx, id)
}

func (s *Service) List(ctx context.Context, userID, after string, limit uint32) ([]entity.Order, string) {
	return s.orders.Orders(ctx, userID, after, limit)
}

func (s *Service) Cancel(ctx context.Context, id string) error {
	return s.orders.Cancel(ctx, id)
}

func (s *Service) Pay(ctx context.Context, id string) error {
	order, pending, err := s.orders.PreparePayment(ctx, id)
	if err != nil || pending.ExternalID == "" {
		return err
	}
	rpcCtx, cancel := context.WithTimeout(ctx, externalRPCTimeout)
	defer cancel()
	payment, err := s.billing.Get(rpcCtx, pending.ExternalID)
	if status.Code(err) == codes.NotFound {
		payment, err = s.billing.Create(rpcCtx, pending.ExternalID, order.UserID, order.Total, order.Currency)
	}
	if err != nil {
		return err
	}
	err = s.orders.FinishPayment(ctx, id, payment, maxAttempts)
	if err == nil && payment.Status == paymentDecline {
		return entity.ErrDeclined
	}
	if payment.Status != paymentSuccess && payment.Status != paymentDecline {
		return entity.ErrDependency
	}
	return err
}

type Outbox struct {
	store    *postgres.Store
	notifier notificationClient
}

func NewOutbox(store *postgres.Store, notifier notificationClient) *Outbox {
	return &Outbox{store: store, notifier: notifier}
}

func (w *Outbox) Run(ctx context.Context) {
	ticker := time.NewTicker(outboxPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.send(ctx)
		}
	}
}

func (w *Outbox) send(ctx context.Context) {
	event, ok, err := w.store.ClaimEvent(ctx, outboxLease)
	if err != nil || !ok {
		return
	}
	rpcCtx, cancel := context.WithTimeout(ctx, outboxSendTimeout)
	err = w.notifier.Send(rpcCtx, event.ID, event.OrderID, event.UserID, event.Sequence, event.Status)
	cancel()
	if err == nil {
		if markErr := w.store.EventSent(ctx, event.ID); markErr != nil {
			log.Printf("outbox mark sent %s: %v", event.ID, markErr)
		}
		return
	}
	log.Printf("outbox publish %s: %v", event.ID, err)
	if markErr := w.store.EventRetry(ctx, event.ID, outboxRetryDelay); markErr != nil {
		log.Printf("outbox mark retry %s: %v", event.ID, markErr)
	}
}
