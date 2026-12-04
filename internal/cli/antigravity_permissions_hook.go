package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
	"github.com/gentleman-programming/gentle-ai/v5/internal/reviewtransaction"
)

type antigravityPreToolUsePayload struct {
	Cwd      string `json:"cwd"`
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

// antigravityPreDeliveryChecker is overridden in unit tests.
var antigravityPreDeliveryChecker = defaultCheckAntigravityPreDeliveryGuard

// RunHook dispatches runtime-native hook helpers (`gentle-ai hook <verb>`).
func RunHook(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: gentle-ai hook <antigravity-permissions|antigravity-engram-session>")
	}
	switch args[0] {
	case "antigravity-permissions":
		return runAntigravityPermissionsHook(os.Stdin, stdout)
	case "antigravity-engram-session":
		homeDir, _ := os.UserHomeDir()
		return runAntigravityEngramSessionHook(os.Stdin, stdout, homeDir)
	default:
		return fmt.Errorf("unknown hook subcommand %q; run `gentle-ai hook antigravity-permissions` or `gentle-ai hook antigravity-engram-session`", args[0])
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
		if targetCwd, isDelivery := matchPreDeliveryCommand(cmd, payload.Cwd); isDelivery {
			if reason := antigravityPreDeliveryChecker(targetCwd); reason != "" {
				return antigravityPreToolUseDecision{Decision: "deny", Reason: reason}
			}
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

type shellToken struct {
	Value  string
	Quoted bool
}

func matchPreDeliveryCommand(commandLine, payloadCwd string) (string, bool) {
	if os.Getenv("GENTLE_AI_SKIP_PRE_DELIVERY_GUARD") == "1" {
		return "", false
	}
	trimmed := strings.TrimSpace(commandLine)
	if trimmed == "" {
		return "", false
	}
	baseCwd := resolvePreDeliveryCwd(payloadCwd)
	for _, seg := range splitShellSegments(trimmed) {
		if targetCwd, ok := matchPreDeliverySegment(seg, baseCwd); ok {
			return targetCwd, true
		}
	}
	return "", false
}

func splitShellSegments(input string) [][]shellToken {
	var segments [][]shellToken
	var curSeg []shellToken
	var buf strings.Builder
	inToken := false
	tokenQuoted := false
	var quote rune

	flushToken := func() {
		if inToken {
			curSeg = append(curSeg, shellToken{Value: buf.String(), Quoted: tokenQuoted})
			buf.Reset()
			inToken = false
			tokenQuoted = false
		}
	}
	flushSeg := func() {
		flushToken()
		if len(curSeg) > 0 {
			segments = append(segments, curSeg)
			curSeg = nil
		}
	}

	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote != 0 {
			if quote == '\'' {
				if r == '\'' {
					quote = 0
				} else {
					buf.WriteRune(r)
				}
				continue
			}
			// double quotes
			if r == '\\' && i+1 < len(runes) {
				next := runes[i+1]
				if next == '"' || next == '\\' || next == '$' || next == '`' {
					buf.WriteRune(next)
					i++
					continue
				}
			}
			if r == '"' {
				quote = 0
			} else {
				buf.WriteRune(r)
			}
			continue
		}

		switch r {
		case '\'', '"':
			quote = r
			inToken = true
			tokenQuoted = true
		case '\\':
			if i+1 < len(runes) {
				i++
				buf.WriteRune(runes[i])
				inToken = true
			}
		case ' ', '\t', '\r':
			flushToken()
		case ';', '\n':
			flushSeg()
		case '&':
			if i+1 < len(runes) && runes[i+1] == '&' {
				i++
				flushSeg()
			} else {
				flushSeg()
			}
		case '|':
			if i+1 < len(runes) && runes[i+1] == '|' {
				i++
				flushSeg()
			} else {
				flushSeg()
			}
		default:
			buf.WriteRune(r)
			inToken = true
		}
	}
	flushSeg()
	return segments
}

func matchPreDeliverySegment(seg []shellToken, baseCwd string) (string, bool) {
	idx := 0
	// Skip leading env assignments (VAR=val) and wrappers (`env`, `command`).
	for idx < len(seg) {
		tok := seg[idx]
		if !tok.Quoted && isEnvAssignmentToken(tok.Value) {
			idx++
			continue
		}
		if !tok.Quoted && (tok.Value == "env" || filepath.Base(tok.Value) == "env") {
			idx++
			for idx < len(seg) {
				t := seg[idx]
				if t.Quoted {
					break
				}
				if t.Value == "--" {
					idx++
					break
				}
				if t.Value == "-u" || t.Value == "-C" || t.Value == "-S" {
					idx += 2
					continue
				}
				if strings.HasPrefix(t.Value, "-") {
					idx++
					continue
				}
				if isEnvAssignmentToken(t.Value) {
					idx++
					continue
				}
				break
			}
			continue
		}
		if !tok.Quoted && tok.Value == "command" {
			idx++
			for idx < len(seg) && !seg[idx].Quoted && strings.HasPrefix(seg[idx].Value, "-") {
				idx++
			}
			continue
		}
		break
	}
	if idx >= len(seg) {
		return "", false
	}

	bin := filepath.Base(seg[idx].Value)
	rest := seg[idx+1:]
	switch bin {
	case "git":
		return matchGitPushTokens(rest, baseCwd)
	case "gh":
		return matchGhPRCreateTokens(rest, baseCwd)
	default:
		return "", false
	}
}

func isEnvAssignmentToken(v string) bool {
	eq := strings.IndexByte(v, '=')
	if eq <= 0 {
		return false
	}
	name := v[:eq]
	for i, ch := range name {
		if i == 0 && !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || ch == '_') {
			return false
		}
		if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	return true
}

func resolvePathAgainst(baseCwd, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return baseCwd
	}
	if filepath.IsAbs(trimmed) {
		return filepath.Clean(trimmed)
	}
	if strings.TrimSpace(baseCwd) == "" {
		return filepath.Clean(trimmed)
	}
	return filepath.Clean(filepath.Join(baseCwd, trimmed))
}

func matchGitPushTokens(tokens []shellToken, baseCwd string) (string, bool) {
	effectiveCwd := baseCwd
	var gitDirRoot string
	var workTree string

	i := 0
	for i < len(tokens) {
		v := tokens[i].Value
		if v == "--" {
			i++
			break
		}
		if !strings.HasPrefix(v, "-") {
			break
		}
		switch {
		case v == "-C":
			if i+1 < len(tokens) {
				effectiveCwd = resolvePathAgainst(effectiveCwd, tokens[i+1].Value)
				i += 2
				continue
			}
		case strings.HasPrefix(v, "-C") && len(v) > 2:
			effectiveCwd = resolvePathAgainst(effectiveCwd, v[2:])
			i++
			continue
		case v == "--git-dir":
			if i+1 < len(tokens) {
				gitDirRoot = resolveGitDirToRepoRoot(effectiveCwd, tokens[i+1].Value)
				i += 2
				continue
			}
		case strings.HasPrefix(v, "--git-dir="):
			gitDirRoot = resolveGitDirToRepoRoot(effectiveCwd, strings.TrimPrefix(v, "--git-dir="))
			i++
			continue
		case v == "--work-tree":
			if i+1 < len(tokens) {
				workTree = resolvePathAgainst(effectiveCwd, tokens[i+1].Value)
				i += 2
				continue
			}
		case strings.HasPrefix(v, "--work-tree="):
			workTree = resolvePathAgainst(effectiveCwd, strings.TrimPrefix(v, "--work-tree="))
			i++
			continue
		case v == "-c" || v == "--config-env" || v == "--namespace" || v == "--super-prefix" || v == "--exec-path":
			i += 2
			continue
		}
		i++
	}

	if i >= len(tokens) || tokens[i].Value != "push" {
		return "", false
	}
	pushArgs := tokens[i+1:]
	if hasUnquotedSkipFlag(pushArgs, map[string]bool{
		"-o": true, "--push-option": true, "--receive-pack": true, "--exec": true, "--repo": true,
	}) {
		return "", false
	}
	if workTree != "" {
		return workTree, true
	}
	if gitDirRoot != "" {
		return gitDirRoot, true
	}
	return effectiveCwd, true
}

func resolveGitDirToRepoRoot(baseCwd, rawGitDir string) string {
	resolved := resolvePathAgainst(baseCwd, rawGitDir)
	if filepath.Base(resolved) == ".git" {
		return filepath.Dir(resolved)
	}
	return resolved
}

func matchGhPRCreateTokens(tokens []shellToken, baseCwd string) (string, bool) {
	i := 0
	for i < len(tokens) && strings.HasPrefix(tokens[i].Value, "-") {
		i++
	}
	if i+1 >= len(tokens) || tokens[i].Value != "pr" || tokens[i+1].Value != "create" {
		return "", false
	}
	prArgs := tokens[i+2:]
	if hasUnquotedSkipFlag(prArgs, map[string]bool{
		"-t": true, "--title": true, "-b": true, "--body": true, "-F": true, "--body-file": true,
		"-B": true, "--base": true, "-H": true, "--head": true, "-R": true, "--repo": true,
		"-l": true, "--label": true, "-a": true, "--assignee": true, "-r": true, "--reviewer": true,
		"-m": true, "--milestone": true, "-p": true, "--project": true, "-T": true, "--template": true,
	}) {
		return "", false
	}
	return baseCwd, true
}

func hasUnquotedSkipFlag(args []shellToken, valueTakingFlags map[string]bool) bool {
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok.Quoted {
			continue
		}
		if tok.Value == "--" {
			return false
		}
		if valueTakingFlags[tok.Value] {
			i++
			continue
		}
		switch tok.Value {
		case "--dry-run", "-n", "--help", "-h":
			return true
		}
	}
	return false
}

