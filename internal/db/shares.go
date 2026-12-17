package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type FileShare struct {
	ID               int64  `json:"id"`
	FileID           int64  `json:"file_id"`
	SharedWithUserID int64  `json:"shared_with_user_id"`
	CreatedAt        string `json:"created_at"`
}

type SharedFile struct {
	File
	OwnerUsername string `json:"owner_username"`
	SharedAt      string `json:"shared_at"`
}

type SharedByMe struct {
	File
	SharedWithUserID   int64  `json:"shared_with_user_id"`
	SharedWithUsername string `json:"shared_with_username"`
	SharedAt           string `json:"shared_at"`
}

// CreateFileShare checks ownership in the INSERT itself. Repeated shares return
// the existing record without changing its creation time or duplicating access.
func CreateFileShare(ctx context.Context, pool *pgxpool.Pool, ownerID, fileID, recipientID int64) (FileShare, error) {
	if ownerID <= 0 || fileID <= 0 || recipientID <= 0 || ownerID == recipientID {
		return FileShare{}, fmt.Errorf("positive IDs and a different recipient are required")
	}
	var share FileShare
	err := pool.QueryRow(ctx, `
        INSERT INTO file_shares (file_id, shared_with_user_id)
        SELECT id, $3 FROM files WHERE id = $1 AND owner_id = $2
        ON CONFLICT (file_id, shared_with_user_id)
        DO UPDATE SET file_id = EXCLUDED.file_id
        RETURNING id, file_id, shared_with_user_id, created_at::text`,
		fileID, ownerID, recipientID,
	).Scan(&share.ID, &share.FileID, &share.SharedWithUserID, &share.CreatedAt)
	if err != nil {
		return FileShare{}, fmt.Errorf("create file share: %w", err)
	}
	return share, nil
}

// DeleteFileShare can only revoke a share of a file owned by ownerID.
// Revoking an already absent share is deliberately idempotent.
func DeleteFileShare(ctx context.Context, pool *pgxpool.Pool, ownerID, fileID, recipientID int64) error {
	if ownerID <= 0 || fileID <= 0 || recipientID <= 0 {
		return fmt.Errorf("IDs must be positive")
	}
	_, err := pool.Exec(ctx, `
        DELETE FROM file_shares s USING files f
        WHERE s.file_id = f.id AND f.id = $1 AND f.owner_id = $2
          AND s.shared_with_user_id = $3`, fileID, ownerID, recipientID)
	if err != nil {
		return fmt.Errorf("delete file share: %w", err)
	}
	return nil
}

func ListSharedFiles(ctx context.Context, pool *pgxpool.Pool, userID int64) ([]SharedFile, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("user ID must be positive")
	}
	rows, err := pool.Query(ctx, `
        SELECT f.id, f.owner_id, f.filename, f.storage_key, f.size,
               f.uploaded_at::text, u.username, s.created_at::text
        FROM file_shares s JOIN files f ON f.id = s.file_id
        JOIN users u ON u.id = f.owner_id
        WHERE s.shared_with_user_id = $1
        ORDER BY s.created_at DESC, f.id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list shared files: %w", err)
	}
	defer rows.Close()
	files := make([]SharedFile, 0)
	for rows.Next() {
		var file SharedFile
		if err := rows.Scan(&file.ID, &file.OwnerID, &file.Filename, &file.StorageKey,
			&file.Size, &file.UploadedAt, &file.OwnerUsername, &file.SharedAt); err != nil {
			return nil, fmt.Errorf("read shared file: %w", err)
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate shared files: %w", err)
	}
	return files, nil
}

// GetAccessibleFileByID grants read access only. GetFileByID remains owner-only
// for operations that manage files or shares. Check the database on each request
// so a committed revocation applies to subsequent downloads.
func GetAccessibleFileByID(ctx context.Context, pool *pgxpool.Pool, userID, fileID int64) (File, error) {
	if userID <= 0 || fileID <= 0 {
		return File{}, fmt.Errorf("IDs must be positive")
	}
	var file File
	err := pool.QueryRow(ctx, `
        SELECT f.id, f.owner_id, f.filename, f.storage_key, f.size, f.uploaded_at::text
        FROM files f
        WHERE f.id = $1 AND (f.owner_id = $2 OR EXISTS (
            SELECT 1 FROM file_shares s
            WHERE s.file_id = f.id AND s.shared_with_user_id = $2
        ))`, fileID, userID,
	).Scan(&file.ID, &file.OwnerID, &file.Filename, &file.StorageKey, &file.Size, &file.UploadedAt)
	if err != nil {
		return File{}, fmt.Errorf("get accessible file: %w", err)
	}
	return file, nil
}

// ListFilesSharedByUser returns files owned by userID that have been
// shared with other users, including each recipient's username.
func ListFilesSharedByUser(
	ctx context.Context,
	pool *pgxpool.Pool,
	userID int64,
) ([]SharedByMe, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("user ID must be positive")
	}

	rows, err := pool.Query(ctx, `
		SELECT
			f.id,
			f.owner_id,
			f.filename,
			f.storage_key,
			f.size,
			f.uploaded_at::text,
			s.shared_with_user_id,
			u.username,
			s.created_at::text
		FROM file_shares s
		JOIN files f ON f.id = s.file_id
		JOIN users u ON u.id = s.shared_with_user_id
		WHERE f.owner_id = $1
		ORDER BY s.created_at DESC, f.id DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list files shared by user: %w", err)
	}
	defer rows.Close()

	shares := make([]SharedByMe, 0)
	for rows.Next() {
		var share SharedByMe
		if err := rows.Scan(
			&share.ID,
			&share.OwnerID,
			&share.Filename,
			&share.StorageKey,
			&share.Size,
			&share.UploadedAt,
			&share.SharedWithUserID,
			&share.SharedWithUsername,
			&share.SharedAt,
		); err != nil {
			return nil, fmt.Errorf("scan shared file: %w", err)
		}
		shares = append(shares, share)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate shared files: %w", err)
	}

	return shares, nil
}
