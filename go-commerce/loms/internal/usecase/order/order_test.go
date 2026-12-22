package order_test

import (
	"context"
	"errors"
	"testing"

	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/entity"
	orderrepo "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/repository/order"
	productrepo "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/repository/product"
	stocksrepo "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/repository/stocks"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/usecase/order"
)

type notifications struct{ calls int }

func (n *notifications) Send(context.Context, string, string, string) error {
	n.calls++
	return nil
}

func TestCreateReplayWithReorderedItems(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	products, stocks, orders := productrepo.New(), stocksrepo.New(), orderrepo.New()
	for _, sku := range []string{"A", "B"} {
		if err := products.Create(ctx, entity.Product{SKU: sku, Name: sku, Price: 100, Active: true}); err != nil {
			t.Fatal(err)
		}
		stocks.Set(ctx, sku, 10)
	}
	notifier := &notifications{}
	service := order.New(orders, products, stocks, nil, notifier)
	id, err := service.Create(ctx, "user", "request", []entity.Item{{SKU: "A", Count: 1}, {SKU: "B", Count: 2}})
	if err != nil {
		t.Fatal(err)
	}
	replay := []entity.Item{{SKU: "B", Count: 2}, {SKU: "A", Count: 1}}
	repeated, err := service.Create(ctx, "user", "request", replay)
	if err != nil || repeated != id {
		t.Fatalf("replay = %q, %v; want %q", repeated, err, id)
	}
	if replay[0].SKU != "B" {
		t.Fatal("replay mutated the caller's items")
	}
	if stocks.Get(ctx, "A") != 9 || stocks.Get(ctx, "B") != 8 || notifier.calls != 1 {
		t.Fatal("replay repeated order side effects")
	}
	replay[0].Count++
	if _, err = service.Create(ctx, "user", "request", replay); !errors.Is(err, entity.ErrConflict) {
		t.Fatalf("changed composition must conflict, got %v", err)
	}
}
