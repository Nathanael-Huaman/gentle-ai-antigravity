package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type antigravityPreToolUsePayload struct {
	ToolCall struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

type antigravityPreToolUseDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

var antigravityFileArgKeys = []string{
	"Path",
	"path",
	"AbsolutePath",
	"TargetFile",
	"FilePath",
	"File",
	"SearchPath",
	"SearchDirectory",
	"DirectoryPath",
}

var (
	destructiveRmPattern = regexp.MustCompile(`(?:^|\s|;|&|\|)(?:sudo\s+)?rm\s+-[a-zA-Z]*(?:r[a-zA-Z]*f|f[a-zA-Z]*r)[a-zA-Z]*\s+(?:/\*?|~(?:/\*?)?)(?:\s|$|;|&&|\|)`)
	cmdDotEnvPattern     = regexp.MustCompile(`(?:^|[\s"'` + "`" + `=:(/])\.env(?:\.[A-Za-z0-9_.-]+)?(?:$|[\s"'` + "`" + `),;|&>])`)
)

// RunHook dispatches runtime-native hook helpers (`gentle-ai hook <verb>`).
func RunHook(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: gentle-ai hook <antigravity-permissions>")
	}
	switch args[0] {
	case "antigravity-permissions":
		return runAntigravityPermissionsHook(os.Stdin, stdout)
	default:
		return fmt.Errorf("unknown hook subcommand %q; run `gentle-ai hook antigravity-permissions`", args[0])
	}
}

func runAntigravityPermissionsHook(stdin io.Reader, stdout io.Writer) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxReviewStopHookPayloadBytes))
	if err != nil {
		return fmt.Errorf("antigravity-permissions hook: read stdin: %w", err)
	}
	var payload antigravityPreToolUsePayload
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			// Invalid/unexpected hook input fails open only to avoid breaking unrelated sessions;
			// valid tool calls with sensitive args are blocked below.
			_, werr := fmt.Fprintln(stdout, `{"decision":"allow"}`)
			return werr
		}
	}
	homeDir, _ := os.UserHomeDir()
	decision := evaluateAntigravityPreToolUse(payload, homeDir)
	encoded, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(encoded))
	return err
}

func evaluateAntigravityPreToolUse(payload antigravityPreToolUsePayload, homeDir string) antigravityPreToolUseDecision {
	name := strings.TrimSpace(payload.ToolCall.Name)
	args := payload.ToolCall.Args
	if name == "" || len(args) == 0 {
		return antigravityPreToolUseDecision{Decision: "allow"}
	}
	if name == "run_command" {
		cmd, _ := args["CommandLine"].(string)
		if cmd == "" {
			cmd, _ = args["command"].(string)
		}
		if reason := matchSensitiveCommand(cmd, homeDir); reason != "" {
			return antigravityPreToolUseDecision{Decision: "deny", Reason: reason}
		}
		return antigravityPreToolUseDecision{Decision: "allow"}
	}
	for _, key := range antigravityFileArgKeys {
		raw, ok := args[key].(string)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		if reason := matchSensitivePath(raw, homeDir); reason != "" {
			return antigravityPreToolUseDecision{Decision: "deny", Reason: reason}
		}
	}
	return antigravityPreToolUseDecision{Decision: "allow"}
}

func matchSensitivePath(rawPath, homeDir string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return ""
	}
	expanded := trimmed
	if homeDir != "" {
		if trimmed == "~" {
			expanded = homeDir
		} else if strings.HasPrefix(trimmed, "~/") {
			expanded = filepath.Join(homeDir, trimmed[2:])
		}
	}
	normalized := filepath.ToSlash(expanded)
	base := filepath.Base(normalized)
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return fmt.Sprintf("Access to environment file %q is denied by Gentle AI security policy.", trimmed)
	}
	if homeDir != "" && filepath.IsAbs(expanded) {
		resolved := filepath.Clean(expanded)
		for _, dir := range []string{
			filepath.Join(homeDir, ".ssh"),
			filepath.Join(homeDir, ".credentials"),
			filepath.Join(homeDir, "Library", "Keychains"),
		} {
			cleanDir := filepath.Clean(dir)
			if resolved == cleanDir || strings.HasPrefix(resolved, cleanDir+string(filepath.Separator)) {
				return fmt.Sprintf("Access to sensitive directory %q is denied by Gentle AI security policy.", trimmed)
			}
		}
		for _, file := range []string{
			filepath.Join(homeDir, ".aws", "credentials"),
			filepath.Join(homeDir, ".config", "gh", "hosts.yml"),
		} {
			if resolved == filepath.Clean(file) {
				return fmt.Sprintf("Access to credential file %q is denied by Gentle AI security policy.", trimmed)
			}
		}
	}
	if strings.Contains(normalized, "/.ssh/") || strings.HasPrefix(normalized, ".ssh/") || strings.HasSuffix(normalized, "/.ssh") ||
		strings.HasSuffix(normalized, "/.aws/credentials") ||
		strings.Contains(normalized, "/secrets/") || strings.HasPrefix(normalized, "secrets/") ||
		strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") {
		return fmt.Sprintf("Access to sensitive path %q is denied by Gentle AI security policy.", trimmed)
	}
	return ""
}

func matchSensitiveCommand(commandLine, homeDir string) string {
	if strings.TrimSpace(commandLine) == "" {
		return ""
	}
	if destructiveRmPattern.MatchString(commandLine) {
		return "Destructive `rm -rf /` or `rm -rf ~` command is denied by Gentle AI security policy."
	}
	if cmdDotEnvPattern.MatchString(commandLine) {
		return "Shell command referencing `.env` or `.env.*` is denied by Gentle AI security policy."
	}
	sshPrefixes := []string{"~/.ssh", "$HOME/.ssh", "${HOME}/.ssh"}
	sensitiveCmdPaths := []struct {
		rel    string
		reason string
	}{
		{".aws/credentials", "Shell command referencing `~/.aws/credentials` is denied by Gentle AI security policy."},
		{".credentials", "Shell command referencing `~/.credentials/**` is denied by Gentle AI security policy."},
		{"Library/Keychains", "Shell command referencing `~/Library/Keychains/**` is denied by Gentle AI security policy."},
		{".config/gh/hosts.yml", "Shell command referencing `~/.config/gh/hosts.yml` is denied by Gentle AI security policy."},
	}
	if homeDir != "" {
		sshPrefixes = append(sshPrefixes, filepath.ToSlash(filepath.Join(homeDir, ".ssh")))
	}
	for _, prefix := range sshPrefixes {
		if strings.Contains(commandLine, prefix+"/") || strings.HasSuffix(commandLine, prefix) || strings.Contains(commandLine, prefix+" ") {
			return "Shell command referencing `~/.ssh/**` is denied by Gentle AI security policy."
		}
	}
	for _, spec := range sensitiveCmdPaths {
		prefixes := []string{"~/" + spec.rel, "$HOME/" + spec.rel, "${HOME}/" + spec.rel}
		if homeDir != "" {
			prefixes = append(prefixes, filepath.ToSlash(filepath.Join(homeDir, filepath.FromSlash(spec.rel))))
		}
		for _, prefix := range prefixes {
			if strings.Contains(commandLine, prefix) {
				return spec.reason
			}
		}
	}
	return ""
}
