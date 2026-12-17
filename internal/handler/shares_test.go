package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dat515/internal/db"
	"dat515/internal/testutil"
)

type memoryFileStore struct{ objects map[string][]byte }

func (s *memoryFileStore) Put(_ context.Context, key, _ string, reader interface{ Read([]byte) (int, error) }) error {
	data, err := io.ReadAll(reader)
	if err == nil {
		s.objects[key] = data
	}
	return err
}
func (s *memoryFileStore) Get(_ context.Context, key string) ([]byte, error) {
	data, ok := s.objects[key]
	if !ok {
		return nil, fmt.Errorf("object not found")
	}
	return data, nil
}
func (s *memoryFileStore) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

func TestSharingRequiresAuthentication(t *testing.T) {
	h := &FileHandler{}
	for _, route := range []struct{ method, path string }{
		{"POST", "/files/1/shares"}, {"GET", "/shared-files"}, {"DELETE", "/files/1/shares/2"},
	} {
		req := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"username":"b"}`))
		req.Header.Set("Authorization", "Bearer some-token")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: Bearer token without cookie got %d", route.method, route.path, rec.Code)
		}
	}
}

func TestFileSharingLifecycle(t *testing.T) {
	const origin = "http://cloudspace.test"
	t.Setenv("APP_ORIGIN", origin)
	pool := testutil.OpenDB(t)
	ctx := context.Background()
	ids := make([]int64, 3)
	tokens := make([]string, 3)
	for i, name := range []string{"alice", "bob", "carol"} {
		var err error
		ids[i], err = db.CreateUser(ctx, pool, name, "unused-test-hash")
		if err != nil {
			t.Fatal(err)
		}
		tokens[i], err = db.CreateSession(ctx, pool, ids[i], time.Hour)
		if err != nil {
			t.Fatal(err)
		}
	}
	store := &memoryFileStore{objects: map[string][]byte{}}
	h := &FileHandler{DB: pool, Store: store}
	mux := http.NewServeMux()
	mux.Handle("/files", h)
	mux.Handle("/files/", h)
	mux.Handle("/shared-files", h)
	mux.Handle("/shared-by-me", h)
	authHandler := &AuthHandler{DB: pool}
	mux.HandleFunc("/logout", authHandler.Logout)
	request := func(t *testing.T, method, url, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, url, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	// Exercise the existing multipart upload with a real DB and mocked Swift.
	content := []byte("shared bytes\x00\xff\n")
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "report.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/files", &upload)
	req.Header.Set("Origin", origin)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tokens[0]})
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	var file db.File
	if err := json.Unmarshal(rec.Body.Bytes(), &file); err != nil {
		t.Fatal(err)
	}
	fileURL := fmt.Sprintf("/files/%d", file.ID)
	sharesURL := fileURL + "/shares"
	private, err := db.CreateFile(ctx, pool, ids[1], "bob-private.txt", "bob/private", 1)
	if err != nil {
		t.Fatal(err)
	}
	request(t, "GET", fileURL, "", tokens[1], 404)
	request(t, "GET", "/shared-files", "", tokens[1], 200)

	t.Run("owner shares and duplicate does not duplicate access", func(t *testing.T) {
		first := request(t, "POST", sharesURL, `{"username":"bob"}`, tokens[0], 201)
		var share db.FileShare
		if err := json.Unmarshal(first.Body.Bytes(), &share); err != nil {
			t.Fatal(err)
		}
		if share.FileID != file.ID || share.SharedWithUserID != ids[1] || share.ID <= 0 {
			t.Fatalf("unexpected share: %+v", share)
		}
		second := request(t, "POST", sharesURL, `{"username":"bob"}`, tokens[0], 201)
		var duplicate db.FileShare
		if err := json.Unmarshal(second.Body.Bytes(), &duplicate); err != nil {
			t.Fatal(err)
		}
		if duplicate != share {
			t.Fatalf("duplicate changed share: %+v versus %+v", duplicate, share)
		}
	})
	t.Run("owner lists files shared with others", func(t *testing.T) {
		result := request(t, "GET", "/shared-by-me", "", tokens[0], 200)

		var shares []db.SharedByMe
		if err := json.Unmarshal(result.Body.Bytes(), &shares); err != nil {
			t.Fatal(err)
		}

		if len(shares) != 1 {
			t.Fatalf("expected 1 shared file, got %d: %s", len(shares), result.Body.String())
		}

		if shares[0].ID != file.ID ||
			shares[0].SharedWithUserID != ids[1] ||
			shares[0].SharedWithUsername != "bob" ||
			shares[0].SharedAt == "" {
			t.Fatalf("unexpected shared-by-me result: %+v", shares[0])
		}

		if strings.Contains(result.Body.String(), "storage_key") {
			t.Fatal("private storage metadata exposed")
		}

		if got := request(t, "GET", "/shared-by-me", "", tokens[1], 200).Body.String(); strings.TrimSpace(got) != "[]" {
			t.Fatalf("recipient saw owner's outgoing shares: %s", got)
		}
	})

	t.Run("recipient lists and downloads without ownership", func(t *testing.T) {
		result := request(t, "GET", "/shared-files", "", tokens[1], 200)
		var files []db.SharedFile
		if err := json.Unmarshal(result.Body.Bytes(), &files); err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 || files[0].ID != file.ID || files[0].OwnerUsername != "alice" || files[0].SharedAt == "" {
			t.Fatalf("unexpected list: %s", result.Body.String())
		}
		if strings.Contains(result.Body.String(), "storage_key") || strings.Contains(result.Body.String(), "password") {
			t.Fatal("private metadata exposed")
		}
		downloaded := request(t, "GET", fileURL, "", tokens[1], 200)
		if !bytes.Equal(downloaded.Body.Bytes(), content) {
			t.Fatal("download bytes differ")
		}
		owned := request(t, "GET", "/files", "", tokens[1], 200)
		var ownedFiles []db.File
		if err := json.Unmarshal(owned.Body.Bytes(), &ownedFiles); err != nil {
			t.Fatal(err)
		}
		if len(ownedFiles) != 1 || ownedFiles[0].ID != private.ID {
			t.Fatal("sharing changed owned list")
		}
		if _, err := db.GetFileByID(ctx, pool, ids[1], file.ID); err == nil {
			t.Fatal("recipient became owner")
		}
	})
	t.Run("private files and management remain protected", func(t *testing.T) {
		request(t, "POST", fmt.Sprintf("/files/%d/shares", private.ID), `{"username":"carol"}`, tokens[0], 404)
		request(t, "POST", sharesURL, `{"username":"carol"}`, tokens[1], 404)
		request(t, "DELETE", sharesURL+fmt.Sprintf("/%d", ids[1]), "", tokens[1], 404)
		// File deletion is not part of the existing API; keep it unsupported.
		request(t, "DELETE", fileURL, "", tokens[1], 405)
		if _, err := db.GetFileByID(ctx, pool, ids[0], file.ID); err != nil {
			t.Fatal("original file was removed")
		}
		request(t, "GET", fileURL, "", tokens[2], 404)
		if got := request(t, "GET", "/shared-files", "", tokens[2], 200).Body.String(); strings.TrimSpace(got) != "[]" {
			t.Fatalf("unrelated user saw shares: %s", got)
		}
		if got := request(t, "GET", "/shared-files", "", tokens[0], 200).Body.String(); strings.TrimSpace(got) != "[]" {
			t.Fatalf("owner saw received share: %s", got)
		}
	})
	t.Run("validation and exact routes", func(t *testing.T) {
		for _, body := range []string{`{`, `{}`, `null`, `{"username":" "}`, `{"username":1}`, `{"username":"bob"} {}`, `{"username":"bob","user_id":999}`, `{"username":"alice"}`, `{"username":"` + strings.Repeat("x", 1<<20) + `"}`} {
			request(t, "POST", sharesURL, body, tokens[0], 400)
		}
		request(t, "POST", sharesURL, `{"username":"missing"}`, tokens[0], 404)
		request(t, "POST", "/files/999999/shares", `{"username":"bob"}`, tokens[0], 404)
		request(t, "POST", "/files/no/shares", `{"username":"bob"}`, tokens[0], 400)
		request(t, "POST", "/files/0/shares", `{"username":"bob"}`, tokens[0], 400)
		request(t, "DELETE", sharesURL+"/no", "", tokens[0], 400)
		request(t, "DELETE", sharesURL+"/0", "", tokens[0], 400)
		request(t, "POST", sharesURL+"/1/extra", "{}", tokens[0], 404)
		request(t, "GET", sharesURL, "", tokens[0], 405)
		request(t, "POST", "/shared-files", "{}", tokens[0], 405)
	})
	t.Run("invalid expired and revoked sessions", func(t *testing.T) {
		expired, err := db.CreateSession(ctx, pool, ids[1], time.Nanosecond)
		if err != nil {
			t.Fatal(err)
		}
		revoked, err := db.CreateSession(ctx, pool, ids[1], time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		request(t, "POST", "/logout", "", revoked, 204)
		for _, token := range []string{"invalid", expired, revoked, ""} {
			request(t, "POST", sharesURL, `{"username":"bob"}`, token, 401)
			request(t, "GET", "/shared-files", "", token, 401)
			request(t, "DELETE", sharesURL+fmt.Sprintf("/%d", ids[1]), "", token, 401)
			request(t, "GET", fileURL, "", token, 401)
		}
	})
	t.Run("owner revokes and recipient immediately loses access", func(t *testing.T) {
		revokeURL := sharesURL + fmt.Sprintf("/%d", ids[1])
		request(t, "DELETE", revokeURL, "", tokens[0], 204)
		request(t, "DELETE", revokeURL, "", tokens[0], 204)
		request(t, "GET", fileURL, "", tokens[1], 404)
		if got := request(t, "GET", "/shared-files", "", tokens[1], 200).Body.String(); strings.TrimSpace(got) != "[]" {
			t.Fatal("revoked file still listed")
		}
		if got := request(t, "GET", fileURL, "", tokens[0], 200); !bytes.Equal(got.Body.Bytes(), content) {
			t.Fatal("revocation affected owner data")
		}
		request(t, "POST", sharesURL, `{"username":"bob"}`, tokens[0], 201)
		request(t, "GET", fileURL, "", tokens[1], 200)
	})
}
