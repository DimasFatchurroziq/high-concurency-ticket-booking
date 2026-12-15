package worker_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap/zaptest"

	"ticket-booking-go/internal/platform/mailer"
	"ticket-booking-go/internal/worker"
)

type mockIssuanceStore struct {
	ticketsByBooking map[uuid.UUID][]worker.IssuedTicket
	users            map[uuid.UUID]*worker.UserContact
}

func newMockIssuanceStore() *mockIssuanceStore {
	return &mockIssuanceStore{
		ticketsByBooking: make(map[uuid.UUID][]worker.IssuedTicket),
		users:            make(map[uuid.UUID]*worker.UserContact),
	}
}

func (s *mockIssuanceStore) IssueTicketsForBooking(
	ctx context.Context,
	event worker.OrderPaidEvent,
	codeGen func() (string, error),
) ([]worker.IssuedTicket, bool, error) {
	if existing, ok := s.ticketsByBooking[event.BookingID]; ok && len(existing) > 0 {
		return existing, true, nil
	}

	issued := make([]worker.IssuedTicket, 0, event.Quantity)
	for i := int32(0); i < event.Quantity; i++ {
		code, err := codeGen()
		if err != nil {
			return nil, false, err
		}
		issued = append(issued, worker.IssuedTicket{
			ID:               uuid.New(),
			BookingID:        event.BookingID,
			TicketCode:       code,
			UserID:           event.UserID,
			TicketCategoryID: event.TicketCategoryID,
		})
	}
	s.ticketsByBooking[event.BookingID] = issued
	return issued, false, nil
}

func (s *mockIssuanceStore) GetUserContact(ctx context.Context, userID uuid.UUID) (*worker.UserContact, error) {
	return s.users[userID], nil
}

type mockMailer struct {
	sent []mailer.ETicketEmailData
}

func (m *mockMailer) SendETickets(ctx context.Context, data mailer.ETicketEmailData) error {
	m.sent = append(m.sent, data)
	return nil
}

type noopConsumer struct{}

func (n *noopConsumer) Consume(ctx context.Context, queueName string, handler func(ctx context.Context, body []byte) error) error {
	return nil
}

func TestOrderPaidConsumer_HandleMessage_GeneratesNTicketsAndEmails(t *testing.T) {
	store := newMockIssuanceStore()
	mail := &mockMailer{}
	log := zaptest.NewLogger(t)

	userID := uuid.New()
	bookingID := uuid.New()
	store.users[userID] = &worker.UserContact{
		Email:    "buyer@example.com",
		FullName: "Buyer One",
	}

	consumer := worker.NewOrderPaidConsumer(&noopConsumer{}, store, mail, log)

	event := worker.OrderPaidEvent{
		BookingID:        bookingID,
		BookingCode:      "BK-ORDER-999",
		UserID:           userID,
		TicketCategoryID: uuid.New(),
		Quantity:         3,
		TotalAmount:      750000,
		PaidAt:           time.Now().UTC(),
	}
	body, _ := json.Marshal(event)

	// 1. First delivery -> inserts 3 unique tickets + sends 1 email
	if err := consumer.HandleMessage(context.Background(), body); err != nil {
		t.Fatalf("unexpected error handling OrderPaid message: %v", err)
	}

	issued := store.ticketsByBooking[bookingID]
	if len(issued) != 3 {
		t.Fatalf("expected 3 tickets issued, got %d", len(issued))
	}

	seenCodes := make(map[string]bool)
	for _, tk := range issued {
		if tk.TicketCode == "" {
			t.Error("expected non-empty ticket code")
		}
		if seenCodes[tk.TicketCode] {
			t.Errorf("duplicate ticket code generated: %s", tk.TicketCode)
		}
		seenCodes[tk.TicketCode] = true
	}

	if len(mail.sent) != 1 {
		t.Fatalf("expected 1 email sent, got %d", len(mail.sent))
	}
	if mail.sent[0].ToEmail != "buyer@example.com" || len(mail.sent[0].TicketCodes) != 3 {
		t.Errorf("unexpected email payload: %+v", mail.sent[0])
	}

	// 2. Redelivery -> idempotent skip (no duplicate tickets, no extra email)
	if err := consumer.HandleMessage(context.Background(), body); err != nil {
		t.Fatalf("unexpected error on redelivery: %v", err)
	}
	if len(store.ticketsByBooking[bookingID]) != 3 {
		t.Errorf("expected ticket count to stay 3, got %d", len(store.ticketsByBooking[bookingID]))
	}
	if len(mail.sent) != 1 {
		t.Errorf("expected email count to stay 1 on redelivery, got %d", len(mail.sent))
	}
}
