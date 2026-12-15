package mailer_test

import (
	"context"
	"testing"

	"go.uber.org/zap/zaptest"

	"ticket-booking-go/internal/platform/mailer"
)

func TestLoggerMailer_SendETickets(t *testing.T) {
	log := zaptest.NewLogger(t)
	m := mailer.NewLoggerMailer(log)

	err := m.SendETickets(context.Background(), mailer.ETicketEmailData{
		ToEmail:     "customer@example.com",
		FullName:    "Jane Doe",
		BookingCode: "BK-12345",
		TicketCodes: []string{"TKT-AAA111", "TKT-BBB222"},
	})
	if err != nil {
		t.Fatalf("unexpected error sending mock e-tickets: %v", err)
	}
}
