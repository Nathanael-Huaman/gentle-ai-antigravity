package design

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

//go:embed studio.html
var studioHTMLTemplate string

const (
	maxCommentBodyBytes = 64 << 10 // 64 KiB
	defaultSystemDoc    = "# Design System\n\nDocument visual tokens, typography, spacing, and component conventions for this project here.\n"
)

// Prototype summarizes a design prototype under design/<slug>/.
type Prototype struct {
	Slug         string `json:"slug"`
	Dir          string `json:"dir"`
	IndexPath    string `json:"index_path"`
	CommentsPath string `json:"comments_path"`
	CommentCount int    `json:"comment_count"`
}

// Comment is a review/feedback item attached to a design prototype.
type Comment struct {
	ID        string `json:"id"`
	Author    string `json:"author,omitempty"`
	Selector  string `json:"selector,omitempty"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

// DesignRoot returns <repo>/design.
func DesignRoot(repoDir string) string {
	return filepath.Join(repoDir, "design")
}

// SystemDocPath returns <repo>/design/system.md.
func SystemDocPath(repoDir string) string {
	return filepath.Join(DesignRoot(repoDir), "system.md")
}

// PrototypeDir returns <repo>/design/<slug>.
func PrototypeDir(repoDir, slug string) string {
	return filepath.Join(DesignRoot(repoDir), slug)
}

// CommentsPath returns <repo>/design/<slug>/comments.json.
func CommentsPath(repoDir, slug string) string {
	return filepath.Join(PrototypeDir(repoDir, slug), "comments.json")
}

// ValidSlug checks whether slug matches ^[a-z0-9][a-z0-9_-]{0,47}$.
func ValidSlug(slug string) bool {
	if len(slug) == 0 || len(slug) > 48 {
		return false
	}
	for i, c := range slug {
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !(isLower || isDigit) {
			return false
		}
		if !(isLower || isDigit || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Init scaffolds design/<slug>/index.html, comments.json, and design/system.md
// without overwriting existing files.
func Init(repoDir, slug, title string) (Prototype, error) {
	if !ValidSlug(slug) {
		return Prototype{}, fmt.Errorf("invalid design slug %q (must match ^[a-z0-9][a-z0-9_-]{0,47}$)", slug)
	}
	if strings.TrimSpace(title) == "" {
		title = slug
	}
	dir := PrototypeDir(repoDir, slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Prototype{}, fmt.Errorf("create prototype directory: %w", err)
	}
	if err := writeFileIfAbsent(SystemDocPath(repoDir), []byte(defaultSystemDoc)); err != nil {
		return Prototype{}, fmt.Errorf("create design/system.md: %w", err)
	}
	indexPath := filepath.Join(dir, "index.html")
	starterHTML := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>%s</title>
  <style>
    body { font-family: system-ui, -apple-system, sans-serif; margin: 2rem; line-height: 1.5; color: #111827; background: #f9fafb; }
    main { max-width: 720px; margin: 0 auto; background: #fff; padding: 2rem; border-radius: 12px; box-shadow: 0 1px 3px rgba(0,0,0,0.08); }
  </style>
</head>
<body>
  <main>
    <h1>%s</h1>
    <p>Design prototype <code>%s</code>. Edit <code>design/%s/index.html</code> to iterate.</p>
  </main>
</body>
</html>
`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(slug), html.EscapeString(slug))
	if err := writeFileIfAbsent(indexPath, []byte(starterHTML)); err != nil {
		return Prototype{}, fmt.Errorf("create prototype index.html: %w", err)
	}
	commentsPath := CommentsPath(repoDir, slug)
	if err := writeFileIfAbsent(commentsPath, []byte("[]\n")); err != nil {
		return Prototype{}, fmt.Errorf("create prototype comments.json: %w", err)
	}
	comments, err := ReadComments(repoDir, slug)
	if err != nil {
		return Prototype{}, err
	}
	return Prototype{
		Slug:         slug,
		Dir:          dir,
		IndexPath:    indexPath,
		CommentsPath: commentsPath,
		CommentCount: len(comments),
	}, nil
}

