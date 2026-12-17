package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"dat515/internal/db"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const maxUploadSize = 10 << 20 // 10 MiB

type FileHandler struct {
	DB    *pgxpool.Pool
	Store FileStore
}

func (h *FileHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/shared-files":
		h.ListShared(w, r)
	case r.URL.Path == "/shared-by-me":
		h.ListSharedByMe(w, r)
	case isSharePath(r.URL.Path):
		h.Shares(w, r)
	case r.URL.Path == "/files" && r.Method == http.MethodPost:
		h.Upload(w, r)
	case r.URL.Path == "/files" && r.Method == http.MethodGet:
		h.List(w, r)
	case strings.HasPrefix(r.URL.Path, "/files/") &&
		r.Method == http.MethodGet:
		h.Download(w, r)
	case r.URL.Path == "/files" || strings.HasPrefix(r.URL.Path, "/files/"):
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	default:
		http.NotFound(w, r)
	}
}

func (h *FileHandler) authenticatedUser(
	w http.ResponseWriter,
	r *http.Request,
) (int64, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	userID, err := authenticatedSessionUser(ctx, h.DB, r)
	if err != nil {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return 0, false
	}

	return userID, true
}

func (h *FileHandler) Upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !requireTrustedOrigin(w, r) {
		return
	}

	userID, ok := h.authenticatedUser(w, r)
	if !ok {
		return
	}
	if h.Store == nil {
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		http.Error(w, "invalid upload or file exceeds 10 MiB", http.StatusBadRequest)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "multipart field 'file' is required", http.StatusBadRequest)
		return
	}
	defer file.Close()

	filename := path.Base(strings.TrimSpace(header.Filename))
	if filename == "" || filename == "." || filename == "/" {
		http.Error(w, "invalid filename", http.StatusBadRequest)
		return
	}

	content, err := io.ReadAll(io.LimitReader(file, maxUploadSize+1))
	if err != nil {
		http.Error(w, "could not read uploaded file", http.StatusBadRequest)
		return
	}
	if len(content) > maxUploadSize {
		http.Error(w, "file exceeds 10 MiB", http.StatusRequestEntityTooLarge)
		return
	}

	randomID := make([]byte, 16)
	if _, err := rand.Read(randomID); err != nil {
		http.Error(w, "could not create storage key", http.StatusInternalServerError)
		return
	}
	storageKey := fmt.Sprintf("%d/%s", userID, hex.EncodeToString(randomID))

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(content)
	}

	if err := h.Store.Put(ctx, storageKey, contentType, strings.NewReader(string(content))); err != nil {
		http.Error(w, "could not store file", http.StatusBadGateway)
		return
	}

	metadata, err := db.CreateFile(
		ctx, h.DB, userID, filename, storageKey, int64(len(content)),
	)
	if err != nil {
		log.Printf("could not save file metadata: %v", err)
		// Best effort cleanup if metadata insertion fails.
		_ = h.Store.Delete(ctx, storageKey)
		http.Error(w, "could not save file metadata", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(metadata)
}

func (h *FileHandler) List(w http.ResponseWriter, r *http.Request) {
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

	files, err := db.ListFiles(ctx, h.DB, userID)
	if err != nil {
		http.Error(w, "could not list files", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(files)
}

func (h *FileHandler) Download(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	userID, ok := h.authenticatedUser(w, r)
	if !ok {
		return
	}
	if h.Store == nil {
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
		return
	}

	rawID := strings.TrimPrefix(r.URL.Path, "/files/")
	fileID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || fileID <= 0 || strings.Contains(rawID, "/") {
		http.Error(w, "invalid file ID", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	metadata, err := db.GetAccessibleFileByID(ctx, h.DB, userID, fileID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not find file", http.StatusInternalServerError)
		return
	}

	content, err := h.Store.Get(ctx, metadata.StorageKey)
	if err != nil {
		http.Error(w, "could not retrieve file", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", metadata.Filename))
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}
