package design

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitListAndComments(t *testing.T) {
	repo := t.TempDir()

	// Empty repo lists 0 prototypes.
	items, err := List(repo)
	if err != nil {
		t.Fatalf("List(empty) error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("List(empty) len = %d, want 0", len(items))
	}

	// Init creates system.md, index.html, comments.json.
	proto, err := Init(repo, "landing-page", "Landing Page")
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if proto.Slug != "landing-page" {
		t.Fatalf("Slug = %q, want landing-page", proto.Slug)
	}
	if _, err := os.Stat(SystemDocPath(repo)); err != nil {
		t.Fatalf("missing design/system.md: %v", err)
	}
	indexPath := filepath.Join(PrototypeDir(repo, "landing-page"), "index.html")
	if err := os.WriteFile(indexPath, []byte("<h1>Custom</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Re-running Init must not clobber existing index.html.
	if _, err := Init(repo, "landing-page", "Overwrite Attempt"); err != nil {
		t.Fatalf("second Init() error = %v", err)
	}
	raw, err := os.ReadFile(indexPath)
	if err != nil || string(raw) != "<h1>Custom</h1>" {
		t.Fatalf("Init clobbered existing index.html: %q, err=%v", string(raw), err)
	}

	// AddComment + ReadComments.
	c, err := AddComment(repo, "landing-page", "alice", ".hero", "Increase headline contrast")
	if err != nil {
		t.Fatalf("AddComment() error = %v", err)
	}
	if c.ID == "" || c.Body != "Increase headline contrast" {
		t.Fatalf("unexpected comment: %+v", c)
	}
	comments, err := ReadComments(repo, "landing-page")
	if err != nil || len(comments) != 1 || comments[0].Selector != ".hero" {
		t.Fatalf("ReadComments() = %+v, err=%v", comments, err)
	}

	items, err = List(repo)
	if err != nil || len(items) != 1 || items[0].CommentCount != 1 {
		t.Fatalf("List() = %+v, err=%v", items, err)
	}
}

func TestValidationAndCorruptComments(t *testing.T) {
	repo := t.TempDir()
	for _, badSlug := range []string{"", "../escape", "BadCase", "has space", "-dash"} {
		if _, err := Init(repo, badSlug, "Title"); err == nil {
			t.Fatalf("Init(%q) = nil, want validation error", badSlug)
		}
	}
	if _, err := Init(repo, "demo", "Demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComment(repo, "demo", "alice", "", "   "); err == nil {
		t.Fatal("AddComment(empty body) = nil, want error")
	}

	// Corrupt comments.json fails closed and stays byte-identical.
	cPath := CommentsPath(repo, "demo")
	if err := os.WriteFile(cPath, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComment(repo, "demo", "alice", "", "hello"); err == nil {
		t.Fatal("AddComment on corrupt comments.json = nil, want error")
	}
	raw, _ := os.ReadFile(cPath)
	if string(raw) != "{corrupt" {
		t.Fatalf("corrupt comments.json was modified: %q", string(raw))
	}
}

func TestHandlerEndpointsAndPathTraversal(t *testing.T) {
	repo := t.TempDir()
	if _, err := Init(repo, "checkout", "Checkout Flow"); err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(repo)

	// GET /
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "checkout") {
		t.Fatalf("GET / status=%d body=%q", rec.Code, rec.Body.String())
	}

	// GET /api/prototypes
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/prototypes", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"checkout"`) {
		t.Fatalf("GET /api/prototypes status=%d body=%q", rec.Code, rec.Body.String())
	}

	// GET /p/checkout/
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/p/checkout/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Checkout Flow") {
		t.Fatalf("GET /p/checkout/ status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Path traversal blocked.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/p/checkout/../../system.md", nil))
	if rec.Code == http.StatusOK {
		t.Fatalf("path traversal returned 200 OK: %q", rec.Body.String())
	}

	// POST /api/comments/checkout rejects unknown field.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/comments/checkout", bytes.NewBufferString(`{"body":"ok","unknown":1}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field POST status=%d, want 400", rec.Code)
	}

	// POST /api/comments/checkout valid -> 201 -> GET returns it.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/comments/checkout", bytes.NewBufferString(`{"author":"bob","selector":"#pay","body":"Align CTA"}`)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid POST status=%d body=%q, want 201", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/comments/checkout", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET comments status=%d", rec.Code)
	}
	var got []Comment
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].Body != "Align CTA" {
		t.Fatalf("GET comments decoded=%+v err=%v", got, err)
	}
}

func TestNewHandlerRejectsSymlinkEscape(t *testing.T) {
	repo := t.TempDir()
	if _, err := Init(repo, "demo", "Demo"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	secretPath := filepath.Join(repo, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("TOP-SECRET"), 0o644); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	if err := os.Symlink(secretPath, filepath.Join(PrototypeDir(repo, "demo"), "leak.txt")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}
	if err := os.Symlink(repo, filepath.Join(PrototypeDir(repo, "demo"), "linkdir")); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}

	h := NewHandler(repo)
	for _, urlPath := range []string{"/p/demo/leak.txt", "/p/demo/linkdir/secret.txt"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, urlPath, nil))
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "TOP-SECRET") {
			t.Fatalf("GET %s escaped prototype directory via symlink: status=%d body=%q", urlPath, rec.Code, rec.Body.String())
		}
	}
}

func TestNewHandlerRejectsTrailingJSONTokensOnCommentPost(t *testing.T) {
	repo := t.TempDir()
	if _, err := Init(repo, "demo", "Demo"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	h := NewHandler(repo)
	for _, payload := range []string{
		`{"body":"ok"}{"extra":1}`,
		`{"body":"ok"} trailing-garbage`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/comments/demo", strings.NewReader(payload)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("POST /api/comments/demo %q returned %d, want 400", payload, rec.Code)
		}
	}
}
