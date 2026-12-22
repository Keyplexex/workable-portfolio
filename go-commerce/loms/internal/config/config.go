package config

import "github.com/caarlos0/env/v10"

type (
	Config struct {
		Clients struct {
			BillingGRPCAddr string `env:"BILLING_GRPC_ADDR" envDefault:"localhost:50054"`
		}

		GRPC struct {
			Port string `env:"GRPC_PORT" envDefault:"50052"`
		}
		Kafka struct {
			Brokers []string `env:"KAFKA_BROKERS" envSeparator:"," envDefault:"localhost:9092"`
			Topic   string   `env:"KAFKA_NOTIFICATIONS_TOPIC" envDefault:"order_status_notifications"`
		}
		PG struct {
			Host     string `env:"POSTGRES_HOST" envDefault:"localhost"`
			Port     string `env:"POSTGRES_PORT" envDefault:"5432"`
			DB       string `env:"POSTGRES_DB" envDefault:"ecommerce"`
			User     string `env:"POSTGRES_USER" envDefault:"ecommerce_user"`
			Password string `env:"POSTGRES_PASSWORD" envDefault:"12345"`
		}
	}
)

func New() (*Config, error) {
	var cfg Config
	err := env.Parse(&cfg)
	return &cfg, err
}
