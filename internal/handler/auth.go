package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"dat515/internal/auth"
	"dat515/internal/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AuthHandler struct {
	DB *pgxpool.Pool
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !requireTrustedOrigin(w, r) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		http.Error(w, "username and password are required", http.StatusBadRequest)
		return
	}

	if h.DB == nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	user, err := db.GetUserByUsername(ctx, h.DB, req.Username)
	if err != nil {
		http.Error(w, "invalid username or password", http.StatusUnauthorized)
		return
	}

	valid, err := auth.VerifyPassword(req.Password, user.PasswordHash)
	if err != nil || !valid {
		http.Error(w, "invalid username or password", http.StatusUnauthorized)
		return
	}

	const sessionDuration = 24 * time.Hour
	expiresAt := time.Now().Add(sessionDuration)

	token, err := db.CreateSession(ctx, h.DB, user.ID, sessionDuration)
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}

	setSessionCookie(w, token, expiresAt)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(loginResponse{
		ExpiresAt: expiresAt,
	})
}

// Logout invalidates the session associated with the session cookie.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !requireTrustedOrigin(w, r) {
		return
	}

	if h.DB == nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}

	token, err := sessionTokenFromRequest(r)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	if err := db.DeleteSession(ctx, h.DB, token); err != nil {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return
	}

	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}
