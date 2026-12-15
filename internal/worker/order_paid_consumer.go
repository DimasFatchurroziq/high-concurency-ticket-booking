package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"ticket-booking-go/internal/platform/broker"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
	"ticket-booking-go/internal/platform/mailer"
)

type OrderPaidEvent struct {
	BookingID        uuid.UUID `json:"booking_id"`
	BookingCode      string    `json:"booking_code"`
	UserID           uuid.UUID `json:"user_id"`
	TicketCategoryID uuid.UUID `json:"ticket_category_id"`
	Quantity         int32     `json:"quantity"`
	TotalAmount      float64   `json:"total_amount"`
	PaidAt           time.Time `json:"paid_at"`
}

type IssuedTicket struct {
	ID               uuid.UUID
	BookingID        uuid.UUID
	TicketCode       string
	UserID           uuid.UUID
	TicketCategoryID uuid.UUID
}

type UserContact struct {
	Email    string
	FullName string
}

type TicketIssuanceStore interface {
	IssueTicketsForBooking(
		ctx context.Context,
		event OrderPaidEvent,
		codeGen func() (string, error),
	) ([]IssuedTicket, bool, error)
	GetUserContact(ctx context.Context, userID uuid.UUID) (*UserContact, error)
}

type PostgresTicketIssuanceStore struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

func NewPostgresTicketIssuanceStore(pool *pgxpool.Pool, queries *sqlc.Queries) *PostgresTicketIssuanceStore {
	return &PostgresTicketIssuanceStore{
		pool:    pool,
		queries: queries,
	}
}

func (s *PostgresTicketIssuanceStore) IssueTicketsForBooking(
	ctx context.Context,
	event OrderPaidEvent,
	codeGen func() (string, error),
) ([]IssuedTicket, bool, error) {
	var issued []IssuedTicket
	var alreadyIssued bool

	err := database.ExecTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		existing, err := qtx.GetTicketsByBookingID(ctx, event.BookingID)
		if err != nil {
			return fmt.Errorf("failed to check existing tickets: %w", err)
		}

		if len(existing) > 0 {
			alreadyIssued = true
			issued = make([]IssuedTicket, len(existing))
			for i, t := range existing {
				issued[i] = IssuedTicket{
					ID:               t.ID,
					BookingID:        t.BookingID,
					TicketCode:       t.TicketCode,
					UserID:           t.UserID,
					TicketCategoryID: t.TicketCategoryID,
				}
			}
			return nil
		}

		issued = make([]IssuedTicket, 0, event.Quantity)
		for i := int32(0); i < event.Quantity; i++ {
			code, err := codeGen()
			if err != nil {
				return fmt.Errorf("failed to generate ticket code: %w", err)
			}

			created, err := qtx.CreateTicket(ctx, sqlc.CreateTicketParams{
				BookingID:        event.BookingID,
				TicketCode:       code,
				UserID:           event.UserID,
				TicketCategoryID: event.TicketCategoryID,
				Status:           sqlc.TicketStatusACTIVE,
			})
			if err != nil {
				return fmt.Errorf("failed to insert ticket: %w", err)
			}

			issued = append(issued, IssuedTicket{
				ID:               created.ID,
				BookingID:        created.BookingID,
				TicketCode:       created.TicketCode,
				UserID:           created.UserID,
				TicketCategoryID: created.TicketCategoryID,
			})
		}

		return nil
	})

	if err != nil {
		return nil, false, err
	}

	return issued, alreadyIssued, nil
}

func (s *PostgresTicketIssuanceStore) GetUserContact(ctx context.Context, userID uuid.UUID) (*UserContact, error) {
	u, err := s.queries.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to fetch user for e-ticket email: %w", err)
	}
	return &UserContact{
		Email:    u.Email,
		FullName: u.FullName,
	}, nil
}

type OrderPaidConsumer struct {
	consumer broker.Consumer
	store    TicketIssuanceStore
	mailer   mailer.Mailer
	logger   *zap.Logger
	codeGen  func() (string, error)
}

func NewOrderPaidConsumer(
	consumer broker.Consumer,
	store TicketIssuanceStore,
	mailClient mailer.Mailer,
	logger *zap.Logger,
) *OrderPaidConsumer {
	return &OrderPaidConsumer{
		consumer: consumer,
		store:    store,
		mailer:   mailClient,
		logger:   logger,
		codeGen:  generateUniqueTicketCode,
	}
}

// Run subscribes to the OrderPaid queue until ctx is canceled.
func (c *OrderPaidConsumer) Run(ctx context.Context) error {
	if c.logger != nil {
		c.logger.Info("OrderPaidConsumer started", zap.String("queue", broker.OrderPaidQueue))
	}
	err := c.consumer.Consume(ctx, broker.OrderPaidQueue, c.HandleMessage)
	if c.logger != nil {
		c.logger.Info("OrderPaidConsumer stopped")
	}
	return err
}

// HandleMessage processes an OrderPaid JSON event: issues N unique tickets and emails the customer.
func (c *OrderPaidConsumer) HandleMessage(ctx context.Context, body []byte) error {
	var event OrderPaidEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return fmt.Errorf("invalid OrderPaid event payload: %w", err)
	}

	if event.BookingID == uuid.Nil || event.Quantity <= 0 {
		return fmt.Errorf("invalid OrderPaid event fields: booking_id=%s quantity=%d", event.BookingID, event.Quantity)
	}

	tickets, alreadyIssued, err := c.store.IssueTicketsForBooking(ctx, event, c.codeGen)
	if err != nil {
		return err
	}

	if alreadyIssued {
		if c.logger != nil {
			c.logger.Info("Tickets already issued for booking (idempotent skip)",
				zap.String("booking_id", event.BookingID.String()),
				zap.String("booking_code", event.BookingCode),
			)
		}
		return nil
	}

	ticketCodes := make([]string, len(tickets))
	for i, t := range tickets {
		ticketCodes[i] = t.TicketCode
	}

	contact, err := c.store.GetUserContact(ctx, event.UserID)
	if err != nil {
		return err
	}

	toEmail := "unknown@ticket-booking.local"
	fullName := "Customer"
	if contact != nil {
		toEmail = contact.Email
		fullName = contact.FullName
	}

	if err := c.mailer.SendETickets(ctx, mailer.ETicketEmailData{
		ToEmail:     toEmail,
		FullName:    fullName,
		BookingCode: event.BookingCode,
		TicketCodes: ticketCodes,
	}); err != nil {
		return fmt.Errorf("failed to send e-ticket email: %w", err)
	}

	if c.logger != nil {
		c.logger.Info("Issued e-tickets for OrderPaid event",
			zap.String("booking_code", event.BookingCode),
			zap.Int("count", len(ticketCodes)),
		)
	}

	return nil
}

func generateUniqueTicketCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("TKT-%s", strings.ToUpper(hex.EncodeToString(b))), nil
}
