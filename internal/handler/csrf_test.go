package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireTrustedOrigin(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		wantStatus int
		wantAllow  bool
	}{
		{
			name:       "trusted origin",
			origin:     "http://cloudspace.test",
			wantStatus: http.StatusOK,
			wantAllow:  true,
		},
		{
			name:       "missing origin",
			origin:     "",
			wantStatus: http.StatusForbidden,
			wantAllow:  false,
		},
		{
			name:       "untrusted origin",
			origin:     "http://attacker.test",
			wantStatus: http.StatusForbidden,
			wantAllow:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_ORIGIN", "http://cloudspace.test")

			req := httptest.NewRequest(http.MethodPost, "/test", nil)
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()

			allowed := requireTrustedOrigin(rec, req)

			if allowed != tt.wantAllow {
				t.Errorf("allowed = %v, want %v", allowed, tt.wantAllow)
			}
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestRequireTrustedOriginRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		config string
	}{
		{name: "missing configuration", config: ""},
		{name: "invalid URL", config: "not-a-url"},
		{name: "configuration contains a path", config: "http://cloudspace.test/app"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_ORIGIN", tt.config)

			req := httptest.NewRequest(http.MethodPost, "/test", nil)
			req.Header.Set("Origin", "http://cloudspace.test")
			rec := httptest.NewRecorder()

			if requireTrustedOrigin(rec, req) {
				t.Fatal("expected invalid server configuration to be rejected")
			}
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
		})
	}
}
