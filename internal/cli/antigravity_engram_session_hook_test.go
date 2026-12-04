package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunAntigravityEngramSessionHookRegistersGitRepo(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "projects", "demo-app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, string(out))
	}

	var gotSessionID, gotDir string
	origStarter := antigravityEngramSessionStarter
	antigravityEngramSessionStarter = func(_ context.Context, sessionID, dir string) (string, error) {
		gotSessionID = sessionID
		gotDir = dir
		return "demo-app", nil
	}
	t.Cleanup(func() { antigravityEngramSessionStarter = origStarter })

	payload := `{"conversationId":"conv-abc-123","cwd":` + strconvQuote(repo) + `,"hookEventName":"SessionStart"}`
	var out bytes.Buffer
	if err := runAntigravityEngramSessionHook(strings.NewReader(payload), &out, home); err != nil {
		t.Fatalf("runAntigravityEngramSessionHook() error = %v", err)
	}
	if gotSessionID != "conv-abc-123" {
		t.Fatalf("sessionID = %q, want conv-abc-123", gotSessionID)
	}
	wantReal, _ := filepath.EvalSymlinks(repo)
	gotReal, _ := filepath.EvalSymlinks(gotDir)
	if gotReal != wantReal {
		t.Fatalf("dir = %q (real %q), want %q", gotDir, gotReal, wantReal)
	}

	var resp struct {
		InjectSteps []struct {
			EphemeralMessage string `json:"ephemeralMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal hook output: %v\nraw=%s", err, out.String())
	}
	if len(resp.InjectSteps) != 1 ||
		!strings.Contains(resp.InjectSteps[0].EphemeralMessage, "session_id=conv-abc-123") ||
		!strings.Contains(resp.InjectSteps[0].EphemeralMessage, "project=demo-app") {
		t.Fatalf("unexpected injectSteps: %+v", resp)
	}
}

func TestRunAntigravityEngramSessionHookSkipsSafely(t *testing.T) {
	home := t.TempDir()
	nonGit := filepath.Join(home, "not-a-repo")
	if err := os.MkdirAll(nonGit, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "valid-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, string(out))
	}

	cases := []struct {
		name    string
		payload string
		starter func(context.Context, string, string) (string, error)
	}{
		{
			name:    "empty stdin",
			payload: "",
		},
		{
			name:    "invalid json",
			payload: "{bad",
		},
		{
			name:    "missing session id",
			payload: `{"cwd":` + strconvQuote(repo) + `}`,
		},
		{
			name:    "invalid session id with spaces",
			payload: `{"conversationId":"bad id!","cwd":` + strconvQuote(repo) + `}`,
		},
		{
			name:    "non-git directory",
			payload: `{"conversationId":"conv-1","cwd":` + strconvQuote(nonGit) + `}`,
		},
		{
			name:    "home directory itself",
			payload: `{"conversationId":"conv-1","cwd":` + strconvQuote(home) + `}`,
		},
		{
			name:    "engram starter error fails open with empty json",
			payload: `{"conversationId":"conv-1","cwd":` + strconvQuote(repo) + `}`,
			starter: func(context.Context, string, string) (string, error) {
				return "", errors.New("engram unavailable")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig := antigravityEngramSessionStarter
			if tc.starter != nil {
				antigravityEngramSessionStarter = tc.starter
			} else {
				antigravityEngramSessionStarter = func(context.Context, string, string) (string, error) {
					t.Errorf("starter should not have been called for %s", tc.name)
					return "", nil
				}
			}
			t.Cleanup(func() { antigravityEngramSessionStarter = orig })

			var out bytes.Buffer
			if err := runAntigravityEngramSessionHook(strings.NewReader(tc.payload), &out, home); err != nil {
				t.Fatalf("error = %v, want nil", err)
			}
			if strings.TrimSpace(out.String()) != "{}" {
				t.Fatalf("output = %q, want {}", out.String())
			}
		})
	}
}

func TestDefaultStartAntigravityEngramSessionRealBinary(t *testing.T) {
	if _, err := exec.LookPath("engram"); err != nil {
		t.Skip("engram binary not installed on PATH")
	}
	home := t.TempDir()
	engramDir := t.TempDir()
	t.Setenv("ENGRAM_DATA_DIR", engramDir)

	repo := filepath.Join(home, "virgin-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, string(out))
	}

	project, err := defaultStartAntigravityEngramSession(context.Background(), "conv-real-e2e", repo)
	if err != nil {
		t.Fatalf("defaultStartAntigravityEngramSession() error = %v", err)
	}
	if project != "virgin-repo" {
		t.Fatalf("project = %q, want virgin-repo", project)
	}
	// Verify repo working tree was NOT dirtied (no .engram/config.json created).
	if _, err := os.Stat(filepath.Join(repo, ".engram")); !os.IsNotExist(err) {
		t.Fatalf("expected repo working tree to remain clean (no .engram dir), stat err=%v", err)
	}
}
