package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	memory      uint32 = 19 * 1024
	iterations  uint32 = 2
	parallelism uint8  = 1
	saltLength         = 16
	keyLength   uint32 = 32

	hashPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"
)

var encoding = base64.RawStdEncoding

func ValidatePassword(password string) error {
	length := utf8.RuneCountInString(password)

	if length < 15 || length > 128 ||
		len(password) > 512 {

		return errors.New(
			"password must contain 15 to 128 characters",
		)
	}

	return nil
}

func HashPassword(password string) (string, error) {

	if err := ValidatePassword(password); err != nil {
		return "", err
	}

	salt := make([]byte, saltLength)

	if _, err := rand.Read(salt); err != nil {
		return "", err
	}

	key := argon2.IDKey(
		[]byte(password),
		salt,
		iterations,
		memory,
		parallelism,
		keyLength,
	)

	return fmt.Sprintf(
		"%s%s$%s",
		hashPrefix,
		encoding.EncodeToString(salt),
		encoding.EncodeToString(key),
	), nil
}

func VerifyPassword(password, storedHash string) bool {

	if ValidatePassword(password) != nil ||
		!strings.HasPrefix(storedHash, hashPrefix) ||
		len(storedHash) > 200 {

		return false
	}

	parts := strings.Split(
		strings.TrimPrefix(storedHash, hashPrefix),
		"$",
	)

	if len(parts) != 2 {
		return false
	}

	salt, err := encoding.DecodeString(parts[0])

	if err != nil || len(salt) != saltLength {
		return false
	}

	expected, err := encoding.DecodeString(parts[1])

	if err != nil || len(expected) != int(keyLength) {
		return false
	}

	actual := argon2.IDKey(
		[]byte(password),
		salt,
		iterations,
		memory,
		parallelism,
		keyLength,
	)

	return subtle.ConstantTimeCompare(
		actual,
		expected,
	) == 1
}
