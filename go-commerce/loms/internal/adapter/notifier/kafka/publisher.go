package kafka

import (
	"context"
	"encoding/json"
	"time"

	"github.com/segmentio/kafka-go"
)

const batchTimeout = 10 * time.Millisecond

type Publisher struct {
	writer *kafka.Writer
}

type message struct {
	EventID  string `json:"event_id"`
	UserID   string `json:"user_id"`
	OrderID  string `json:"order_id"`
	Sequence int64  `json:"sequence"`
	Status   string `json:"status"`
}

func New(brokers []string, topic string) *Publisher {
	return &Publisher{writer: &kafka.Writer{
		Addr:         kafka.TCP(brokers...),
		Topic:        topic,
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: batchTimeout,
	}}
}

func (p *Publisher) Send(ctx context.Context, eventID, orderID, userID string, sequence int64, status string) error {
	payload, err := json.Marshal(message{EventID: eventID, UserID: userID, OrderID: orderID, Sequence: sequence, Status: status})
	if err != nil {
		return err
	}
	return p.writer.WriteMessages(ctx, kafka.Message{Key: []byte(orderID), Value: payload})
}

func (p *Publisher) Close() error { return p.writer.Close() }
