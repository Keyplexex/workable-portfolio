package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	kafkaconsumer "github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/adapter/kafka"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/adapter/telegram"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/config"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/controller/notification"
	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/repository/postgres"
	usecase "github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/usecase/notification"
	"github.com/igoroutine-courses/microservices.ecommerce.pkg/authn"
	notifierpb "github.com/igoroutine-courses/microservices.ecommerce.pkg/generated/notifier/api/v1"
	"google.golang.org/grpc"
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
	dsn := fmt.Sprintf("postgres://%s:%s@%s/%s", cfg.PG.User, cfg.PG.Password, net.JoinHostPort(cfg.PG.Host, cfg.PG.Port), cfg.PG.DB)
	store, err := postgres.New(context.Background(), dsn)
	if err != nil {
		log.Print(err)
		return
	}
	defer store.Close()
	service := usecase.New(telegram.New(cfg.Telegram.BaseURL, cfg.Telegram.Token), store)
	go service.Run(context.Background())
	go kafkaconsumer.New(cfg.Kafka.Brokers, cfg.Kafka.Topic, cfg.Kafka.Group, service).Run(context.Background())
	policy := authn.Policy{}
	policy.Allow(notifierpb.Notifier_ServiceDesc, authn.Customer, "BindTelegram")
	policy.Allow(notifierpb.Notifier_ServiceDesc, authn.Ingest, "SendOrderStatusChangedNotification")
	server := grpc.NewServer(policy.ServerOptions(verifier)...)
	notifierpb.RegisterNotifierServer(server, notification.New(service))
	listener, err := net.Listen("tcp", ":"+cfg.GRPC.Port)
	if err != nil {
		log.Print(err)
		return
	}
	if err = server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		log.Print(err)
	}
}
