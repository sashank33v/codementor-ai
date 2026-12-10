package auth

import (
	"encoding/hex"
	"errors"
	"regexp"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	AccessTokenTTL = 15 * time.Minute
	tokenIssuer    = "codementor-backend"
	tokenAudience  = "codementor-api"
)

var uuidPattern = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
)

var ErrInvalidToken = errors.New("invalid access token")

type TokenManager struct {
	key []byte
}

type AccessClaims struct {
	TokenUse string `json:"token_use"`
	jwt.RegisteredClaims
}

func NewTokenManager(secret string) (*TokenManager, error) {

	key, err := hex.DecodeString(secret)

	if err != nil || len(key) != 32 {
		return nil, errors.New(
			"JWT_SECRET must contain 64 hexadecimal characters",
		)
	}

	return &TokenManager{key: key}, nil
}

func (m *TokenManager) Issue(userID string) (string, error) {

	if !uuidPattern.MatchString(userID) {
		return "", errors.New("invalid user identity")
	}

	now := time.Now().UTC().Truncate(time.Second)

	claims := AccessClaims{
		TokenUse: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			Issuer:    tokenIssuer,
			Audience:  jwt.ClaimStrings{tokenAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}

	token := jwt.NewWithClaims(
		jwt.SigningMethodHS256,
		claims,
	)

	return token.SignedString(m.key)
}

func (m *TokenManager) Verify(rawToken string) (string, error) {

	if rawToken == "" || len(rawToken) > 4096 {
		return "", ErrInvalidToken
	}

	claims := &AccessClaims{}

	token, err := jwt.ParseWithClaims(
		rawToken,
		claims,
		func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, ErrInvalidToken
			}

			return m.key, nil
		},
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(tokenIssuer),
		jwt.WithAudience(tokenAudience),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithStrictDecoding(),
	)

	if err != nil || token == nil || !token.Valid {
		return "", ErrInvalidToken
	}

	if claims.TokenUse != "access" ||
		claims.IssuedAt == nil ||
		!uuidPattern.MatchString(claims.Subject) {

		return "", ErrInvalidToken
	}

	lifetime := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time)

	if lifetime <= 0 || lifetime > AccessTokenTTL {
		return "", ErrInvalidToken
	}

	return claims.Subject, nil
}
