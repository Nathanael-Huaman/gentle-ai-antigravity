package agenthooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/gentleman-programming/gentle-ai/v5/internal/agents"
	"github.com/gentleman-programming/gentle-ai/v5/internal/components/filemerge"
	"github.com/gentleman-programming/gentle-ai/v5/internal/filecoord"
	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

const antigravityHooksPluginJSON = `{
  "name": "gentle-ai-hooks",
  "version": "1.0.0",
  "author": "Gentleman Programming",
  "repository": "https://github.com/Gentleman-Programming/gentle-ai"
}
`

const antigravityHooksMCPConfigJSON = `{
  "mcpServers": {
    "gentle-ai-review": {
      "command": "gentle-ai",
      "args": ["mcp-server"]
    }
  }
}
`

// AntigravityHooksPluginDir returns the managed hooks plugin directory under
// Antigravity's shared customization root (~/.gemini/config/plugins/gentle-ai-hooks).
// It is deliberately separate from gentle-ai-engram, whose assets are byte-verified.
func AntigravityHooksPluginDir(homeDir string) string {
	return filepath.Join(homeDir, ".gemini", "config", "plugins", "gentle-ai-hooks")
}

// AntigravityHooksPluginAssetPaths lists the files managed by InstallAntigravityHooks.
func AntigravityHooksPluginAssetPaths(homeDir string) []string {
	dir := AntigravityHooksPluginDir(homeDir)
	return []string{
		filepath.Join(dir, "plugin.json"),
		filepath.Join(dir, "hooks.json"),
		filepath.Join(dir, "mcp_config.json"),
	}
}

func antigravitySkillRegistryHookCommand(platform string) string {
	if platform == "windows" {
		return `powershell -NoProfile -Command 'gentle-ai skill-registry refresh --quiet --no-gitignore --cwd "$PWD" 2>$null; Write-Output "{}"'`
	}
	return `sh -c 'gentle-ai skill-registry refresh --quiet --no-gitignore --cwd "$PWD" >/dev/null 2>&1 || true; printf "{}\n"'`
}

func antigravityHooksJSON(platform string, agent model.AgentID) ([]byte, error) {
	stopHookCmd := fmt.Sprintf("gentle-ai review stop-hook --agent %s", agent)
	payload := map[string]any{
		"gentle-ai-skill-registry": map[string]any{
			"SessionStart": []map[string]any{
				{
					"type":    "command",
					"command": antigravitySkillRegistryHookCommand(platform),
					"timeout": 15,
				},
			},
		},
		"gentle-ai-engram-session": map[string]any{
			"SessionStart": []map[string]any{
				{
					"type":    "command",
					"command": "gentle-ai hook antigravity-engram-session",
					"timeout": 15,
				},
			},
		},
		"gentle-ai-review-hooks": map[string]any{
			"SessionStart": []map[string]any{
				{
					"type":    "command",
					"command": stopHookCmd,
					"timeout": 30,
				},
			},
			"Stop": []map[string]any{
				{
					"type":    "command",
					"command": stopHookCmd,
					"timeout": 60,
				},
			},
		},
		"gentle-ai-permissions": map[string]any{
			"PreToolUse": []map[string]any{
				{
					"matcher": "run_command|read_file|edit_file|write_file|view_file|view_file_outline|view_code_item|write_to_file|replace_file_content|multi_replace_file_content|grep_search|find_by_name|list_dir",
					"hooks": []map[string]any{
						{
							"type":    "command",
							"command": "gentle-ai hook antigravity-permissions",
							"timeout": 10,
						},
					},
				},
			},
		},
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}

// InstallAntigravityHooks installs Antigravity's managed skill-registry,
// review stop-hook, and sensitive-path PreToolUse hooks into gentle-ai-hooks/.
func InstallAntigravityHooks(homeDir string, adapter agents.Adapter) (Result, error) {
	return installAntigravityHooks(homeDir, adapter, runtime.GOOS)
}

func installAntigravityHooks(homeDir string, adapter agents.Adapter, platform string) (Result, error) {
	if adapter.Agent() != model.AgentAntigravity {
		return Result{}, nil
	}
	pluginDir := AntigravityHooksPluginDir(homeDir)
	lease, err := acquireAntigravityHooksLock(homeDir, pluginDir)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		_ = lease.Release()
	}()

	hooksBytes, err := antigravityHooksJSON(platform, adapter.Agent())
	if err != nil {
		return Result{}, fmt.Errorf("encode Antigravity hooks.json: %w", err)
	}
	assets := []struct {
		path    string
		content []byte
	}{
		{filepath.Join(pluginDir, "plugin.json"), []byte(antigravityHooksPluginJSON)},
		{filepath.Join(pluginDir, "hooks.json"), hooksBytes},
		{filepath.Join(pluginDir, "mcp_config.json"), []byte(antigravityHooksMCPConfigJSON)},
	}
	changed := false
	files := make([]string, 0, len(assets))
	for _, asset := range assets {
		info, statErr := os.Lstat(asset.path)
		if statErr != nil && !os.IsNotExist(statErr) {
			return Result{}, fmt.Errorf("inspect Antigravity hooks asset %q: %w", asset.path, statErr)
		}
		if statErr == nil && !info.Mode().IsRegular() {
			return Result{}, fmt.Errorf("Antigravity hooks asset %q is not a regular file", asset.path)
		}
		wr, writeErr := filemerge.WriteFileAtomic(asset.path, asset.content, 0o644)
		if writeErr != nil {
			return Result{}, writeErr
		}
		if wr.Changed {
			changed = true
		}
		files = append(files, asset.path)
	}
	return Result{Changed: changed, Files: files}, nil
}

// RemoveManagedAntigravityHooksPluginAsset removes a managed gentle-ai-hooks
// plugin file when it is byte-identical to one Gentle AI produces, leaving
// user-edited files untouched, and cleans up the empty directory if possible.
func RemoveManagedAntigravityHooksPluginAsset(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !isManagedAntigravityHooksAsset(filepath.Base(path), content) {
		return false, nil
	}
	if err := os.Remove(path); err != nil {
		return false, err
	}
	dir := filepath.Dir(path)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		_ = os.Remove(dir)
	}
	return true, nil
}

func isManagedAntigravityHooksAsset(name string, content []byte) bool {
	switch name {
	case "plugin.json":
		return bytes.Equal(content, []byte(antigravityHooksPluginJSON))
	case "mcp_config.json":
		return bytes.Equal(content, []byte(antigravityHooksMCPConfigJSON))
	case "hooks.json":
		for _, plat := range []string{"darwin", "linux", "windows"} {
			if candidate, err := antigravityHooksJSON(plat, model.AgentAntigravity); err == nil && bytes.Equal(content, candidate) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func acquireAntigravityHooksLock(configHome, pluginDir string) (*filecoord.Lease, error) {
	locksRoot := filepath.Join(configHome, ".gentle-ai", "locks")
	if resolved, err := filepath.EvalSymlinks(configHome); err == nil {
		locksRoot = filepath.Join(resolved, ".gentle-ai", "locks")
	}
	lease, err := filecoord.Acquire(context.Background(), pluginDir, locksRoot)
	if err != nil {
		if errors.Is(err, filecoord.ErrBusy) {
			return nil, fmt.Errorf("another gentle-ai writer holds the Antigravity hooks lock for %q: %w", pluginDir, err)
		}
		return nil, fmt.Errorf("acquire Antigravity hooks lock: %w", err)
	}
	return lease, nil
}
