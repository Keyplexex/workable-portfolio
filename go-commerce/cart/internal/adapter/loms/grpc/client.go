package grpc

import (
	"context"

	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/entity"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	lomspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/loms/v1"
	productpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/product/v1"
	stockspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/stocks/v1"
)

type Client struct {
	orders   lomspb.LomsClient
	products productpb.ProductServiceClient
	stocks   stockspb.StocksClient
}

func New(orders lomspb.LomsClient, products productpb.ProductServiceClient, stocks stockspb.StocksClient) *Client {
	return &Client{orders: orders, products: products, stocks: stocks}
}

func (c *Client) Product(ctx context.Context, sku string) (entity.Item, bool, error) {
	product, err := c.products.GetProduct(ctx, &productpb.GetProductRequest{Sku: sku})
	if err != nil {
		return entity.Item{}, false, err
	}
	return entity.Item{SKU: product.GetSku(), Name: product.GetName(), Price: product.GetPrice()}, product.GetActive(), nil
}

func (c *Client) Stock(ctx context.Context, sku string) (uint64, error) {
	stock, err := c.stocks.GetStock(ctx, &stockspb.GetStockRequest{Sku: sku})
	if err != nil {
		return 0, err
	}
	return stock.GetCount(), nil
}

func (c *Client) CreateOrder(ctx context.Context, userID, requestID string, items []entity.Item) (string, error) {
	requested := make([]*lomspb.CreateOrderItem, 0, len(items))
	for _, item := range items {
		requested = append(requested, &lomspb.CreateOrderItem{Sku: item.SKU, Count: item.Count})
	}
	ctx = authn.WithBearer(ctx, authn.Token(ctx))
	result, err := c.orders.CreateOrder(ctx, &lomspb.CreateOrderRequest{UserId: userID, RequestId: requestID, Items: requested})
	if err != nil {
		return "", err
	}
	return result.GetOrderId(), nil
}
