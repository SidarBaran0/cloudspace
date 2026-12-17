package db

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"dat515/internal/auth"
)

func TestCreateUserAndGetUserByUsername(t *testing.T) {
	if os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("POSTGRES_PASSWORD is not set; skipping database integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := NewPool(ctx)
	if err != nil {
		t.Fatalf("connect to database: %v", err)
	}
	defer pool.Close()

	username := fmt.Sprintf("test-user-%d", time.Now().UnixNano())
	passwordHash, err := auth.HashPassword("test-password")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	id, err := CreateUser(ctx, pool, username, passwordHash)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	defer func() {
		_, err := pool.Exec(context.Background(),
			"DELETE FROM users WHERE id = $1", id)
		if err != nil {
			t.Errorf("clean up test user: %v", err)
		}
	}()

	user, err := GetUserByUsername(ctx, pool, username)
	if err != nil {
		t.Fatalf("get user: %v", err)
	}

	if user.ID != id {
		t.Errorf("expected user ID %d, got %d", id, user.ID)
	}
	if user.Username != username {
		t.Errorf("expected username %q, got %q", username, user.Username)
	}
	if user.PasswordHash != passwordHash {
		t.Error("stored password hash does not match")
	}
	if user.PasswordHash == "test-password" {
		t.Error("password was stored in plaintext")
	}
}
