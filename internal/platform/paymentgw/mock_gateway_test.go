package paymentgw_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"ticket-booking-go/internal/platform/paymentgw"
)

func TestMockPaymentGateway_CreateAndSignature(t *testing.T) {
	secret := "my-secret-key-for-payment-gateway-signature"
	gw := paymentgw.NewMockPaymentGateway(secret)

	bookingID := uuid.New()
	code := "BK-12345"
	amount := 250000.0

	res, err := gw.CreatePayment(context.Background(), paymentgw.CreatePaymentRequest{
		BookingID:   bookingID,
		BookingCode: code,
		Amount:      amount,
	})
	if err != nil {
		t.Fatalf("unexpected error creating payment: %v", err)
	}

	if res.Gateway != "MOCK_PG" {
		t.Errorf("expected gateway MOCK_PG, got %s", res.Gateway)
	}
	if res.TransactionID != "TXN-"+code {
		t.Errorf("expected transaction ID TXN-%s, got %s", code, res.TransactionID)
	}

	// Verify HMAC-SHA256 signature
	sig := gw.GenerateSignature(code, amount, "SUCCESS")
	if sig == "" {
		t.Fatal("expected non-empty signature")
	}

	valid := gw.VerifySignature(sig, code, amount, "SUCCESS")
	if !valid {
		t.Error("expected signature to be valid")
	}

	invalid := gw.VerifySignature("wrong-signature", code, amount, "SUCCESS")
	if invalid {
		t.Error("expected wrong signature to be invalid")
	}
}
