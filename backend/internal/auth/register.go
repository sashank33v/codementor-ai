package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type RegisterRequest struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Password    string `json:"password"`
}

type User struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	CreatedAt   time.Time `json:"created_at"`
}

var ErrEmailExists = errors.New("email already registered")

func normalizeRegistration(req *RegisterRequest) error {

	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	if req.DisplayName == "" ||
		utf8.RuneCountInString(req.DisplayName) > 100 ||
		strings.ContainsRune(req.DisplayName, 0) {

		return errors.New("invalid display name")
	}

	address, err := mail.ParseAddress(req.Email)

	if err != nil ||
		len(req.Email) > 254 ||
		address.Name != "" ||
		address.Address != req.Email {

		return errors.New("invalid email address")
	}

	for _, r := range req.Email {
		if r > 127 {
			return errors.New("invalid email address")
		}
	}

	return ValidatePassword(req.Password)
}

// Create the user and preferences atomically.
func createUser(
	ctx context.Context,
	pool *pgxpool.Pool,
	req RegisterRequest,
	passwordHash string,
) (User, error) {

	var user User

	tx, err := pool.Begin(ctx)

	if err != nil {
		return user, err
	}

	defer tx.Rollback(ctx)

	err = tx.QueryRow(
		ctx,
		`INSERT INTO users
		    (display_name, email, password_hash)
		 VALUES ($1, $2, $3)
		 RETURNING id::text, display_name,
		           email, created_at`,
		req.DisplayName,
		req.Email,
		passwordHash,
	).Scan(
		&user.ID,
		&user.DisplayName,
		&user.Email,
		&user.CreatedAt,
	)

	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) &&
			pgErr.Code == "23505" &&
			pgErr.ConstraintName == "users_email_unique_idx" {

			return user, ErrEmailExists
		}

		return user, err
	}

	_, err = tx.Exec(
		ctx,
		`INSERT INTO user_preferences (user_id)
		 VALUES ($1::uuid)`,
		user.ID,
	)

	if err != nil {
		return user, err
	}

	if err := tx.Commit(ctx); err != nil {
		return user, err
	}

	return user, nil
}

func RegisterRoutes(
	router *gin.Engine,
	pool *pgxpool.Pool,
) {

	// Bound concurrent expensive password hashing.
	slots := make(chan struct{}, 4)

	group := router.Group("/api/v1/auth")

	group.POST("/register", func(c *gin.Context) {

		c.Header("Cache-Control", "no-store")

		// Limit request body to 8 KiB.
		c.Request.Body = http.MaxBytesReader(
			c.Writer,
			c.Request.Body,
			8*1024,
		)

		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()

		var req RegisterRequest

		if err := decoder.Decode(&req); err != nil {
			var sizeErr *http.MaxBytesError

			if errors.As(err, &sizeErr) {
				c.JSON(http.StatusRequestEntityTooLarge,
					gin.H{"error": "request too large"})
				return
			}

			c.JSON(http.StatusBadRequest,
				gin.H{"error": "invalid request"})
			return
		}

		if err := decoder.Decode(new(any)); err != io.EOF {
			c.JSON(http.StatusBadRequest,
				gin.H{"error": "invalid request"})
			return
		}

		if err := normalizeRegistration(&req); err != nil {
			c.JSON(http.StatusBadRequest,
				gin.H{"error": err.Error()})
			return
		}

		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			c.Header("Retry-After", "1")

			c.JSON(http.StatusTooManyRequests,
				gin.H{"error": "server busy, retry later"})
			return
		}

		hash, err := HashPassword(req.Password)

		if err != nil {
			c.JSON(http.StatusInternalServerError,
				gin.H{"error": "registration failed"})
			return
		}

		ctx, cancel := context.WithTimeout(
			c.Request.Context(),
			5*time.Second,
		)

		defer cancel()

		user, err := createUser(ctx, pool, req, hash)

		if errors.Is(err, ErrEmailExists) {
			c.JSON(http.StatusConflict,
				gin.H{"error": "email already registered"})
			return
		}

		if err != nil {
			c.JSON(http.StatusInternalServerError,
				gin.H{"error": "registration failed"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"message": "registration successful",
			"user":    user,
		})
	})
}
