package handler

import (
	"net/http"
	"net/url"
	"os"
	"strings"
)

// requireTrustedOrigin rejects state-changing requests that do not originate
// from the configured Cloudspace frontend.
func requireTrustedOrigin(w http.ResponseWriter, r *http.Request) bool {
	trustedOrigin := strings.TrimSpace(os.Getenv("APP_ORIGIN"))
	requestOrigin := strings.TrimSpace(r.Header.Get("Origin"))

	parsed, err := url.Parse(trustedOrigin)
	if trustedOrigin == "" || err != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		http.Error(w, "server origin is not configured correctly", http.StatusInternalServerError)
		return false
	}

	if requestOrigin == "" || requestOrigin != trustedOrigin {
		http.Error(w, "untrusted request origin", http.StatusForbidden)
		return false
	}

	return true
}
