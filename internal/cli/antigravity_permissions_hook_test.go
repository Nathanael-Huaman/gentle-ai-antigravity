package cli

import (
	"bytes"
	"encoding/json"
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
