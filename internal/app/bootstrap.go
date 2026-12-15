package app

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	bookingHttp "ticket-booking-go/internal/modules/booking/delivery/http"
	bookingRepoPkg "ticket-booking-go/internal/modules/booking/repository"
	bookingUcPkg "ticket-booking-go/internal/modules/booking/usecase"
	checkinHttp "ticket-booking-go/internal/modules/checkin/delivery/http"
	checkinRepoPkg "ticket-booking-go/internal/modules/checkin/repository"
	checkinUcPkg "ticket-booking-go/internal/modules/checkin/usecase"
	eventHttp "ticket-booking-go/internal/modules/event/delivery/http"
	eventRepoPkg "ticket-booking-go/internal/modules/event/repository"
	eventUcPkg "ticket-booking-go/internal/modules/event/usecase"
	iamHttp "ticket-booking-go/internal/modules/iam/delivery/http"
	iamRepoPkg "ticket-booking-go/internal/modules/iam/repository"
	iamUcPkg "ticket-booking-go/internal/modules/iam/usecase"
	paymentHttp "ticket-booking-go/internal/modules/payment/delivery/http"
	paymentRepoPkg "ticket-booking-go/internal/modules/payment/repository"
	paymentUcPkg "ticket-booking-go/internal/modules/payment/usecase"
	venueHttp "ticket-booking-go/internal/modules/venue/delivery/http"
	venueRepoPkg "ticket-booking-go/internal/modules/venue/repository"
	venueUcPkg "ticket-booking-go/internal/modules/venue/usecase"
	"ticket-booking-go/internal/platform/broker"
	"ticket-booking-go/internal/platform/cache"
	"ticket-booking-go/internal/platform/config"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
	platformMiddleware "ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
	"ticket-booking-go/internal/platform/paymentgw"
	"ticket-booking-go/internal/platform/security"
)

type Dependencies struct {
	Config      *config.Config
	Logger      *zap.Logger
	DBPool      *pgxpool.Pool
	RedisClient *redis.Client
	Broker      *broker.RabbitMQBroker
}

type Container struct {
	Router      http.Handler
	DBPool      *pgxpool.Pool
	RedisClient *redis.Client
	Broker      *broker.RabbitMQBroker
	Logger      *zap.Logger
}

// Bootstrap initializes infrastructure clients and wires all modules into the Chi router.
func Bootstrap(ctx context.Context, cfg *config.Config, log *zap.Logger) *Container {
	// 1. PostgreSQL Pool
	dbPool, err := database.NewPostgresPool(ctx, cfg.Database)
	if err != nil {
		log.Warn("PostgreSQL connection skipped or failed", zap.Error(err))
	} else {
		log.Info("PostgreSQL connection pool established")
	}

	// 2. Redis Client
	redisClient, err := cache.NewRedisClient(ctx, cfg.Redis)
	if err != nil {
		log.Warn("Redis connection skipped or failed", zap.Error(err))
	} else {
		log.Info("Redis client connected")
	}

	// 3. RabbitMQ Broker
	rmqBroker, err := broker.NewRabbitMQBroker(cfg.RabbitMQ.URL, log)
	if err != nil {
		log.Warn("RabbitMQ connection skipped or failed", zap.Error(err))
	} else {
		log.Info("RabbitMQ connection established")
	}

	router := NewRouter(Dependencies{
		Config:      cfg,
		Logger:      log,
		DBPool:      dbPool,
		RedisClient: redisClient,
		Broker:      rmqBroker,
	})

	return &Container{
		Router:      router,
		DBPool:      dbPool,
		RedisClient: redisClient,
		Broker:      rmqBroker,
		Logger:      log,
	}
}

