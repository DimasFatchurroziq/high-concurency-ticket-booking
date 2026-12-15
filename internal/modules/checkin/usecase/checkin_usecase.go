package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/checkin/domain"
)

var ErrValidation = errors.New("validation error")

type ScanTicketCommand struct {
	TicketCode string    `json:"ticket_code" validate:"required,min=3,max=64"`
	StaffID    uuid.UUID `json:"staff_id" validate:"required"`
}

type ScanTicketResult struct {
	Ticket  *domain.Ticket `json:"ticket"`
	Message string         `json:"message"`
}

type CheckInUsecase interface {
	ScanTicket(ctx context.Context, cmd ScanTicketCommand) (*ScanTicketResult, error)
}

type checkInUsecase struct {
	repo      domain.CheckInRepository
	validator *validator.Validate
}

func NewCheckInUsecase(repo domain.CheckInRepository) CheckInUsecase {
	return &checkInUsecase{
		repo:      repo,
		validator: validator.New(),
	}
}

func (u *checkInUsecase) ScanTicket(ctx context.Context, cmd ScanTicketCommand) (*ScanTicketResult, error) {
	cmd.TicketCode = strings.TrimSpace(cmd.TicketCode)
	if err := u.validator.Struct(cmd); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	if cmd.StaffID == uuid.Nil {
		return nil, fmt.Errorf("%w: staff_id is required", ErrValidation)
	}

	ticket, err := u.repo.AtomicCheckIn(ctx, cmd.TicketCode, cmd.StaffID)
	if err != nil {
		return nil, err
	}

	return &ScanTicketResult{
		Ticket:  ticket,
		Message: "Check-in successful",
	}, nil
}
