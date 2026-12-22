package config

import "github.com/caarlos0/env/v10"

type Config struct {
	HTTP struct {
		Port string `env:"HTTP_PORT" envDefault:"8080"`
	}

	Clients struct {
		CartGRPCAddr     string `env:"CART_GRPC_ADDR" envDefault:"cart:50051"`
		LOMSGRPCAddr     string `env:"LOMS_GRPC_ADDR" envDefault:"loms:50052"`
		NotifierGRPCAddr string `env:"NOTIFIER_GRPC_ADDR" envDefault:"notifier:50053"`
	}
}

func New() (*Config, error) {
	var cfg Config
	err := env.Parse(&cfg)
	return &cfg, err
}
