package repository

import (
	"context"

	"github.com/google/uuid"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type SqlcCategoryLookup struct {
	queries *sqlc.Queries
}

func NewSqlcCategoryLookup(queries *sqlc.Queries) *SqlcCategoryLookup {
	return &SqlcCategoryLookup{queries: queries}
}

func (l *SqlcCategoryLookup) GetCategoryPrice(ctx context.Context, categoryID uuid.UUID) (float64, error) {
	cat, err := l.queries.GetTicketCategoryByID(ctx, categoryID)
	if err != nil {
		return 0, err
	}
	price, _ := cat.Price.Float64Value()
	return price.Float64, nil
}