// List returns all valid prototype directories under design/.
func List(repoDir string) ([]Prototype, error) {
	entries, err := os.ReadDir(DesignRoot(repoDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Prototype{}, nil
		}
		return nil, fmt.Errorf("read design directory: %w", err)
	}
	out := make([]Prototype, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !ValidSlug(entry.Name()) {
			continue
		}
		slug := entry.Name()
		dir := PrototypeDir(repoDir, slug)
		indexPath := filepath.Join(dir, "index.html")
		if _, err := os.Stat(indexPath); err != nil {
			continue
		}
		comments, err := ReadComments(repoDir, slug)
		if err != nil {
			return nil, err
		}
		out = append(out, Prototype{
			Slug:         slug,
			Dir:          dir,
			IndexPath:    indexPath,
			CommentsPath: CommentsPath(repoDir, slug),
			CommentCount: len(comments),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// ReadComments loads comments.json for a prototype. Missing comments.json for an
// existing prototype returns an empty slice; corrupt JSON returns an error.
func ReadComments(repoDir, slug string) ([]Comment, error) {
	if !ValidSlug(slug) {
		return nil, fmt.Errorf("invalid design slug %q", slug)
	}
	cPath := CommentsPath(repoDir, slug)
	data, err := os.ReadFile(cPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if _, statErr := os.Stat(PrototypeDir(repoDir, slug)); statErr != nil {
				return nil, fmt.Errorf("design prototype %q not found", slug)
			}
			return []Comment{}, nil
		}
		return nil, fmt.Errorf("read comments %s: %w", cPath, err)
	}
	var comments []Comment
	if err := json.Unmarshal(data, &comments); err != nil {
		return nil, fmt.Errorf("parse comments %s: %w", cPath, err)
	}
	if comments == nil {
		comments = []Comment{}
	}
	return comments, nil
}

// AddComment appends a comment atomically to design/<slug>/comments.json.
func AddComment(repoDir, slug, author, selector, body string) (Comment, error) {
	if !ValidSlug(slug) {
		return Comment{}, fmt.Errorf("invalid design slug %q", slug)
	}
	trimmedBody := strings.TrimSpace(body)
	if trimmedBody == "" {
		return Comment{}, fmt.Errorf("comment body is required")
	}
	if _, err := os.Stat(PrototypeDir(repoDir, slug)); err != nil {
		return Comment{}, fmt.Errorf("design prototype %q not found", slug)
	}
	comments, err := ReadComments(repoDir, slug)
	if err != nil {
		return Comment{}, err
	}
	c := Comment{
		ID:        newCommentID(),
		Author:    strings.TrimSpace(author),
		Selector:  strings.TrimSpace(selector),
		Body:      trimmedBody,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	comments = append(comments, c)
	if err := writeJSONAtomic(CommentsPath(repoDir, slug), comments); err != nil {
		return Comment{}, fmt.Errorf("write comments: %w", err)
	}
	return c, nil
}

// NewHandler returns an HTTP handler serving the local gentle-design canvas.
func NewHandler(repoDir string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		items, err := List(repoDir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		encoded, err := json.Marshal(items)
		if err != nil {
			http.Error(w, "encode prototypes failed", http.StatusInternalServerError)
			return
		}
		safeJSON := strings.ReplaceAll(string(encoded), "</", `<\/`)
		page := strings.Replace(studioHTMLTemplate, "__INITIAL_PROTOTYPES__", safeJSON, 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	})

	mux.HandleFunc("/api/system", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		sysPath := SystemDocPath(repoDir)
		data, err := os.ReadFile(sysPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeJSONResponse(w, http.StatusOK, map[string]any{
					"exists":  false,
					"path":    sysPath,
					"content": "",
				})
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSONResponse(w, http.StatusOK, map[string]any{
			"exists":  true,
			"path":    sysPath,
			"content": string(data),
		})
	})

	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		items, err := List(repoDir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSONResponse(w, http.StatusOK, map[string]any{
			"fingerprint": workspaceFingerprint(repoDir),
			"prototypes":  items,
		})
	})

	mux.HandleFunc("/api/prototypes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		items, err := List(repoDir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSONResponse(w, http.StatusOK, items)
	})

	mux.HandleFunc("/api/comments/", func(w http.ResponseWriter, r *http.Request) {
		slug := strings.TrimPrefix(r.URL.Path, "/api/comments/")
		if !ValidSlug(slug) {
			http.Error(w, "invalid prototype slug", http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodGet:
			comments, err := ReadComments(repoDir, slug)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			writeJSONResponse(w, http.StatusOK, comments)
		case http.MethodPost:
			limited := io.LimitReader(r.Body, maxCommentBodyBytes+1)
			raw, err := io.ReadAll(limited)
			if err != nil {
				http.Error(w, "read body failed", http.StatusBadRequest)
				return
			}
			if len(raw) > maxCommentBodyBytes {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			var req struct {
				Author   string `json:"author"`
				Selector string `json:"selector"`
				Body     string `json:"body"`
			}
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil {
				http.Error(w, fmt.Sprintf("invalid JSON: %v", err), http.StatusBadRequest)
				return
			}
			if err := dec.Decode(&struct{}{}); err != io.EOF {
				http.Error(w, "invalid JSON: trailing data after object", http.StatusBadRequest)
				return
			}
			c, err := AddComment(repoDir, slug, req.Author, req.Selector, req.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSONResponse(w, http.StatusCreated, c)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/p/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, "/p/")
		if strings.Contains(rest, "..") || strings.Contains(rest, "\\") {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		slug, rel, hasSlash := strings.Cut(rest, "/")
		if !ValidSlug(slug) {
			http.Error(w, "invalid prototype slug", http.StatusBadRequest)
			return
		}
		if !hasSlash || rel == "" {
			rel = "index.html"
		}
		cleanedRel := strings.TrimPrefix(path.Clean("/"+rel), "/")
		protoRoot := filepath.Clean(PrototypeDir(repoDir, slug))
		target := filepath.Clean(filepath.Join(protoRoot, filepath.FromSlash(cleanedRel)))
		if target != protoRoot && !strings.HasPrefix(target, protoRoot+string(filepath.Separator)) {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		info, err := os.Stat(target)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		realRoot, err := filepath.EvalSymlinks(protoRoot)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		realTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if realTarget != realRoot && !strings.HasPrefix(realTarget, realRoot+string(filepath.Separator)) {
			http.Error(w, "invalid path", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, realTarget)
	})

	return mux
}

func writeJSONResponse(w http.ResponseWriter, status int, v any) {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		http.Error(w, "encode response failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(encoded, '\n'))
}

func writeFileIfAbsent(filePath string, content []byte) error {
	if _, err := os.Stat(filePath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filePath, content, 0o644)
}

func writeJSONAtomic(filePath string, v any) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".design-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, filePath)
}

func newCommentID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "c-" + hex.EncodeToString(b[:])
}

func workspaceFingerprint(repoDir string) string {
	root := DesignRoot(repoDir)
	h := sha256.New()
	var entries []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		entries = append(entries, fmt.Sprintf("%s:%d:%d", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	sort.Strings(entries)
	for _, e := range entries {
		_, _ = io.WriteString(h, e+"\n")
	}
	return hex.EncodeToString(h.Sum(nil))
}
