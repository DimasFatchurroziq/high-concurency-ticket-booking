package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"go.uber.org/zap"

	"ticket-booking-go/internal/platform/broker"
	"ticket-booking-go/internal/platform/cache"
	"ticket-booking-go/internal/platform/config"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
	"ticket-booking-go/internal/platform/logger"
	"ticket-booking-go/internal/platform/mailer"
	"ticket-booking-go/internal/worker"
)

func main() {
	cfg, err := config.LoadConfig(".")
	if err != nil {
		fmt.Printf("Failed to load configuration: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.NewLogger(cfg.App.Env)
	if err != nil {
		fmt.Printf("Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		_ = log.Sync()
	}()

	log.Info("Starting ticket-booking-go worker", zap.String("env", cfg.App.Env))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initialize PostgreSQL Pool
	dbPool, err := database.NewPostgresPool(ctx, cfg.Database)
	if err != nil {
		log.Fatal("Failed to connect to PostgreSQL", zap.Error(err))
	}

	// Initialize Redis Client (needed for ExpirationSweeper INCRBY stock restoration)
	redisClient, err := cache.NewRedisClient(ctx, cfg.Redis)
	if err != nil {
		dbPool.Close()
		log.Fatal("Failed to connect to Redis", zap.Error(err))
	}

	// Initialize RabbitMQ Broker
	rmqBroker, err := broker.NewRabbitMQBroker(cfg.RabbitMQ.URL, log)
	if err != nil {
		_ = redisClient.Close()
		dbPool.Close()
		log.Fatal("Failed to connect to RabbitMQ", zap.Error(err))
	}

	queries := sqlc.New(dbPool)
	mailClient := mailer.NewLoggerMailer(log)

	outboxStore := worker.NewPostgresOutboxStore(dbPool, queries)
	outboxRelay := worker.NewOutboxRelay(outboxStore, rmqBroker, log, 1*time.Second, 50)

	issuanceStore := worker.NewPostgresTicketIssuanceStore(dbPool, queries)
	orderPaidConsumer := worker.NewOrderPaidConsumer(rmqBroker, issuanceStore, mailClient, log)

	expiredStore := worker.NewPostgresExpiredBookingStore(dbPool, queries)
	stockRestorer := worker.NewRedisStockRestorer(redisClient)
	expirationSweeper := worker.NewExpirationSweeper(expiredStore, stockRestorer, log, 15*time.Second, 50)

	var wg sync.WaitGroup

	// Start Outbox Relay
	wg.Add(1)
	go func() {
		defer wg.Done()
		outboxRelay.Run(ctx)
	}()

	// Start OrderPaid Consumer
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := orderPaidConsumer.Run(ctx); err != nil && ctx.Err() == nil {
			log.Error("OrderPaidConsumer exited with error", zap.Error(err))
		}
	}()

	// Start Expiration Sweeper
	wg.Add(1)
	go func() {
		defer wg.Done()
		expirationSweeper.Run(ctx)
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("Shutting down worker gracefully...")
	cancel()

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		log.Info("All worker goroutines stopped cleanly")
	case <-time.After(10 * time.Second):
		log.Warn("Worker shutdown timed out after 10s")
	}

	// Sequential resource teardown: RabbitMQ -> Redis -> PostgreSQL Pool
	if err := rmqBroker.Close(); err != nil {
		log.Error("Error closing RabbitMQ connection", zap.Error(err))
	} else {
		log.Info("RabbitMQ connection closed")
	}

	if err := redisClient.Close(); err != nil {
		log.Error("Error closing Redis client", zap.Error(err))
	} else {
		log.Info("Redis client closed")
	}

	dbPool.Close()
	log.Info("PostgreSQL pool closed")
	log.Info("Worker stopped")
}
