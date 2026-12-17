package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"dat515/internal/auth"
	"dat515/internal/db"
)

func TestLoginRejectsInvalidRequests(t *testing.T) {
	t.Setenv("APP_ORIGIN", "http://cloudspace.test")
	handler := &AuthHandler{DB: nil}

	tests := []struct {
		name   string
		method string
		body   string
		want   int
	}{
		{"wrong method", http.MethodGet, `{}`, http.StatusMethodNotAllowed},
		{"invalid JSON", http.MethodPost, `{`, http.StatusBadRequest},
		{"missing username", http.MethodPost, `{"password":"secret"}`, http.StatusBadRequest},
		{"missing password", http.MethodPost, `{"username":"alice"}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/login", bytes.NewBufferString(tt.body))
			if tt.method == http.MethodPost {
				req.Header.Set("Origin", "http://cloudspace.test")
			}
			rec := httptest.NewRecorder()

			handler.Login(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("got status %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	t.Setenv("SESSION_COOKIE_SECURE", "true")

	rec := httptest.NewRecorder()
	expiresAt := time.Now().Add(24 * time.Hour)
	setSessionCookie(rec, "test-session-token", expiresAt)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}

	cookie := cookies[0]
	if cookie.Name != sessionCookieName {
		t.Errorf("cookie name = %q, want %q", cookie.Name, sessionCookieName)
	}
	if cookie.Value != "test-session-token" {
		t.Errorf("cookie value was not preserved")
	}
	if !cookie.HttpOnly {
		t.Error("expected HttpOnly cookie")
	}
	if !cookie.Secure {
		t.Error("expected Secure cookie")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.Path != "/" {
		t.Errorf("Path = %q, want /", cookie.Path)
	}
}

func TestLoginWithDatabase(t *testing.T) {
	const origin = "http://cloudspace.test"
	t.Setenv("APP_ORIGIN", origin)
	if os.Getenv("POSTGRES_PASSWORD") == "" {
		t.Skip("POSTGRES_PASSWORD is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := db.NewPool(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	username := "login_test_" + time.Now().Format("20060102150405.000000000")
	password := "test-password"

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}

	userID, err := db.CreateUser(ctx, pool, username, passwordHash)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)

	handler := &AuthHandler{DB: pool}

	body, _ := json.Marshal(map[string]string{
		"username": username,
		"password": password,
	})
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()

	t.Setenv("SESSION_COOKIE_SECURE", "true")
	handler.Login(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatal("login response must not expose the session token")
	}

	var response loginResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.ExpiresAt.IsZero() {
		t.Fatal("expected an expiry time")
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	if cookies[0].Name != sessionCookieName || cookies[0].Value == "" {
		t.Fatal("expected a session cookie")
	}
	if !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatal("expected HttpOnly and Secure cookie attributes")
	}

	badBody, _ := json.Marshal(map[string]string{
		"username": username,
		"password": "wrong-password",
	})
	badReq := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(badBody))
	badReq.Header.Set("Origin", origin)
	badRec := httptest.NewRecorder()

	handler.Login(badRec, badReq)

	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: got status %d, want %d", badRec.Code, http.StatusUnauthorized)
	}
}

func TestLogoutRejectsInvalidRequests(t *testing.T) {
	const origin = "http://cloudspace.test"
	t.Setenv("APP_ORIGIN", origin)
	handler := &AuthHandler{DB: nil}

	tests := []struct {
		name   string
		method string
		cookie string
		want   int
	}{
		{"wrong method", http.MethodGet, "valid-token", http.StatusMethodNotAllowed},
		{"missing cookie", http.MethodPost, "", http.StatusInternalServerError},
		{"cookie with unavailable database", http.MethodPost, "invalid-token", http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/logout", nil)
			req.Header.Set("Origin", origin)
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{
					Name:  sessionCookieName,
					Value: tt.cookie,
				})
			}
			rec := httptest.NewRecorder()

			handler.Logout(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("got status %d, want %d", rec.Code, tt.want)
			}
		})
	}
}
