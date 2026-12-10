package auth

import (
	"strings"
	"testing"
)

func TestPasswordHashing(t *testing.T) {

	password := "Example-Strong-Password-123"

	first, err := HashPassword(password)

	if err != nil {
		t.Fatal(err)
	}

	second, err := HashPassword(password)

	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatal("random salt was not applied")
	}

	if strings.Contains(first, password) {
		t.Fatal("plaintext password exposed")
	}

	if !VerifyPassword(password, first) {
		t.Fatal("correct password rejected")
	}

	if VerifyPassword("Incorrect-password-123", first) {
		t.Fatal("incorrect password accepted")
	}

	if !strings.HasPrefix(first, "$argon2id$") {
		t.Fatal("unexpected hashing algorithm")
	}
}

func TestPasswordValidation(t *testing.T) {

	for _, password := range []string{
		"",
		"short",
		strings.Repeat("a", 129),
	} {
		if _, err := HashPassword(password); err == nil {
			t.Error("invalid password accepted")
		}
	}
}

func TestMalformedPasswordHash(t *testing.T) {

	password := "Example-Strong-Password-123"

	for _, hash := range []string{
		"",
		"invalid-hash",
		hashPrefix + "invalid$invalid",
		strings.Repeat("a", 1000),
	} {
		if VerifyPassword(password, hash) {
			t.Error("malformed hash accepted")
		}
	}
}
