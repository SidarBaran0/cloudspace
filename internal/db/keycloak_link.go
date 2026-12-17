package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CreateKeycloakLinkChallenge creates a short-lived, one-time challenge.
// Only the challenge hash is stored in the database.
func CreateKeycloakLinkChallenge(
	ctx context.Context,
	pool *pgxpool.Pool,
	userID int64,
) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("user ID must be positive")
	}

	randomBytes := make([]byte, 32)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", fmt.Errorf("generate link challenge: %w", err)
	}

	challenge := hex.EncodeToString(randomBytes)
	hash := sha256.Sum256([]byte(challenge))
	hashString := hex.EncodeToString(hash[:])

	_, err := pool.Exec(
		ctx,
		`INSERT INTO keycloak_link_challenges
		 (challenge_hash, user_id, expires_at)
		 VALUES ($1, $2, $3)`,
		hashString,
		userID,
		time.Now().Add(5*time.Minute),
	)
	if err != nil {
		return "", fmt.Errorf("store link challenge: %w", err)
	}

	return challenge, nil
}

// LinkKeycloakUser consumes a challenge and links the Keycloak subject
// to the existing local account. The operation is atomic.
func LinkKeycloakUser(
	ctx context.Context,
	pool *pgxpool.Pool,
	challenge, subject string,
) error {
	if challenge == "" || subject == "" {
		return fmt.Errorf("challenge and Keycloak subject must not be empty")
	}

	hash := sha256.Sum256([]byte(challenge))
	hashString := hex.EncodeToString(hash[:])

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Keycloak link transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var userID int64
	err = tx.QueryRow(
		ctx,
		`DELETE FROM keycloak_link_challenges
		 WHERE challenge_hash = $1 AND expires_at > NOW()
		 RETURNING user_id`,
		hashString,
	).Scan(&userID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return fmt.Errorf("invalid or expired link challenge: %w", err)
		}
		return fmt.Errorf("consume link challenge: %w", err)
	}

	_, err = tx.Exec(
		ctx,
		`UPDATE users
		 SET keycloak_sub = $1
		 WHERE id = $2 AND keycloak_sub IS NULL`,
		subject,
		userID,
	)
	if err != nil {
		return fmt.Errorf("link Keycloak identity: %w", err)
	}

	var linkedUserID int64
	err = tx.QueryRow(
		ctx,
		`SELECT id FROM users WHERE keycloak_sub = $1`,
		subject,
	).Scan(&linkedUserID)
	if err != nil {
		return fmt.Errorf("verify Keycloak link: %w", err)
	}

	if linkedUserID != userID {
		return fmt.Errorf("Keycloak identity is already linked to another account")
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Keycloak link: %w", err)
	}

	return nil
}
