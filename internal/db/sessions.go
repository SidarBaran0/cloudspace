package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// CreateSession creates a session and returns its raw token.
// Only the token hash is stored in the database.
func CreateSession(ctx context.Context, pool *pgxpool.Pool, userID int64, duration time.Duration) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("user ID must be positive")
	}
	if duration <= 0 {
		return "", fmt.Errorf("session duration must be positive")
	}

	randomToken := make([]byte, 32)
	if _, err := rand.Read(randomToken); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}

	token := hex.EncodeToString(randomToken)
	tokenHash := sha256.Sum256([]byte(token))
	tokenHashString := hex.EncodeToString(tokenHash[:])
	expiresAt := time.Now().Add(duration)

	_, err := pool.Exec(
		ctx,
		`INSERT INTO sessions (user_id, token_hash, expires_at)
		 VALUES ($1, $2, $3)`,
		userID,
		tokenHashString,
		expiresAt,
	)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}

	return token, nil
}

// GetSessionUserID returns the user ID for a valid, unexpired session token.
func GetSessionUserID(ctx context.Context, pool *pgxpool.Pool, token string) (int64, error) {
	if token == "" {
		return 0, fmt.Errorf("session token must not be empty")
	}

	tokenHash := sha256.Sum256([]byte(token))
	tokenHashString := hex.EncodeToString(tokenHash[:])

	var userID int64
	err := pool.QueryRow(
		ctx,
		`SELECT user_id
		 FROM sessions
		 WHERE token_hash = $1 AND expires_at > NOW()`,
		tokenHashString,
	).Scan(&userID)
	if err != nil {
		return 0, fmt.Errorf("get session user: %w", err)
	}

	return userID, nil
}

// DeleteSession invalidates a session by deleting its token hash.
func DeleteSession(ctx context.Context, pool *pgxpool.Pool, token string) error {
	if token == "" {
		return fmt.Errorf("session token must not be empty")
	}

	tokenHash := sha256.Sum256([]byte(token))
	tokenHashString := hex.EncodeToString(tokenHash[:])

	result, err := pool.Exec(
		ctx,
		`DELETE FROM sessions WHERE token_hash = $1`,
		tokenHashString,
	)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}

	if result.RowsAffected() == 0 {
		return fmt.Errorf("session not found")
	}

	return nil
}

// GetSessionDetails returns the user ID and expiry for a valid session.
func GetSessionDetails(ctx context.Context, pool *pgxpool.Pool, token string) (int64, time.Time, error) {
	if token == "" {
		return 0, time.Time{}, fmt.Errorf("session token must not be empty")
	}

	tokenHash := sha256.Sum256([]byte(token))
	tokenHashString := hex.EncodeToString(tokenHash[:])

	var userID int64
	var expiresAt time.Time

	err := pool.QueryRow(
		ctx,
		`SELECT user_id, expires_at
                 FROM sessions
                 WHERE token_hash = $1 AND expires_at > NOW()`,
		tokenHashString,
	).Scan(&userID, &expiresAt)

	if err != nil {
		return 0, time.Time{}, fmt.Errorf("get session details: %w", err)
	}

	return userID, expiresAt, nil
}
