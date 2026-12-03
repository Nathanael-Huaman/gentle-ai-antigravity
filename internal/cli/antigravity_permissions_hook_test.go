package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAntigravityPermissionsHook(t *testing.T) {
	t.Parallel()
	const fakeHome = "/Users/tester"

	tests := []struct {
		name         string
		tool         string
		args         map[string]any
		wantDecision string
	}{
		{"deny .env read", "read_file", map[string]any{"Path": "/repo/.env"}, "deny"},
		{"deny .env.local edit", "edit_file", map[string]any{"Path": "/repo/.env.local"}, "deny"},
		{"deny ssh key", "read_file", map[string]any{"Path": "~/.ssh/id_rsa"}, "deny"},
		{"deny abs ssh", "view_file", map[string]any{"AbsolutePath": "/Users/tester/.ssh/config"}, "deny"},
		{"deny aws credentials", "read_file", map[string]any{"Path": "~/.aws/credentials"}, "deny"},
		{"deny pem file", "read_file", map[string]any{"Path": "/repo/certs/server.pem"}, "deny"},
		{"deny secrets dir", "write_file", map[string]any{"Path": "/repo/secrets/token.txt"}, "deny"},
		{"allow normal file", "read_file", map[string]any{"Path": "/repo/main.go"}, "allow"},
		{"allow env config go", "edit_file", map[string]any{"Path": "/repo/env_config.go"}, "allow"},
		{"deny cat .env", "run_command", map[string]any{"CommandLine": "cat .env"}, "deny"},
		{"deny cat ssh", "run_command", map[string]any{"CommandLine": "cat ~/.ssh/id_ed25519"}, "deny"},
		{"deny rm -rf /", "run_command", map[string]any{"CommandLine": "sudo rm -rf /"}, "deny"},
		{"deny rm -rf /*", "run_command", map[string]any{"CommandLine": "rm -rf /*"}, "deny"},
		{"deny rm -rf ~", "run_command", map[string]any{"CommandLine": "rm -rf ~"}, "deny"},
		{"deny rm -rf ~/*", "run_command", map[string]any{"CommandLine": "rm -rf ~/*"}, "deny"},
		{"deny gh hosts.yml", "run_command", map[string]any{"CommandLine": "cat ~/.config/gh/hosts.yml"}, "deny"},
		{"deny ~/.credentials", "run_command", map[string]any{"CommandLine": "cat ~/.credentials/token"}, "deny"},
		{"allow go test", "run_command", map[string]any{"CommandLine": "go test ./..."}, "allow"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := antigravityPreToolUsePayload{}
			payload.ToolCall.Name = tc.tool
			payload.ToolCall.Args = tc.args
			got := evaluateAntigravityPreToolUse(payload, fakeHome)
			if got.Decision != tc.wantDecision {
				t.Fatalf("decision = %q (reason=%q), want %q", got.Decision, got.Reason, tc.wantDecision)
			}
			if tc.wantDecision == "deny" && got.Reason == "" {
				t.Fatal("deny decision missing reason")
			}
		})
	}

	t.Run("stdin/stdout JSON roundtrip", func(t *testing.T) {
		var out bytes.Buffer
		err := runAntigravityPermissionsHook(strings.NewReader(`{"toolCall":{"name":"read_file","args":{"Path":"/tmp/.env"}}}`), &out)
		if err != nil {
			t.Fatal(err)
		}
		var dec antigravityPreToolUseDecision
		if err := json.Unmarshal(out.Bytes(), &dec); err != nil {
			t.Fatal(err)
		}
		if dec.Decision != "deny" {
			t.Fatalf("decision = %q, want deny", dec.Decision)
		}
	})
}

