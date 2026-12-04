package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var antigravityEngramProjectPattern = regexp.MustCompile(`^[A-Za-z0-9._/@:-]{1,128}$`)

type antigravityEngramSessionPayload struct {
	SessionID      string `json:"session_id"`
	ConversationID string `json:"conversationId"`
	Cwd            string `json:"cwd"`
}

type antigravityEngramSessionInjectOutput struct {
	InjectSteps []struct {
		EphemeralMessage string `json:"ephemeralMessage"`
	} `json:"injectSteps"`
}

// antigravityEngramSessionStarter is overridden in unit tests.
var antigravityEngramSessionStarter = defaultStartAntigravityEngramSession

func writeEngramEmptyHookJSON(stdout io.Writer) error {
	_, err := fmt.Fprintln(stdout, "{}")
	return err
}

func runAntigravityEngramSessionHook(stdin io.Reader, stdout io.Writer, homeDir string) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxReviewStopHookPayloadBytes))
	if err != nil {
		return writeEngramEmptyHookJSON(stdout)
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return writeEngramEmptyHookJSON(stdout)
	}
	var payload antigravityEngramSessionPayload
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return writeEngramEmptyHookJSON(stdout)
	}

	sessionID := strings.TrimSpace(payload.ConversationID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(payload.SessionID)
	}
	if !reviewStopHookSessionIDPattern.MatchString(sessionID) {
		return writeEngramEmptyHookJSON(stdout)
	}

	cwd := strings.TrimSpace(payload.Cwd)
	if cwd == "" {
		return writeEngramEmptyHookJSON(stdout)
	}
	repoRoot, ok := resolveSafeGitRepoRoot(cwd, homeDir)
	if !ok {
		return writeEngramEmptyHookJSON(stdout)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	project, err := antigravityEngramSessionStarter(ctx, sessionID, repoRoot)
	if err != nil {
		return writeEngramEmptyHookJSON(stdout)
	}
	project = strings.TrimSpace(project)
	if !antigravityEngramProjectPattern.MatchString(project) {
		return writeEngramEmptyHookJSON(stdout)
	}

	var resp antigravityEngramSessionInjectOutput
	resp.InjectSteps = append(resp.InjectSteps, struct {
		EphemeralMessage string `json:"ephemeralMessage"`
	}{
		EphemeralMessage: fmt.Sprintf(
			"Engram session registered by runtime hook: session_id=%s project=%s. Reuse this exact session_id and project for mem_save and mem_session_summary.",
			sessionID,
			project,
		),
	})
	encoded, err := json.Marshal(resp)
	if err != nil {
		return writeEngramEmptyHookJSON(stdout)
	}
	_, err = fmt.Fprintln(stdout, string(encoded))
	return err
}

func resolveSafeGitRepoRoot(cwd, homeDir string) (string, bool) {
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return "", false
	}
	cmd := exec.Command("git", "-C", absCwd, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	repoRoot := strings.TrimSpace(string(out))
	if repoRoot == "" {
		return "", false
	}
	cleanRoot := filepath.Clean(repoRoot)
	if cleanRoot == "/" || cleanRoot == "/tmp" || cleanRoot == "/var/tmp" || cleanRoot == "/private/tmp" || cleanRoot == "/private/var/tmp" {
		return "", false
	}
	if homeDir != "" {
		cleanHome := filepath.Clean(homeDir)
		if cleanRoot == cleanHome {
			return "", false
		}
		if realRoot, err1 := filepath.EvalSymlinks(cleanRoot); err1 == nil {
			if realHome, err2 := filepath.EvalSymlinks(cleanHome); err2 == nil && realRoot == realHome {
				return "", false
			}
		}
	}
	return cleanRoot, true
}

func defaultStartAntigravityEngramSession(ctx context.Context, sessionID, repoRoot string) (string, error) {
	engramBin, err := exec.LookPath("engram")
	if err != nil {
		return "", fmt.Errorf("lookup engram binary: %w", err)
	}

	initReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "gentle-ai-hook", "version": AppVersion},
		},
	})
	callReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "mem_session_start",
			"arguments": map[string]any{
				"id":        sessionID,
				"directory": repoRoot,
			},
		},
	})
	var stdinBuf bytes.Buffer
	stdinBuf.Write(initReq)
	stdinBuf.WriteByte('\n')
	stdinBuf.Write(callReq)
	stdinBuf.WriteByte('\n')

	cmd := exec.CommandContext(ctx, engramBin, "mcp", "--tools=mem_session_start")
	cmd.Dir = repoRoot
	cmd.Stdin = &stdinBuf
	var stdoutBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("run engram mem_session_start: %w", err)
	}

	return parseAntigravityEngramSessionStartOutput(&stdoutBuf)
}

func parseAntigravityEngramSessionStartOutput(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 32<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rpcResp struct {
			ID     int `json:"id"`
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &rpcResp) != nil || rpcResp.ID != 2 {
			continue
		}
		if rpcResp.Result.IsError || len(rpcResp.Result.Content) == 0 {
			return "", fmt.Errorf("engram mem_session_start returned error; run `gentle-ai doctor` to inspect Engram health")
		}
		var body struct {
			Project string `json:"project"`
		}
		if err := json.Unmarshal([]byte(rpcResp.Result.Content[0].Text), &body); err != nil {
			return "", fmt.Errorf("parse engram mem_session_start payload: %w", err)
		}
		if strings.TrimSpace(body.Project) == "" {
			return "", fmt.Errorf("engram mem_session_start returned empty project; run `gentle-ai doctor` to inspect Engram health")
		}
		return strings.TrimSpace(body.Project), nil
	}
	return "", fmt.Errorf("engram mem_session_start returned no response; run `gentle-ai doctor` to inspect Engram health")
}
