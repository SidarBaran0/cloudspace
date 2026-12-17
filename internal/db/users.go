package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type User struct {
	ID           int64
	Username     string
	PasswordHash string
}

// CreateUser stores a new user with an already-hashed password.
func CreateUser(ctx context.Context, pool *pgxpool.Pool, username, passwordHash string) (int64, error) {
	if username == "" || passwordHash == "" {
		return 0, fmt.Errorf("username and password hash must not be empty")
	}

	var id int64
	err := pool.QueryRow(
		ctx,
		`INSERT INTO users (username, password_hash)
		 VALUES ($1, $2)
		 RETURNING id`,
		username,
		passwordHash,
	).Scan(&id)

	if err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}

	return id, nil
}

// GetUserByUsername retrieves a user for login verification.
func GetUserByUsername(ctx context.Context, pool *pgxpool.Pool, username string) (User, error) {
	var user User

	err := pool.QueryRow(
		ctx,
		`SELECT id, username, password_hash
		 FROM users
		 WHERE username = $1`,
		username,
	).Scan(&user.ID, &user.Username, &user.PasswordHash)

	if err != nil {
		return User{}, fmt.Errorf("get user by username: %w", err)
	}

	return user, nil
}

// GetOrCreateKeycloakUser finds or creates a local user linked to a Keycloak subject.
func GetOrCreateKeycloakUser(ctx context.Context, pool *pgxpool.Pool, subject, username string) (int64, error) {
	if subject == "" || username == "" {
		return 0, fmt.Errorf("Keycloak subject and username must not be empty")
	}

	var id int64
	err := pool.QueryRow(
		ctx,
		`INSERT INTO users (username, password_hash, keycloak_sub)
		 VALUES ($1, NULL, $2)
		 ON CONFLICT (keycloak_sub) WHERE keycloak_sub IS NOT NULL
		 DO UPDATE SET keycloak_sub = EXCLUDED.keycloak_sub
		 RETURNING id`,
		username,
		subject,
	).Scan(&id)

	if err != nil {
		return 0, fmt.Errorf("get or create Keycloak user: %w", err)
	}

	return id, nil
}

// GetUserByID retrieves a user's ID and username.
func GetUserByID(ctx context.Context, pool *pgxpool.Pool, id int64) (User, error) {
	var user User

	err := pool.QueryRow(
		ctx,
		`SELECT id, username
                 FROM users
                 WHERE id = $1`,
		id,
	).Scan(&user.ID, &user.Username)

	if err != nil {
		return User{}, fmt.Errorf("get user by ID: %w", err)
	}

	return user, nil
}
