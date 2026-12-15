package mailer

import (
	"context"

	"go.uber.org/zap"
)

type ETicketEmailData struct {
	ToEmail     string
	FullName    string
	BookingCode string
	TicketCodes []string
}

type Mailer interface {
	SendETickets(ctx context.Context, data ETicketEmailData) error
}

// LoggerMailer is a mock mailer that logs outgoing e-ticket emails via Zap.
type LoggerMailer struct {
	logger *zap.Logger
}

func NewLoggerMailer(logger *zap.Logger) *LoggerMailer {
	return &LoggerMailer{logger: logger}
}

func (m *LoggerMailer) SendETickets(ctx context.Context, data ETicketEmailData) error {
	if m.logger != nil {
		m.logger.Info("Mock Email Sent: E-Tickets issued",
			zap.String("to", data.ToEmail),
			zap.String("full_name", data.FullName),
			zap.String("booking_code", data.BookingCode),
			zap.Strings("ticket_codes", data.TicketCodes),
			zap.Int("ticket_count", len(data.TicketCodes)),
		)
	}
	return nil
}
