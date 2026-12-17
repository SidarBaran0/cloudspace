package db_test

import (
	"context"
	"errors"
	"testing"

	"dat515/internal/db"
	"dat515/internal/testutil"
	"github.com/jackc/pgx/v5"
)

func TestFileSharingDatabase(t *testing.T) {
	pool := testutil.OpenDB(t)
	ctx := context.Background()
	owner, err := db.CreateUser(ctx, pool, "owner", "unchanged-hash")
	if err != nil {
		t.Fatal(err)
	}
	recipient, err := db.CreateUser(ctx, pool, "recipient", "unchanged-hash")
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := db.CreateUser(ctx, pool, "stranger", "unchanged-hash")
	if err != nil {
		t.Fatal(err)
	}
	file, err := db.CreateFile(ctx, pool, owner, "original", "original-key", 12)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := db.CreateFileShare(ctx, pool, stranger, file.ID, recipient); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("non-owner share: %v", err)
	}
	// Concurrent duplicate requests must resolve to one database record.
	results := make(chan error, 8)
	for i := 0; i < cap(results); i++ {
		go func() { _, err := db.CreateFileShare(ctx, pool, owner, file.ID, recipient); results <- err }()
	}
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM file_shares").Scan(&count); err != nil || count != 1 {
		t.Fatalf("share count %d: %v", count, err)
	}
	if err := db.DeleteFileShare(ctx, pool, stranger, file.ID, recipient); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetAccessibleFileByID(ctx, pool, recipient, file.ID); err != nil {
		t.Fatalf("non-owner revoked share: %v", err)
	}
	if _, err := db.GetFileByID(ctx, pool, recipient, file.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("owner query grants recipient ownership: %v", err)
	}
	if _, err := db.GetAccessibleFileByID(ctx, pool, stranger, file.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("stranger has access: %v", err)
	}

	// Re-running migrations must preserve users, files and active shares.
	if err := db.RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	user, err := db.GetUserByUsername(ctx, pool, "owner")
	if err != nil || user.PasswordHash != "unchanged-hash" {
		t.Fatalf("migration changed user: %v", err)
	}
	original, err := db.GetFileByID(ctx, pool, owner, file.ID)
	if err != nil || original != file {
		t.Fatalf("migration changed original file: %v", err)
	}
	shared, err := db.ListSharedFiles(ctx, pool, recipient)
	if err != nil || len(shared) != 1 {
		t.Fatalf("migration changed shares: %v", err)
	}

	// Foreign keys reject missing files/users, including direct SQL writes.
	if _, err := pool.Exec(ctx, "INSERT INTO file_shares (file_id, shared_with_user_id) VALUES ($1, $2)", file.ID, 999999); err == nil {
		t.Fatal("missing recipient accepted")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO file_shares (file_id, shared_with_user_id) VALUES ($1, $2)", 999999, recipient); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err := pool.Exec(ctx, "INSERT INTO file_shares (file_id, shared_with_user_id) VALUES ($1, $2)", file.ID, recipient); err == nil {
		t.Fatal("duplicate SQL share accepted")
	}

	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", recipient); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM file_shares").Scan(&count); err != nil || count != 0 {
		t.Fatalf("recipient cascade failed: %v", err)
	}
	if _, err := db.GetFileByID(ctx, pool, owner, file.ID); err != nil {
		t.Fatal("recipient deletion removed original file")
	}
	if _, err := db.CreateFileShare(ctx, pool, owner, file.ID, stranger); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM files WHERE id = $1", file.ID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM file_shares").Scan(&count); err != nil || count != 0 {
		t.Fatalf("file cascade failed: %v", err)
	}
}

func TestFileSharingRejectsInvalidIDs(t *testing.T) {
	ctx := context.Background()
	for _, ids := range [][3]int64{{0, 1, 2}, {1, 0, 2}, {1, 2, 0}, {1, 2, 1}, {-1, 2, 3}} {
		if _, err := db.CreateFileShare(ctx, nil, ids[0], ids[1], ids[2]); err == nil {
			t.Fatal("invalid share IDs accepted")
		}
	}
	for _, ids := range [][3]int64{{0, 1, 2}, {1, 0, 2}, {1, 2, 0}, {-1, 2, 3}} {
		if err := db.DeleteFileShare(ctx, nil, ids[0], ids[1], ids[2]); err == nil {
			t.Fatal("invalid revoke IDs accepted")
		}
	}
	if _, err := db.ListSharedFiles(ctx, nil, 0); err == nil {
		t.Fatal("invalid list ID accepted")
	}
	if _, err := db.GetAccessibleFileByID(ctx, nil, 0, 1); err == nil {
		t.Fatal("invalid reader ID accepted")
	}
	if _, err := db.GetAccessibleFileByID(ctx, nil, 1, 0); err == nil {
		t.Fatal("invalid file ID accepted")
	}
}
