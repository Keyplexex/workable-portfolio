package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	billingadapter "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/adapter/billing/grpc"
	kafkapublisher "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/adapter/notifier/kafka"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/config"
	ordercontroller "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/controller/order"
	productcontroller "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/controller/product"
	stockscontroller "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/controller/stocks"
	"github.com/igoroutine-courses/microservices.ecommerce.loms/internal/repository/postgres"
	orderusecase "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/usecase/order"
	productusecase "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/usecase/product"
	stocksusecase "github.com/igoroutine-courses/microservices.ecommerce.loms/internal/usecase/stocks"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	billingpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/billing/api/billing/v1"
	lomspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/loms/v1"
	productpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/product/v1"
	stockspb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/loms/api/stocks/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func Run() {
	verifier, err := authn.FromEnv()
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := config.New()
	if err != nil {
		log.Fatal(err)
	}
	billingConnection, err := grpc.NewClient(cfg.Clients.BillingGRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer billingConnection.Close()
	dsn := fmt.Sprintf("postgres://%s:%s@%s/%s", cfg.PG.User, cfg.PG.Password, net.JoinHostPort(cfg.PG.Host, cfg.PG.Port), cfg.PG.DB)
	store, err := postgres.New(context.Background(), dsn)
	if err != nil {
		log.Print(err)
		return
	}
	defer store.Close()
	publisher := kafkapublisher.New(cfg.Kafka.Brokers, cfg.Kafka.Topic)
	defer publisher.Close()
	productService := productusecase.New(store)
	stocksService := stocksusecase.New(store, store)
	orderService := orderusecase.New(store, billingadapter.New(billingpb.NewBillingClient(billingConnection)))
	go orderusecase.NewOutbox(store, publisher).Run(context.Background())
	policy := authn.Policy{}
	policy.AllowPublic(productpb.ProductService_ServiceDesc, "GetProduct", "ListProducts")
	policy.AllowPublic(stockspb.Stocks_ServiceDesc, "GetStock")
	policy.Allow(productpb.ProductService_ServiceDesc, authn.Manager, "CreateProduct", "UpdateProduct")
	policy.Allow(stockspb.Stocks_ServiceDesc, authn.Manager, "SetStock", "ReceiveStock")
	policy.Allow(lomspb.Loms_ServiceDesc, authn.Customer, "CreateOrder", "ListOrders")
	policy.AllowOwnOrder(lomspb.Loms_ServiceDesc, store.OwnsOrder, "GetOrder", "PayOrder", "CancelOrder")
	server := grpc.NewServer(policy.ServerOptions(verifier)...)
	productpb.RegisterProductServiceServer(server, productcontroller.New(productService))
	stockspb.RegisterStocksServer(server, stockscontroller.New(stocksService))
	lomspb.RegisterLomsServer(server, ordercontroller.New(orderService))
	listener, err := net.Listen("tcp", ":"+cfg.GRPC.Port)
	if err != nil {
		log.Print(err)
		return
	}
	if err = server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		log.Print(err)
	}
}