// NewRouter builds the Chi HTTP router with middlewares and all feature modules.
func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()
	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.RealIP)
	r.Use(platformMiddleware.ZapRecoverer(deps.Logger))
	r.Use(platformMiddleware.ZapLogger(deps.Logger))

	// Security & Auth
	hasher := security.NewBcryptHasher()
	jwtManager := security.NewJWTManager(deps.Config.Security.JWTSecret, deps.Config.Security.JWTExpiry)
	authMiddleware := platformMiddleware.IsAuthenticated(jwtManager)

	// Redis Rate Limiter & Idempotency Guard
	if deps.RedisClient != nil {
		limiter := platformMiddleware.NewRateLimiter(deps.RedisClient, 100, time.Minute)
		r.Use(limiter.Middleware())
	}
	idempotencyMgr := platformMiddleware.NewIdempotencyManager(deps.RedisClient, 15*time.Minute)

	// Health Endpoint
	r.Get("/health", func(w http.ResponseWriter, req *http.Request) {
		response.Success(w, http.StatusOK, "System is healthy", map[string]string{
			"status": "ok",
		})
	})

	if deps.DBPool != nil {
		queries := sqlc.New(deps.DBPool)

		// 1. IAM Module
		userRepo := iamRepoPkg.NewUserRepository(queries, deps.RedisClient)
		iamUsecase := iamUcPkg.NewIAMUsecase(userRepo, hasher, jwtManager, 7*24*time.Hour)
		iamHandler := iamHttp.NewIAMHandler(iamUsecase)
		iamHttp.RegisterRoutes(r, iamHandler, authMiddleware)

		// 2. Venue Module
		venueRepo := venueRepoPkg.NewVenueRepository(queries)
		venueUsecase := venueUcPkg.NewVenueUsecase(venueRepo)
		venueHandler := venueHttp.NewVenueHandler(venueUsecase)
		venueHttp.RegisterRoutes(r, venueHandler, authMiddleware)

		// 3. Event Module
		eventRepo := eventRepoPkg.NewEventRepository(deps.DBPool, queries, deps.RedisClient)
		eventUsecase := eventUcPkg.NewEventUsecase(eventRepo, venueRepo, 60*time.Second)
		eventHandler := eventHttp.NewEventHandler(eventUsecase)
		eventHttp.RegisterRoutes(r, eventHandler, authMiddleware)

		// 4. Booking Module
		mockPG := paymentgw.NewMockPaymentGateway(deps.Config.Payment.GatewaySecret)
		bookingRepo := bookingRepoPkg.NewBookingRepository(deps.DBPool, queries, deps.RedisClient)
		categoryLookup := bookingRepoPkg.NewSqlcCategoryLookup(queries)
		bookingUsecase := bookingUcPkg.NewBookingUsecase(bookingRepo, categoryLookup, mockPG)
		bookingHandler := bookingHttp.NewBookingHandler(bookingUsecase)
		bookingHttp.RegisterRoutes(r, bookingHandler, authMiddleware, idempotencyMgr.Guard())

		// 5. Payment Webhook Module
		paymentRepo := paymentRepoPkg.NewPaymentRepository(deps.DBPool, queries)
		paymentUsecase := paymentUcPkg.NewPaymentUsecase(paymentRepo, mockPG)
		paymentHandler := paymentHttp.NewPaymentHandler(paymentUsecase)
		paymentHttp.RegisterRoutes(r, paymentHandler)

		// 6. Check-In Module
		checkinRepo := checkinRepoPkg.NewCheckInRepository(queries)
		checkinUsecase := checkinUcPkg.NewCheckInUsecase(checkinRepo)
		checkinHandler := checkinHttp.NewCheckInHandler(checkinUsecase)
		checkinHttp.RegisterRoutes(r, checkinHandler, authMiddleware)
	}

	return r
}

// Shutdown closes infrastructure connections in strict order:
// RabbitMQ Connection -> Redis Client -> PostgreSQL Pool.
func (c *Container) Shutdown() {
	if c.Broker != nil {
		if err := c.Broker.Close(); err != nil {
			c.Logger.Error("Error closing RabbitMQ connection", zap.Error(err))
		} else {
			c.Logger.Info("RabbitMQ connection closed")
		}
	}

	if c.RedisClient != nil {
		if err := c.RedisClient.Close(); err != nil {
			c.Logger.Error("Error closing Redis client", zap.Error(err))
		} else {
			c.Logger.Info("Redis client closed")
		}
	}

	if c.DBPool != nil {
		c.DBPool.Close()
		c.Logger.Info("PostgreSQL pool closed")
	}
}
