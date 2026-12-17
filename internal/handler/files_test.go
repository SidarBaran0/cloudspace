package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFilesRequireAuthentication(t *testing.T) {
	t.Setenv("APP_ORIGIN", "http://cloudspace.test")
	fileHandler := &FileHandler{}

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{
			name:   "upload",
			method: http.MethodPost,
			path:   "/files",
		},
		{
			name:   "list",
			method: http.MethodGet,
			path:   "/files",
		},
		{
			name:   "download",
			method: http.MethodGet,
			path:   "/files/1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.method == http.MethodPost {
				request.Header.Set("Origin", "http://cloudspace.test")
			}
			response := httptest.NewRecorder()

			fileHandler.ServeHTTP(response, request)

			if response.Code != http.StatusUnauthorized {
				t.Errorf(
					"expected status %d, got %d",
					http.StatusUnauthorized,
					response.Code,
				)
			}
		})
	}
}
