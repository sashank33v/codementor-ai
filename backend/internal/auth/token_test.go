package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testUserID = "12345678-1234-1234-1234-123456789abc"
const testSessionID = "87654321-4321-4321-4321-cba987654321"

func testTokenManager(t *testing.T) *TokenManager {

	t.Helper()

	manager, err := NewTokenManager(
		strings.Repeat("ab", 32),
	)

	if err != nil {
		t.Fatal(err)
	}

	return manager
}

func TestInvalidJWTSecret(t *testing.T) {

	for _, secret := range []string{
		"",
		"short",
		strings.Repeat("zz", 32),
		strings.Repeat("ab", 31),
	} {
		if _, err := NewTokenManager(secret); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
}

func TestJWTIssueAndVerify(t *testing.T) {

	manager := testTokenManager(t)

	token, err := manager.Issue(testUserID, testSessionID)

	if err != nil {
		t.Fatal(err)
	}

	userID, err := manager.Verify(token)

	if err != nil || userID != testUserID {
		t.Fatal("valid token verification failed")
	}

	if _, err := manager.Issue("invalid-user", testSessionID); err == nil {
		t.Fatal("invalid user identity accepted")
	}
}

func TestJWTRejectsInvalidTokens(t *testing.T) {

	manager := testTokenManager(t)

	now := time.Now().UTC().Truncate(time.Second)

	validClaims := AccessClaims{
		TokenUse:  "access",
		SessionID: testSessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   testUserID,
			Issuer:    tokenIssuer,
			Audience:  jwt.ClaimStrings{tokenAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}

	tests := []struct {
		name   string
		change func(*AccessClaims)
	}{
		{"Expired", func(c *AccessClaims) {
			c.IssuedAt = jwt.NewNumericDate(now.Add(-time.Hour))
			c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Minute))
		}},
		{"WrongIssuer", func(c *AccessClaims) {
			c.Issuer = "another-service"
		}},
		{"WrongAudience", func(c *AccessClaims) {
			c.Audience = jwt.ClaimStrings{"another-api"}
		}},
		{"MissingExpiration", func(c *AccessClaims) {
			c.ExpiresAt = nil
		}},
		{"MissingIssuedAt", func(c *AccessClaims) {
			c.IssuedAt = nil
		}},
		{"InvalidSubject", func(c *AccessClaims) {
			c.Subject = "invalid-user"
		}},
		{"MissingSession", func(c *AccessClaims) { c.SessionID = "" }},
		{"WrongTokenUse", func(c *AccessClaims) {
			c.TokenUse = "refresh"
		}},
		{"ExcessiveLifetime", func(c *AccessClaims) {
			c.ExpiresAt = jwt.NewNumericDate(now.Add(time.Hour))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			claims := validClaims
			tt.change(&claims)

			token, err := jwt.NewWithClaims(
				jwt.SigningMethodHS256,
				claims,
			).SignedString(manager.key)

			if err != nil {
				t.Fatal(err)
			}

			if _, err := manager.Verify(token); err == nil {
				t.Fatal("invalid claims accepted")
			}
		})
	}
}

func TestJWTSignatureProtection(t *testing.T) {

	manager := testTokenManager(t)

	token, err := manager.Issue(testUserID, testSessionID)

	if err != nil {
		t.Fatal(err)
	}

	other, err := NewTokenManager(
		strings.Repeat("cd", 32),
	)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := other.Verify(token); err == nil {
		t.Fatal("wrong signing key accepted")
	}

	now := time.Now().UTC()

	claims := AccessClaims{
		TokenUse:  "access",
		SessionID: testSessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   testUserID,
			Issuer:    tokenIssuer,
			Audience:  jwt.ClaimStrings{tokenAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}

	wrongAlgorithm, err := jwt.NewWithClaims(
		jwt.SigningMethodHS384,
		claims,
	).SignedString(manager.key)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := manager.Verify(wrongAlgorithm); err == nil {
		t.Fatal("wrong signing algorithm accepted")
	}

	for _, raw := range []string{
		"",
		"invalid-token",
		token + "modified",
		strings.Repeat("a", 5000),
	} {
		if _, err := manager.Verify(raw); err == nil {
			t.Fatal("malformed token accepted")
		}
	}
}
