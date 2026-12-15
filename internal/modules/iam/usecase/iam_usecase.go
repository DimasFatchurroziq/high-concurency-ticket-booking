package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/security"
)

type RegisterCommand struct {
	Email       string  `json:"email" validate:"required,email"`
	Password    string  `json:"password" validate:"required,min=8"`
	FullName    string  `json:"full_name" validate:"required,min=2,max=100"`
	PhoneNumber *string `json:"phone_number,omitempty" validate:"omitempty,max=20"`
	Role        string  `json:"role,omitempty"` // Defaults to CUSTOMER if empty
}

type RegisterResult struct {
	User         *domain.User `json:"user"`
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
}

type LoginCommand struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

type LoginResult struct {
	User         *domain.User `json:"user"`
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
}

type GetMeResult struct {
	User *domain.User `json:"user"`
}

type IAMUsecase interface {
	Register(ctx context.Context, cmd RegisterCommand) (*RegisterResult, error)
	Login(ctx context.Context, cmd LoginCommand) (*LoginResult, error)
	GetMe(ctx context.Context, userID uuid.UUID) (*GetMeResult, error)
}

type iamUsecase struct {
	repo         domain.UserRepository
	hasher       security.PasswordHasher
	jwtManager   *security.JWTManager
	validator    *validator.Validate
	refreshTTL   time.Duration
}

func NewIAMUsecase(
	repo domain.UserRepository,
	hasher security.PasswordHasher,
	jwtManager *security.JWTManager,
	refreshTTL time.Duration,
) IAMUsecase {
	if refreshTTL <= 0 {
		refreshTTL = 7 * 24 * time.Hour
	}
	return &iamUsecase{
		repo:       repo,
		hasher:     hasher,
		jwtManager: jwtManager,
		validator:  validator.New(),
		refreshTTL: refreshTTL,
	}
}

func (u *iamUsecase) Register(ctx context.Context, cmd RegisterCommand) (*RegisterResult, error) {
	if err := u.validator.Struct(cmd); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	role := domain.RoleCustomer
	if cmd.Role != "" {
		r := domain.UserRole(cmd.Role)
		if !r.IsValid() {
			return nil, domain.ErrInvalidRole
		}
		role = r
	}

	// Verify email uniqueness
	existingUser, err := u.repo.FindByEmail(ctx, cmd.Email)
	if err == nil && existingUser != nil {
		return nil, domain.ErrEmailAlreadyExists
	}
	if err != nil && !errors.Is(err, domain.ErrUserNotFound) {
		return nil, err
	}

	hashedPassword, err := u.hasher.HashPassword(cmd.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	newUser := &domain.User{
		Email:        cmd.Email,
		PasswordHash: hashedPassword,
		FullName:     cmd.FullName,
		PhoneNumber:  cmd.PhoneNumber,
		Role:         role,
	}

	createdUser, err := u.repo.Create(ctx, newUser)
	if err != nil {
		return nil, err
	}

	// Generate Access Token strictly using domain.UserRole
	accessToken, err := u.jwtManager.Generate(createdUser.ID, createdUser.Role)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := generateSecureRandomToken(32)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	if err := u.repo.SaveRefreshToken(ctx, createdUser.ID, refreshToken, u.refreshTTL); err != nil {
		return nil, fmt.Errorf("failed to save refresh token: %w", err)
	}

	return &RegisterResult{
		User:         createdUser,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}

func (u *iamUsecase) Login(ctx context.Context, cmd LoginCommand) (*LoginResult, error) {
	if err := u.validator.Struct(cmd); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	user, err := u.repo.FindByEmail(ctx, cmd.Email)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil, domain.ErrInvalidCredentials
		}
		return nil, err
	}

	if err := u.hasher.ComparePassword(user.PasswordHash, cmd.Password); err != nil {
		return nil, domain.ErrInvalidCredentials
	}

	accessToken, err := u.jwtManager.Generate(user.ID, user.Role)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := generateSecureRandomToken(32)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	if err := u.repo.SaveRefreshToken(ctx, user.ID, refreshToken, u.refreshTTL); err != nil {
		return nil, fmt.Errorf("failed to save refresh token: %w", err)
	}

	return &LoginResult{
		User:         user,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}

func (u *iamUsecase) GetMe(ctx context.Context, userID uuid.UUID) (*GetMeResult, error) {
	user, err := u.repo.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	return &GetMeResult{User: user}, nil
}

func generateSecureRandomToken(length int) (string, error) {
	bytes := make([]byte, length)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}
