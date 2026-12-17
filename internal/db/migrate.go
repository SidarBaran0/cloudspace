package db

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/001_initial.sql
var initialMigration string

//go:embed migrations/002_file_shares.sql
var fileSharesMigration string

//go:embed migrations/003_keycloak.sql
var keycloakMigration string

//go:embed migrations/004_keycloak_link_challenges.sql
var keycloakLinkChallengesMigration string

func RunMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, initialMigration); err != nil {
		return fmt.Errorf("run initial migration: %w", err)
	}
	if _, err := pool.Exec(ctx, fileSharesMigration); err != nil {
		return fmt.Errorf("run file sharing migration: %w", err)
	}

	if _, err := pool.Exec(ctx, keycloakMigration); err != nil {
		return fmt.Errorf("run Keycloak migration: %w", err)
	}

	if _, err := pool.Exec(ctx, keycloakLinkChallengesMigration); err != nil {
		return fmt.Errorf("run Keycloak link challenges migration: %w", err)
	}

	return nil
}
