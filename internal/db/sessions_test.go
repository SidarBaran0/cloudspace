package db

import (
	"context"
	"os"
	"testing"
	"time"

	"dat515/internal/auth"
)

func TestSessionLifecycle(t *testing.T) {
	if os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("POSTGRES_PASSWORD is not set")
	}

	ctx := context.Background()
	pool, err := NewPool(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	username := "session_test_" + time.Now().Format("20060102150405.000000000")
	passwordHash, err := auth.HashPassword("test-password")
	if err != nil {
		t.Fatal(err)
	}

	userID, err := CreateUser(ctx, pool, username, passwordHash)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)

	token, err := CreateSession(ctx, pool, userID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if token == "" {
		t.Fatal("expected a session token")
	}

	gotUserID, err := GetSessionUserID(ctx, pool, token)
	if err != nil {
		t.Fatal(err)
	}
	if gotUserID != userID {
		t.Fatalf("got user ID %d, want %d", gotUserID, userID)
	}

        if err := DeleteSession(ctx, pool, token); err != nil {
            t.Fatal(err)
        }

        _, err = GetSessionUserID(ctx, pool, token)
        if err == nil {
            t.Fatal("expected the session token to be invalid after logout")
       }   

	_, err = GetSessionUserID(ctx, pool, "invalid-token")
	if err == nil {
		t.Fatal("expected an error for an invalid token")
	}
}

func TestCreateSessionRejectsInvalidInput(t *testing.T) {
	if _, err := CreateSession(context.Background(), nil, 0, time.Minute); err == nil {
		t.Fatal("expected an error for an invalid user ID")
	}

	if _, err := CreateSession(context.Background(), nil, 1, 0); err == nil {
		t.Fatal("expected an error for a non-positive duration")
	}
}
