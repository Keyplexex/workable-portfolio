package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/igoroutine-courses/microservices.ecommerce.notifier/internal/entity"
	"github.com/segmentio/kafka-go"
)

const (
	retryDelay = 200 * time.Millisecond
	maxBytes   = 1 << 20
	maxWait    = 100 * time.Millisecond
)

type acceptor interface {
	Notify(context.Context, entity.Event) error
}

type Consumer struct {
	reader *kafka.Reader
	accept acceptor
}

type message struct {
	EventID  string `json:"event_id"`
	UserID   string `json:"user_id"`
	OrderID  string `json:"order_id"`
	Sequence int64  `json:"sequence"`
	Status   string `json:"status"`
}

func New(brokers []string, topic, group string, accept acceptor) *Consumer {
	return &Consumer{
		reader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:  brokers,
			Topic:    topic,
			GroupID:  group,
			MinBytes: 1,
			MaxBytes: maxBytes,
			MaxWait:  maxWait,
		}),
		accept: accept,
	}
}

func (c *Consumer) Run(ctx context.Context) {
	defer c.reader.Close()
	for {
		raw, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Print(err)
			continue
		}
		if !c.persist(ctx, raw.Value) {
			return
		}
		if err = c.reader.CommitMessages(ctx, raw); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Print(err)
		}
	}
}

func (c *Consumer) persist(ctx context.Context, value []byte) bool {
	var decoded message
	if err := json.Unmarshal(value, &decoded); err != nil {
		log.Print(err)
		return true
	}
	event := entity.Event{ID: decoded.EventID, OrderID: decoded.OrderID, UserID: decoded.UserID, Sequence: decoded.Sequence, Status: decoded.Status}
	for {
		err := c.accept.Notify(ctx, event)
		if err == nil || errors.Is(err, entity.ErrConflict) {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		log.Print(err)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(retryDelay):
		}
	}
}
