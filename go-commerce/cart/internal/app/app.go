package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	lomsadapter "github.com/igoroutine-courses/microservices.ecommerce.cart/internal/adapter/loms/grpc"
	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/config"
	controller "github.com/igoroutine-courses/microservices.ecommerce.cart/internal/controller/cart"
	"github.com/igoroutine-courses/microservices.ecommerce.cart/internal/repository/postgres"
	usecase "github.com/igoroutine-courses/microservices.ecommerce.cart/internal/usecase/cart"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	cartpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/cart/api/cart/v1"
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
	connection, err := grpc.NewClient(cfg.Clients.LOMSGrpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer connection.Close()
	client := lomsadapter.New(lomspb.NewLomsClient(connection), productpb.NewProductServiceClient(connection), stockspb.NewStocksClient(connection))
	dsn := fmt.Sprintf("postgres://%s:%s@%s/%s", cfg.PG.User, cfg.PG.Password, net.JoinHostPort(cfg.PG.Host, cfg.PG.Port), cfg.PG.DB)
	store, err := postgres.New(context.Background(), dsn)
	if err != nil {
		log.Print(err)
		return
	}
	defer store.Close()
	service := usecase.New(store, store, client, client)
	policy := authn.Policy{}
	policy.Allow(cartpb.Cart_ServiceDesc, authn.Customer, "AddItem", "SetItemQuantity", "DeleteItem", "ClearCart", "ListCart", "CheckoutCart")
	server := grpc.NewServer(policy.ServerOptions(verifier)...)
	cartpb.RegisterCartServer(server, controller.New(service))
	listener, err := net.Listen("tcp", ":"+cfg.GRPC.Port)
	if err != nil {
		log.Print(err)
		return
	}
	if err = server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		log.Print(err)
	}
}
