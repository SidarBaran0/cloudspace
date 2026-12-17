package db_test

import (
	"context"
	"testing"
	"time"

	"dat515/internal/db"
	"dat515/internal/testutil"
)

func TestKeycloakLinkLifecycle(t *testing.T) {
	pool := testutil.OpenDB(t)
	ctx := context.Background()

	userID, err := db.CreateUser(ctx, pool, "existing-user", "password-hash")
	if err != nil {
		t.Fatal(err)
	}

	challenge, err := db.CreateKeycloakLinkChallenge(ctx, pool, userID)
	if err != nil {
		t.Fatal(err)
	}
	if challenge == "" {
		t.Fatal("expected a non-empty challenge")
	}

	if err := db.LinkKeycloakUser(ctx, pool, challenge, "keycloak-sub-1"); err != nil {
		t.Fatal(err)
	}

	var subject string
	if err := pool.QueryRow(
		ctx,
		"SELECT keycloak_sub FROM users WHERE id = $1",
		userID,
	).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if subject != "keycloak-sub-1" {
		t.Fatalf("got subject %q, want keycloak-sub-1", subject)
	}

	// A challenge must not be reusable.
	if err := db.LinkKeycloakUser(ctx, pool, challenge, "keycloak-sub-1"); err == nil {
		t.Fatal("expected reused challenge to be rejected")
	}
}

func TestKeycloakLinkRejectsExpiredChallenge(t *testing.T) {
	pool := testutil.OpenDB(t)
	ctx := context.Background()

	userID, err := db.CreateUser(ctx, pool, "expired-user", "password-hash")
	if err != nil {
		t.Fatal(err)
	}

	challenge, err := db.CreateKeycloakLinkChallenge(ctx, pool, userID)
	if err != nil {
		t.Fatal(err)
	}

	// Expire the challenge directly in the isolated test schema.
	if _, err := pool.Exec(
		ctx,
		"UPDATE keycloak_link_challenges SET expires_at = $1",
		time.Now().Add(-time.Minute),
	); err != nil {
		t.Fatal(err)
	}

	if err := db.LinkKeycloakUser(ctx, pool, challenge, "expired-sub"); err == nil {
		t.Fatal("expected expired challenge to be rejected")
	}
}

func TestKeycloakLinkRejectsIdentityAlreadyLinkedElsewhere(t *testing.T) {
	pool := testutil.OpenDB(t)
	ctx := context.Background()

	firstUser, err := db.CreateUser(ctx, pool, "first-user", "password-hash")
	if err != nil {
		t.Fatal(err)
	}
	secondUser, err := db.CreateUser(ctx, pool, "second-user", "password-hash")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Exec(
		ctx,
		"UPDATE users SET keycloak_sub = $1 WHERE id = $2",
		"existing-sub",
		firstUser,
	); err != nil {
		t.Fatal(err)
	}

	challenge, err := db.CreateKeycloakLinkChallenge(ctx, pool, secondUser)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.LinkKeycloakUser(ctx, pool, challenge, "existing-sub"); err == nil {
		t.Fatal("expected an identity linked to another account to be rejected")
	}

	// The transaction must roll back, preserving the challenge after failure.
	if err := db.LinkKeycloakUser(ctx, pool, challenge, "new-sub"); err != nil {
		t.Fatalf("challenge should remain usable after rollback: %v", err)
	}

	var subject string
	if err := pool.QueryRow(
		ctx,
		"SELECT keycloak_sub FROM users WHERE id = $1",
		secondUser,
	).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if subject != "new-sub" {
		t.Fatalf("got subject %q, want new-sub", subject)
	}
}

func TestKeycloakLinkRejectsInvalidInput(t *testing.T) {
	if _, err := db.CreateKeycloakLinkChallenge(context.Background(), nil, 0); err == nil {
		t.Fatal("expected invalid user ID to be rejected")
	}

	if err := db.LinkKeycloakUser(context.Background(), nil, "", "subject"); err == nil {
		t.Fatal("expected empty challenge to be rejected")
	}
}
