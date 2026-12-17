package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"dat515/internal/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

type SessionHandler struct {
	DB *pgxpool.Pool
}

type sessionResponse struct {
	Username  string    `json:"username"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *SessionHandler) Get(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Cache-Control", "no-store")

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

	userID, expiresAt, err := db.GetSessionDetails(ctx, h.DB, token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	user, err := db.GetUserByID(ctx, h.DB, userID)
	if err != nil {
		http.Error(w, "could not load user", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_ = json.NewEncoder(w).Encode(sessionResponse{
		Username:  user.Username,
		ExpiresAt: expiresAt,
	})
}
