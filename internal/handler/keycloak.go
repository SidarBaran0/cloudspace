package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"dat515/internal/db"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type KeycloakHandler struct {
	DB *pgxpool.Pool
}

type keycloakLoginResponse struct {
	ExpiresAt time.Time `json:"expires_at"`
	Username  string    `json:"username"`
}

type keycloakChallengeResponse struct {
	Challenge string    `json:"challenge"`
	ExpiresAt time.Time `json:"expires_at"`
}

type keycloakLinkRequest struct {
	Challenge string `json:"challenge"`
}

// keycloakTransport routes requests through Kubernetes while preserving
// the original Host header used by Keycloak for issuer discovery.
type keycloakTransport struct {
	base     http.RoundTripper
	internal *url.URL
}

func (t *keycloakTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())

	rewritten := *req.URL
	rewritten.Scheme = t.internal.Scheme
	rewritten.Host = t.internal.Host

	clone.URL = &rewritten
	clone.Host = req.URL.Host

	return t.base.RoundTrip(clone)
}

// verifyKeycloakToken validates a Keycloak ID token and returns its identity.
func verifyKeycloakToken(ctx context.Context, idToken string) (string, string, error) {
	issuer := strings.TrimSpace(os.Getenv("KEYCLOAK_ISSUER"))
	clientID := strings.TrimSpace(os.Getenv("KEYCLOAK_CLIENT_ID"))
	internalAddress := strings.TrimSpace(os.Getenv("KEYCLOAK_INTERNAL_URL"))

	if issuer == "" || clientID == "" || internalAddress == "" {
		return "", "", errors.New("Keycloak configuration missing")
	}

	internalURL, err := url.Parse(internalAddress)
	if err != nil || internalURL.Scheme == "" || internalURL.Host == "" {
		return "", "", errors.New("invalid internal Keycloak address")
	}

	client := &http.Client{
		Transport: &keycloakTransport{
			base:     http.DefaultTransport,
			internal: internalURL,
		},
	}
	ctx = oidc.ClientContext(ctx, client)

	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return "", "", err
	}

	verifier := provider.Verifier(&oidc.Config{
		ClientID: clientID,
	})

	token, err := verifier.Verify(ctx, idToken)
	if err != nil {
		return "", "", err
	}

	var claims struct {
		Username string `json:"preferred_username"`
	}

	if err := token.Claims(&claims); err != nil {
		return "", "", err
	}

	if token.Subject == "" || claims.Username == "" {
		return "", "", errors.New("required identity claims missing")
	}

	return token.Subject, claims.Username, nil
}

// authenticatedUser validates the existing Cloudspace session cookie.
func (h *KeycloakHandler) authenticatedUser(
	w http.ResponseWriter,
	r *http.Request,
	ctx context.Context,
) (int64, bool) {
	if h.DB == nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return 0, false
	}

	userID, err := authenticatedSessionUser(ctx, h.DB, r)
	if err != nil {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return 0, false
	}

	return userID, true
}

// Login creates a Cloudspace session from a valid Keycloak ID token.
func (h *KeycloakHandler) Login(w http.ResponseWriter, r *http.Request) {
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

	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		http.Error(w, "missing bearer token", http.StatusUnauthorized)
		return
	}

	idToken := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if idToken == "" {
		http.Error(w, "missing token", http.StatusUnauthorized)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	subject, username, err := verifyKeycloakToken(ctx, idToken)
	if err != nil {
		http.Error(w, "invalid Keycloak token or unavailable provider", http.StatusUnauthorized)
		return
	}

	userID, err := db.GetOrCreateKeycloakUser(ctx, h.DB, subject, username)
	if err != nil {
		http.Error(w, "could not map Keycloak user", http.StatusConflict)
		return
	}

	const sessionDuration = 24 * time.Hour
	expiresAt := time.Now().Add(sessionDuration)

	sessionToken, err := db.CreateSession(ctx, h.DB, userID, sessionDuration)
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}

	setSessionCookie(w, sessionToken, expiresAt)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(keycloakLoginResponse{
		ExpiresAt: expiresAt,
		Username:  username,
	})
}

// CreateLinkChallenge creates a short-lived challenge for the authenticated
// Cloudspace account.
func (h *KeycloakHandler) CreateLinkChallenge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !requireTrustedOrigin(w, r) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	userID, ok := h.authenticatedUser(w, r, ctx)
	if !ok {
		return
	}

	challenge, err := db.CreateKeycloakLinkChallenge(ctx, h.DB, userID)
	if err != nil {
		http.Error(w, "could not create link challenge", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(keycloakChallengeResponse{
		Challenge: challenge,
		ExpiresAt: time.Now().Add(5 * time.Minute),
	})
}

// Link connects a verified Keycloak identity to the authenticated
// Cloudspace account using a one-time challenge.
func (h *KeycloakHandler) Link(w http.ResponseWriter, r *http.Request) {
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

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// The one-time challenge was created for an authenticated Cloudspace
	// session. It authorizes this callback after the Keycloak redirect.
	idToken := strings.TrimSpace(r.Header.Get("X-Keycloak-ID-Token"))
	if idToken == "" {
		http.Error(w, "missing Keycloak ID token", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req keycloakLinkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	req.Challenge = strings.TrimSpace(req.Challenge)
	if req.Challenge == "" {
		http.Error(w, "challenge is required", http.StatusBadRequest)
		return
	}

	subject, _, err := verifyKeycloakToken(ctx, idToken)
	if err != nil {
		http.Error(w, "invalid Keycloak token or unavailable provider", http.StatusUnauthorized)
		return
	}

	err = db.LinkKeycloakUser(ctx, h.DB, req.Challenge, subject)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "invalid challenge or account already linked", http.StatusConflict)
			return
		}

		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			http.Error(w, "Keycloak identity is already linked to another account", http.StatusConflict)
			return
		}

		http.Error(w, "could not link Keycloak account", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
