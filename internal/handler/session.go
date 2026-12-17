package handler

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"dat515/internal/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	sessionCookieName = "cloudspace_session"
)

// sessionCookieSecure defaults to true. Set SESSION_COOKIE_SECURE=false
// only for local HTTP development.
func sessionCookieSecure() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("SESSION_COOKIE_SECURE")), "false")
}

// setSessionCookie sends the opaque session token only in an HttpOnly cookie.
func setSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   sessionCookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}

// clearSessionCookie expires the browser's session cookie.
func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   sessionCookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}

// sessionTokenFromRequest reads the Cloud Storage session cookie.
func sessionTokenFromRequest(r *http.Request) (string, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(cookie.Value) == "" {
		return "", http.ErrNoCookie
	}
	return cookie.Value, nil
}

// authenticatedSessionUser resolves the cookie to a valid database session.
func authenticatedSessionUser(
	ctx context.Context,
	pool *pgxpool.Pool,
	r *http.Request,
) (int64, error) {
	token, err := sessionTokenFromRequest(r)
	if err != nil {
		return 0, err
	}

	if pool == nil {
		return 0, errors.New("database unavailable")
	}

	return db.GetSessionUserID(ctx, pool, token)
}
