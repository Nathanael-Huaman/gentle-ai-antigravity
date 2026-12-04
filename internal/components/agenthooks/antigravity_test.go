package agenthooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/agents"
	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

func TestInstallAntigravityHooksIsIdempotentAndRemovable(t *testing.T) {
	adapter, err := agents.NewAdapter(model.AgentAntigravity)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()

	first, err := InstallAntigravityHooks(home, adapter)
	if err != nil || !first.Changed {
		t.Fatalf("first install = %+v, %v", first, err)
	}
	hooksPath := filepath.Join(AntigravityHooksPluginDir(home), "hooks.json")
	raw, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"gentle-ai-skill-registry", "gentle-ai-engram-session", "gentle-ai-review-hooks", "gentle-ai-permissions"} {
		if _, ok := parsed[key]; !ok {
			t.Errorf("hooks.json missing group %q", key)
		}
	}
	for _, cmd := range []string{
		"gentle-ai skill-registry refresh",
		"gentle-ai hook antigravity-engram-session",
		"gentle-ai review stop-hook --agent antigravity",
		"gentle-ai hook antigravity-permissions",
	} {
		if !strings.Contains(string(raw), cmd) {
			t.Errorf("hooks.json missing command %q", cmd)
		}
	}

	mcpPath := filepath.Join(AntigravityHooksPluginDir(home), "mcp_config.json")
	mcpRaw, err := os.ReadFile(mcpPath)
	if err != nil {
		t.Fatalf("read mcp_config.json: %v", err)
	}
	if !strings.Contains(string(mcpRaw), `"gentle-ai-review"`) || !strings.Contains(string(mcpRaw), `"mcp-server"`) {
		t.Errorf("mcp_config.json missing gentle-ai-review server: %s", string(mcpRaw))
	}

	second, err := InstallAntigravityHooks(home, adapter)
	if err != nil || second.Changed {
		t.Fatalf("second install = %+v, %v (want Changed=false)", second, err)
	}

	for _, path := range AntigravityHooksPluginAssetPaths(home) {
		removed, err := RemoveManagedAntigravityHooksPluginAsset(path)
		if err != nil || !removed {
			t.Fatalf("RemoveManagedAntigravityHooksPluginAsset(%q) = %v, %v", path, removed, err)
		}
	}
	if _, err := os.Stat(AntigravityHooksPluginDir(home)); !os.IsNotExist(err) {
		t.Fatalf("expected plugin dir to be removed when empty, got err=%v", err)
	}
}

func TestRemoveManagedAntigravityHooksPreservesUserEdits(t *testing.T) {
	adapter, err := agents.NewAdapter(model.AgentAntigravity)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if _, err := InstallAntigravityHooks(home, adapter); err != nil {
		t.Fatal(err)
	}
	hooksPath := filepath.Join(AntigravityHooksPluginDir(home), "hooks.json")
	if err := os.WriteFile(hooksPath, []byte(`{"custom":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveManagedAntigravityHooksPluginAsset(hooksPath)
	if err != nil || removed {
		t.Fatalf("expected user-edited hooks.json to be preserved, got removed=%v err=%v", removed, err)
	}
}
