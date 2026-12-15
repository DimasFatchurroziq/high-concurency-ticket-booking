package broker

import (
	"context"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"
)

const (
	EventsExchange      = "ticket_booking.events"
	OrderPaidQueue      = "order.paid"
	OrderPaidRoutingKey = "OrderPaid"
)

// Publisher publishes domain events to the message broker.
type Publisher interface {
	Publish(ctx context.Context, routingKey string, body []byte) error
}

// Consumer subscribes to a queue and processes messages.
type Consumer interface {
	Consume(ctx context.Context, queueName string, handler func(ctx context.Context, body []byte) error) error
}

// RabbitMQBroker wraps an AMQP connection and channels for publishing and consuming.
type RabbitMQBroker struct {
	conn   *amqp.Connection
	pubCh  *amqp.Channel
	pubMu  sync.Mutex
	logger *zap.Logger
}

// NewRabbitMQBroker connects to RabbitMQ and ensures the events exchange and OrderPaid queue exist.
func NewRabbitMQBroker(url string, logger *zap.Logger) (*RabbitMQBroker, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to rabbitmq: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to open rabbitmq channel: %w", err)
	}

	if err := setupTopology(ch); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, err
	}

	return &RabbitMQBroker{
		conn:   conn,
		pubCh:  ch,
		logger: logger,
	}, nil
}

func setupTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(
		EventsExchange, // name
		"topic",        // type
		true,           // durable
		false,          // auto-deleted
		false,          // internal
		false,          // no-wait
		nil,            // arguments
	); err != nil {
		return fmt.Errorf("failed to declare exchange %s: %w", EventsExchange, err)
	}

	q, err := ch.QueueDeclare(
		OrderPaidQueue, // name
		true,           // durable
		false,          // delete when unused
		false,          // exclusive
		false,          // no-wait
		nil,            // arguments
	)
	if err != nil {
		return fmt.Errorf("failed to declare queue %s: %w", OrderPaidQueue, err)
	}

	if err := ch.QueueBind(
		q.Name,              // queue name
		OrderPaidRoutingKey, // routing key
		EventsExchange,      // exchange
		false,
		nil,
	); err != nil {
		return fmt.Errorf("failed to bind queue %s to exchange %s: %w", q.Name, EventsExchange, err)
	}

	return nil
}

// Publish sends a persistent JSON payload to the events exchange.
func (b *RabbitMQBroker) Publish(ctx context.Context, routingKey string, body []byte) error {
	b.pubMu.Lock()
	defer b.pubMu.Unlock()

	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	return b.pubCh.PublishWithContext(
		pubCtx,
		EventsExchange, // exchange
		routingKey,     // routing key
		false,          // mandatory
		false,          // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Timestamp:    time.Now().UTC(),
			Body:         body,
		},
	)
}

// Consume opens a dedicated channel, sets QoS, and dispatches deliveries until ctx is canceled.
func (b *RabbitMQBroker) Consume(
	ctx context.Context,
	queueName string,
	handler func(ctx context.Context, body []byte) error,
) error {
	ch, err := b.conn.Channel()
	if err != nil {
		return fmt.Errorf("failed to open consumer channel: %w", err)
	}
	defer func() {
		_ = ch.Close()
	}()

	if err := ch.Qos(10, 0, false); err != nil {
		return fmt.Errorf("failed to set QoS: %w", err)
	}

	deliveries, err := ch.Consume(
		queueName, // queue
		"",        // consumer tag
		false,     // auto-ack
		false,     // exclusive
		false,     // no-local
		false,     // no-wait
		nil,       // args
	)
	if err != nil {
		return fmt.Errorf("failed to register consumer for %s: %w", queueName, err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("rabbitmq deliveries channel closed for queue %s", queueName)
			}

			if err := handler(ctx, msg.Body); err != nil {
				if b.logger != nil {
					b.logger.Error("Consumer handler failed, nacking message",
						zap.String("queue", queueName),
						zap.Error(err),
					)
				}
				_ = msg.Nack(false, true)
				continue
			}

			_ = msg.Ack(false)
		}
	}
}

// Close closes the publisher channel and RabbitMQ connection.
func (b *RabbitMQBroker) Close() error {
	b.pubMu.Lock()
	defer b.pubMu.Unlock()

	var firstErr error
	if b.pubCh != nil {
		if err := b.pubCh.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if b.conn != nil {
		if err := b.conn.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
