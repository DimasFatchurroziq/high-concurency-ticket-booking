package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"

	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type UserRepository struct {
	queries *sqlc.Queries
	redis   *redis.Client
}

func NewUserRepository(queries *sqlc.Queries, redisClient *redis.Client) *UserRepository {
	return &UserRepository{
		queries: queries,
		redis:   redisClient,
	}
}

// ToDomainUser performs a complete, explicit mapping of all fields from sqlc.User to domain.User.
func ToDomainUser(u sqlc.User) *domain.User {
	var phone *string
	if u.PhoneNumber.Valid {
		phone = &u.PhoneNumber.String
	}

	return &domain.User{
		ID:           u.ID,
		Email:        u.Email,
		PasswordHash: u.PasswordHash,
		FullName:     u.FullName,
		PhoneNumber:  phone,
		Role:         domain.UserRole(u.Role),
		CreatedAt:    u.CreatedAt.Time,
		UpdatedAt:    u.UpdatedAt.Time,
	}
}

func (r *UserRepository) Create(ctx context.Context, u *domain.User) (*domain.User, error) {
	var phoneText pgtype.Text
	if u.PhoneNumber != nil && *u.PhoneNumber != "" {
		phoneText = pgtype.Text{String: *u.PhoneNumber, Valid: true}
	}

	params := sqlc.CreateUserParams{
		Email:        u.Email,
		PasswordHash: u.PasswordHash,
		FullName:     u.FullName,
		PhoneNumber:  phoneText,
		Role:         sqlc.UserRole(u.Role),
	}

	createdUser, err := r.queries.CreateUser(ctx, params)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, domain.ErrEmailAlreadyExists
		}
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	return ToDomainUser(createdUser), nil
}

func (r *UserRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	user, err := r.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user by id: %w", err)
	}

	return ToDomainUser(user), nil
}

func (r *UserRepository) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	user, err := r.queries.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}

	return ToDomainUser(user), nil
}

func (r *UserRepository) SaveRefreshToken(ctx context.Context, userID uuid.UUID, token string, ttl time.Duration) error {
	key := fmt.Sprintf("refresh_token:%s", userID.String())
	return r.redis.Set(ctx, key, token, ttl).Err()
}

func (r *UserRepository) GetRefreshToken(ctx context.Context, userID uuid.UUID) (string, error) {
	key := fmt.Sprintf("refresh_token:%s", userID.String())
	val, err := r.redis.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", domain.ErrUnauthorized
	}
	return val, err
}

func (r *UserRepository) DeleteRefreshToken(ctx context.Context, userID uuid.UUID) error {
	key := fmt.Sprintf("refresh_token:%s", userID.String())
	return r.redis.Del(ctx, key).Err()
}