func resolvePreDeliveryCwd(payloadCwd string) string {
	if trimmed := strings.TrimSpace(payloadCwd); trimmed != "" {
		return trimmed
	}
	cwd, _ := os.Getwd()
	return cwd
}

func defaultCheckAntigravityPreDeliveryGuard(cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mode, err := ReviewModeStatus(ctx, cwd)
	if err != nil || !mode.Enabled() {
		return ""
	}

	if report, surveyErr := reviewtransaction.SurveyReviewStore(ctx, cwd, reviewtransaction.StoreResetRequest{}); surveyErr == nil && len(report.InFlight) > 0 {
		first := report.InFlight[0]
		stateLabel := string(first.State)
		if stateLabel == "" {
			stateLabel = "in_flight"
		}
		return fmt.Sprintf("Pre-delivery RDD guard: lineage %q is still in state %q. Complete or acknowledge the review via `gentle_review` (or disable RDD for this clone with `gentle-ai review mode disable --scope clone`) before pushing or opening a PR.", first.LineageID, stateLabel)
	}

	var assessOut bytes.Buffer
	assessArgs := []string{
		"assess",
		"--cwd=" + cwd,
		fmt.Sprintf("--agent=%s", model.AgentAntigravity),
		"--json",
	}
	assessErr := RunReview(assessArgs, &assessOut)
	if raw := bytes.TrimSpace(assessOut.Bytes()); len(raw) > 0 {
		var assessDoc struct {
			Risk            string `json:"risk"`
			ReviewDue       bool   `json:"review_due"`
			ReviewDueReason string `json:"review_due_reason"`
			Reasons         []struct {
				Code   string `json:"code"`
				Detail string `json:"detail"`
			} `json:"reasons"`
		}
		if json.Unmarshal(raw, &assessDoc) == nil && assessDoc.ReviewDue {
			if assessErr == nil {
				return fmt.Sprintf("Pre-delivery RDD guard: pending changes require review (risk=%s, reason=%s). Run `gentle_review` before pushing or opening a PR, or disable RDD for this clone with `gentle-ai review mode disable --scope clone`.", assessDoc.Risk, assessDoc.ReviewDueReason)
			}
			for _, r := range assessDoc.Reasons {
				if r.Code == "unassessable" && strings.Contains(r.Detail, "untracked files") {
					return "Pre-delivery RDD guard: untracked files require an explicit RDD scope/assessment before pushing or opening a PR. Run `gentle_review` (or disable RDD for this clone with `gentle-ai review mode disable --scope clone`)."
				}
			}
		}
	}
	return ""
}
