package paymentgw

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

type CreatePaymentRequest struct {
	BookingID   uuid.UUID
	BookingCode string
	Amount      float64
}

type PaymentResult struct {
	TransactionID string
	PaymentURL    string
	Gateway       string
}

type PaymentGatewayClient interface {
	CreatePayment(ctx context.Context, req CreatePaymentRequest) (*PaymentResult, error)
	GenerateSignature(bookingCode string, amount float64, status string) string
	VerifySignature(signature string, bookingCode string, amount float64, status string) bool
}

type MockPaymentGateway struct {
	secretKey string
}

func NewMockPaymentGateway(secretKey string) *MockPaymentGateway {
	return &MockPaymentGateway{
		secretKey: secretKey,
	}
}

func (m *MockPaymentGateway) CreatePayment(ctx context.Context, req CreatePaymentRequest) (*PaymentResult, error) {
	txnID := fmt.Sprintf("TXN-%s", req.BookingCode)
	paymentURL := fmt.Sprintf("https://mock-payment-gateway.internal/pay/%s", req.BookingCode)

	return &PaymentResult{
		TransactionID: txnID,
		PaymentURL:    paymentURL,
		Gateway:       "MOCK_PG",
	}, nil
}

// GenerateSignature generates HMAC-SHA256 signature for mock webhook verification.
func (m *MockPaymentGateway) GenerateSignature(bookingCode string, amount float64, status string) string {
	payload := fmt.Sprintf("%s:%.2f:%s", bookingCode, amount, status)
	h := hmac.New(sha256.New, []byte(m.secretKey))
	h.Write([]byte(payload))
	return hex.EncodeToString(h.Sum(nil))
}

func (m *MockPaymentGateway) VerifySignature(signature string, bookingCode string, amount float64, status string) bool {
	expected := m.GenerateSignature(bookingCode, amount, status)
	return hmac.Equal([]byte(expected), []byte(signature))
}
