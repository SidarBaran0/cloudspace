package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dat515/internal/db"
	"dat515/internal/storage"
	"github.com/jackc/pgx/v5"
)

// FileStore is the existing Swift operation contract, also implemented by the
// local test store. Production still uses the same SwiftStore implementation.
type FileStore interface {
	Put(context.Context, string, string, interface{ Read([]byte) (int, error) }) error
	Get(context.Context, string) ([]byte, error)
	Delete(context.Context, string) error
}

var _ FileStore = (*storage.SwiftStore)(nil)

func isSharePath(urlPath string) bool {
	parts := strings.Split(strings.TrimPrefix(urlPath, "/"), "/")
	return len(parts) >= 3 && parts[0] == "files" && parts[2] == "shares"
}

// Shares dispatches exactly POST /files/{id}/shares and
// DELETE /files/{id}/shares/{userId}. No recipient management rights are granted.
func (h *FileHandler) Shares(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.authenticatedUser(w, r)
	if !ok {
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if (len(parts) != 3 && len(parts) != 4) || parts[0] != "files" || parts[2] != "shares" {
		http.NotFound(w, r)
		return
	}
	fileID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || fileID <= 0 {
		http.Error(w, "invalid file ID", http.StatusBadRequest)
		return
	}
	if (len(parts) == 3 && r.Method != http.MethodPost) || (len(parts) == 4 && r.Method != http.MethodDelete) {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !requireTrustedOrigin(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	// Preserve the owner-only query. A recipient cannot share or revoke access.
	if _, err := db.GetFileByID(ctx, h.DB, userID, fileID); err != nil {
		shareLookupError(w, r, err)
		return
	}
	if len(parts) == 4 {
		recipientID, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil || recipientID <= 0 {
			http.Error(w, "invalid user ID", http.StatusBadRequest)
			return
		}
		if err := db.DeleteFileShare(ctx, h.DB, userID, fileID, recipientID); err != nil {
			http.Error(w, "could not revoke share", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		Username string `json:"username"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "expected one JSON object", http.StatusBadRequest)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		http.Error(w, "username is required", http.StatusBadRequest)
		return
	}
	recipient, err := db.GetUserByUsername(ctx, h.DB, req.Username)
	if err != nil {
		shareLookupError(w, r, err)
		return
	}
	if recipient.ID == userID {
		http.Error(w, "cannot share a file with yourself", http.StatusBadRequest)
		return
	}
	share, err := db.CreateFileShare(ctx, h.DB, userID, fileID, recipient.ID)
	if err != nil {
		shareLookupError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(share)
}

func (h *FileHandler) ListShared(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, ok := h.authenticatedUser(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	files, err := db.ListSharedFiles(ctx, h.DB, userID)
	if err != nil {
		http.Error(w, "could not list shared files", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(files)
}

func shareLookupError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	http.Error(w, "could not find file or recipient", http.StatusInternalServerError)
}

// ListSharedByMe returns files the authenticated user has shared with others.
func (h *FileHandler) ListSharedByMe(
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, ok := h.authenticatedUser(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	shares, err := db.ListFilesSharedByUser(ctx, h.DB, userID)
	if err != nil {
		http.Error(w, "could not list files shared by you", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(shares)
}
