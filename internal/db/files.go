package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type File struct {
	ID         int64  `json:"id"`
	OwnerID    int64  `json:"-"`
	Filename   string `json:"filename"`
	StorageKey string `json:"-"`
	Size       int64  `json:"size"`
	UploadedAt string `json:"uploaded_at"`
}

// CreateFile stores metadata for an uploaded file.
func CreateFile(
	ctx context.Context,
	pool *pgxpool.Pool,
	ownerID int64,
	filename string,
	storageKey string,
	size int64,
) (File, error) {
	if ownerID <= 0 {
		return File{}, fmt.Errorf("owner ID must be positive")
	}
	if filename == "" || storageKey == "" {
		return File{}, fmt.Errorf("filename and storage key are required")
	}
	if size < 0 {
		return File{}, fmt.Errorf("file size cannot be negative")
	}

	var file File
	err := pool.QueryRow(
		ctx,
		`INSERT INTO files (owner_id, filename, storage_key, size)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, owner_id, filename, storage_key, size, uploaded_at::text`,
		ownerID,
		filename,
		storageKey,
		size,
	).Scan(
		&file.ID,
		&file.OwnerID,
		&file.Filename,
		&file.StorageKey,
		&file.Size,
		&file.UploadedAt,
	)
	if err != nil {
		return File{}, fmt.Errorf("create file metadata: %w", err)
	}

	return file, nil
}

// ListFiles returns only files owned by the specified user.
func ListFiles(
	ctx context.Context,
	pool *pgxpool.Pool,
	ownerID int64,
) ([]File, error) {
	if ownerID <= 0 {
		return nil, fmt.Errorf("owner ID must be positive")
	}

	rows, err := pool.Query(
		ctx,
		`SELECT id, owner_id, filename, storage_key, size, uploaded_at::text
		 FROM files
		 WHERE owner_id = $1
		 ORDER BY uploaded_at DESC, id DESC`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	defer rows.Close()

	files := make([]File, 0)
	for rows.Next() {
		var file File
		if err := rows.Scan(
			&file.ID,
			&file.OwnerID,
			&file.Filename,
			&file.StorageKey,
			&file.Size,
			&file.UploadedAt,
		); err != nil {
			return nil, fmt.Errorf("read file metadata: %w", err)
		}
		files = append(files, file)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate files: %w", err)
	}

	return files, nil
}

// GetFileByID returns a file only if it belongs to the specified user.
func GetFileByID(
	ctx context.Context,
	pool *pgxpool.Pool,
	ownerID int64,
	fileID int64,
) (File, error) {
	if ownerID <= 0 || fileID <= 0 {
		return File{}, fmt.Errorf("owner ID and file ID must be positive")
	}

	var file File
	err := pool.QueryRow(
		ctx,
		`SELECT id, owner_id, filename, storage_key, size, uploaded_at::text
		 FROM files
		 WHERE id = $1 AND owner_id = $2`,
		fileID,
		ownerID,
	).Scan(
		&file.ID,
		&file.OwnerID,
		&file.Filename,
		&file.StorageKey,
		&file.Size,
		&file.UploadedAt,
	)
	if err != nil {
		return File{}, fmt.Errorf("get file metadata: %w", err)
	}

	return file, nil
}
