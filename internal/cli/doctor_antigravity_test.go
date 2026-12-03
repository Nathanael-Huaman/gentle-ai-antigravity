package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

func TestDoctorRequiredToolsIncludesAgyForAntigravity(t *testing.T) {
	tools := requiredDoctorTools([]string{string(model.AgentAntigravity)})
	if !slices.Contains(tools, "agy") {
		t.Fatalf("requiredDoctorTools(antigravity) = %v, want to contain agy", tools)
	}
}

func TestCheckAntigravityPlugins(t *testing.T) {
	home := t.TempDir()

	// Missing plugin directory -> Warn.
	res := checkAntigravityPlugins(home)
	if res.Status != CheckStatusWarn {
		t.Fatalf("missing plugin status = %v, want warn", res.Status)
	}

	// Create valid plugin.json, hooks/hooks.json, and mcp_config.json -> Pass.
	pluginDir := filepath.Join(home, ".gemini", "config", "plugins", "gentle-ai-hooks")
	if err := os.MkdirAll(filepath.Join(pluginDir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{
		"plugin.json":      `{"name":"gentle-ai-hooks"}`,
		"hooks/hooks.json": `{"hooks":{}}`,
		"mcp_config.json":  `{"mcpServers":{"gentle-ai-review":{"command":"gentle-ai","args":["mcp-server"]}}}`,
	} {
		if err := os.WriteFile(filepath.Join(pluginDir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res = checkAntigravityPlugins(home)
	if res.Status != CheckStatusPass {
		t.Fatalf("valid plugin status = %v (%s), want pass", res.Status, res.Detail)
	}

	// Corrupt mcp_config.json -> Warn.
	if err := os.WriteFile(filepath.Join(pluginDir, "mcp_config.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = checkAntigravityPlugins(home)
	if res.Status != CheckStatusWarn || !strings.Contains(res.Detail, "mcp_config.json") {
		t.Fatalf("corrupt mcp_config status = %v (%s), want warn mentioning mcp_config.json", res.Status, res.Detail)
	}
}

func TestCheckAntigravityAgents(t *testing.T) {
	home := t.TempDir()

	res := checkAntigravityAgents(home)
	if res.Status != CheckStatusWarn || !strings.Contains(res.Detail, "review-risk.md") {
		t.Fatalf("missing agents status = %v (%s), want warn naming review-risk.md", res.Status, res.Detail)
	}

	agentsDir := filepath.Join(home, ".gemini", "config", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"review-risk.md",
		"review-readability.md",
		"review-reliability.md",
		"review-resilience.md",
		"review-refuter.md",
	} {
		if err := os.WriteFile(filepath.Join(agentsDir, name), []byte("---\nname: test\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res = checkAntigravityAgents(home)
	if res.Status != CheckStatusPass {
		t.Fatalf("complete agents status = %v (%s), want pass", res.Status, res.Detail)
	}
}

func TestRunDoctorDeduplicatesAgentChecks(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, ".gentle-ai")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatalf("mkdir state dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "state.json"), []byte(`{"installed_agents":["pi","pi","antigravity","antigravity"]}`), 0o644); err != nil {
		t.Fatalf("write state.json: %v", err)
	}

	origHome := osUserHomeDirDoctor
	osUserHomeDirDoctor = func() (string, error) { return home, nil }
	t.Cleanup(func() { osUserHomeDirDoctor = origHome })

	var out bytes.Buffer
	if err := RunDoctor(context.Background(), &out); err != nil {
		t.Fatalf("RunDoctor: %v", err)
	}
	report := out.String()
	for _, id := range []string{"pi:mcp", "antigravity:plugins", "antigravity:agents"} {
		if got := strings.Count(report, id); got != 1 {
			t.Fatalf("expected %q once in doctor report, got %d:\n%s", id, got, report)
		}
	}
}
