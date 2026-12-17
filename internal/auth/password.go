package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	saltLength = 16
	keyLength  = 32
	timeCost   = 3
	memoryCost = 64 * 1024
	threads    = 2
)

// HashPassword hashes a password using Argon2id.
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", fmt.Errorf("password must not be empty")
	}

	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		timeCost,
		memoryCost,
		threads,
		keyLength,
	)

	encodedSalt := base64.RawStdEncoding.EncodeToString(salt)
	encodedHash := base64.RawStdEncoding.EncodeToString(hash)

	return encodedSalt + ":" + encodedHash, nil
}

// VerifyPassword checks whether a password matches its stored hash.
func VerifyPassword(password, stored string) (bool, error) {
	if password == "" {
		return false, nil
	}

	parts := strings.Split(stored, ":")
	if len(parts) != 2 {
		return false, fmt.Errorf("invalid stored password hash")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[0])
	if err != nil || len(salt) != saltLength {
		return false, fmt.Errorf("invalid password salt")
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil || len(expectedHash) != keyLength {
		return false, fmt.Errorf("invalid password hash")
	}

	actualHash := argon2.IDKey(
		[]byte(password),
		salt,
		timeCost,
		memoryCost,
		threads,
		keyLength,
	)

	return subtle.ConstantTimeCompare(actualHash, expectedHash) == 1, nil
}