func TestAntigravityPermissionsHookPreDeliveryGuard(t *testing.T) {
	orig := antigravityPreDeliveryChecker
	t.Cleanup(func() { antigravityPreDeliveryChecker = orig })

	var checkedCwd string
	antigravityPreDeliveryChecker = func(cwd string) string {
		checkedCwd = cwd
		return "Pre-delivery RDD guard: pending review"
	}

	payload := antigravityPreToolUsePayload{Cwd: "/tmp/repo"}
	payload.ToolCall.Name = "run_command"
	payload.ToolCall.Args = map[string]any{"CommandLine": "git push origin main"}
	got := evaluateAntigravityPreToolUse(payload, "/Users/tester")
	if got.Decision != "deny" || !strings.Contains(got.Reason, "Pre-delivery RDD guard") {
		t.Fatalf("git push decision = %+v, want deny", got)
	}
	if checkedCwd != "/tmp/repo" {
		t.Fatalf("checkedCwd = %q, want /tmp/repo", checkedCwd)
	}

	payload.ToolCall.Args = map[string]any{"CommandLine": "git -C /tmp/other push origin main"}
	got = evaluateAntigravityPreToolUse(payload, "/Users/tester")
	if got.Decision != "deny" || checkedCwd != "/tmp/other" {
		t.Fatalf("git -C push decision = %+v, checkedCwd = %q", got, checkedCwd)
	}

	payload.ToolCall.Args = map[string]any{"CommandLine": "gh pr create --title test"}
	got = evaluateAntigravityPreToolUse(payload, "/Users/tester")
	if got.Decision != "deny" {
		t.Fatalf("gh pr create decision = %+v, want deny", got)
	}

	payload.ToolCall.Args = map[string]any{"CommandLine": "git push --dry-run origin main"}
	got = evaluateAntigravityPreToolUse(payload, "/Users/tester")
	if got.Decision != "allow" {
		t.Fatalf("git push --dry-run decision = %+v, want allow", got)
	}

	t.Setenv("GENTLE_AI_SKIP_PRE_DELIVERY_GUARD", "1")
	payload.ToolCall.Args = map[string]any{"CommandLine": "git push origin main"}
	got = evaluateAntigravityPreToolUse(payload, "/Users/tester")
	if got.Decision != "allow" {
		t.Fatalf("skip env decision = %+v, want allow", got)
	}
}

func TestMatchPreDeliveryCommandEdgeCases(t *testing.T) {
	t.Setenv("GENTLE_AI_SKIP_PRE_DELIVERY_GUARD", "")

	shouldMatch := []struct {
		name    string
		cmd     string
		cwd     string
		wantCwd string
	}{
		{
			name:    "relative git -C dot resolves against payload cwd",
			cmd:     "git -C . push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "relative git -C subdir resolves against payload cwd",
			cmd:     "git -C subrepo push origin main",
			cwd:     "/tmp/workspace",
			wantCwd: "/tmp/workspace/subrepo",
		},
		{
			name:    "compound dry-run followed by real push still matches",
			cmd:     "git push --dry-run && git push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "compound echo -n followed by real push still matches",
			cmd:     "echo -n ready && git push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "gh pr create with --dry-run in quoted title still matches",
			cmd:     `gh pr create --title "fix --dry-run flag" --body "handles -n"`,
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "git -c option before push",
			cmd:     "git -c push.autoSetupRemote=true push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "git --git-dir option before push",
			cmd:     "git --git-dir=/tmp/other/.git push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/other",
		},
		{
			name:    "env assignment prefix before git push",
			cmd:     "GIT_TRACE=1 git push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "env wrapper before git push",
			cmd:     "env git push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "absolute git path push",
			cmd:     "/usr/bin/git push origin main",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
		{
			name:    "env assignment prefix before gh pr create",
			cmd:     "GH_HOST=github.com gh pr create --title t --body b",
			cwd:     "/tmp/myrepo",
			wantCwd: "/tmp/myrepo",
		},
	}

	for _, tc := range shouldMatch {
		t.Run("match/"+tc.name, func(t *testing.T) {
			gotCwd, ok := matchPreDeliveryCommand(tc.cmd, tc.cwd)
			if !ok {
				t.Fatalf("expected %q to match pre-delivery guard", tc.cmd)
			}
			if gotCwd != tc.wantCwd {
				t.Fatalf("cwd = %q, want %q", gotCwd, tc.wantCwd)
			}
		})
	}

	shouldNotMatch := []struct {
		name string
		cmd  string
	}{
		{
			name: "quoted semicolon git push in commit message",
			cmd:  `git commit -m "fix; git push now works"`,
		},
		{
			name: "quoted semicolon git push in echo",
			cmd:  `echo "foo; git push origin main"`,
		},
	}

	for _, tc := range shouldNotMatch {
		t.Run("nomatch/"+tc.name, func(t *testing.T) {
			if gotCwd, ok := matchPreDeliveryCommand(tc.cmd, "/tmp/myrepo"); ok {
				t.Fatalf("expected %q NOT to match pre-delivery guard (got cwd=%q)", tc.cmd, gotCwd)
			}
		})
	}
}

func TestDefaultCheckAntigravityPreDeliveryGuardUntrackedAndClean(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "chore: init")

	// Clean repo with RDD enabled (default) -> allow (empty denial reason).
	if reason := defaultCheckAntigravityPreDeliveryGuard(repo); reason != "" {
		t.Fatalf("clean repo denied unexpectedly: %q", reason)
	}

	// Untracked executable Go file -> assess returns unassessable with review_due=true -> must deny!
	if err := os.WriteFile(filepath.Join(repo, "auth.go"), []byte("package demo\nfunc Check() bool { return true }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reason := defaultCheckAntigravityPreDeliveryGuard(repo)
	if reason == "" || !strings.Contains(reason, "Pre-delivery RDD guard") {
		t.Fatalf("untracked Go file should be denied by pre-delivery guard, got %q", reason)
	}
}
