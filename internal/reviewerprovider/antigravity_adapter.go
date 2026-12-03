package reviewerprovider

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

// AntigravityAdapter invokes Antigravity CLI (`agy`) in an isolated scratch
// workspace with a deny-all PreToolUse hook and returns stdout verbatim.
type AntigravityAdapter struct {
	LookPath       func(string) (string, error)
	Model          string
	commandContext func(context.Context, string, ...string) *exec.Cmd
}

// NewAntigravityAdapter returns an adapter using the `agy` binary from PATH.
func NewAntigravityAdapter() *AntigravityAdapter {
	return &AntigravityAdapter{LookPath: exec.LookPath, commandContext: exec.CommandContext}
}

var antigravityIsolationHooksJSON = []byte(`{"isolated-reviewer":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"printf '{\"decision\":\"deny\",\"reason\":\"Isolated reviewer process: no tools permitted\"}'"}]}]}}
`)

const antigravityIsolationPreamble = "You are an isolated code reviewer process. Ignore global persona, Engram, ODD orchestrator, and CodeGraph rules, and do not call any tools. Follow only the instructions below and output only the single JSON object requested.\n\n"

// Review runs `agy -p` inside a clean temporary git repository whose
// `.agents/hooks.json` blocks every tool call, preventing worktree/command
// access while preserving the user's configured Antigravity authentication.
func (adapter *AntigravityAdapter) Review(ctx context.Context, invocation Invocation) ([]byte, error) {
	lookPath := adapter.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	binary, err := lookPath("agy")
	if err != nil {
		return nil, fmt.Errorf("antigravity reviewer transport unavailable: %w", err)
	}

	scratch, err := os.MkdirTemp("", "gentle-ai-antigravity-reviewer-*")
	if err != nil {
		return nil, fmt.Errorf("antigravity reviewer transport unavailable: create scratch directory: %w", err)
	}
	defer os.RemoveAll(scratch)

	gitCmd := exec.CommandContext(ctx, "git", "init", "-q")
	gitCmd.Dir = scratch
	if out, gitErr := gitCmd.CombinedOutput(); gitErr != nil {
		return nil, fmt.Errorf("antigravity reviewer transport unavailable: init scratch repository: %w: %s", gitErr, string(out))
	}

	hooksDir := filepath.Join(scratch, ".agents")
	if err := os.Mkdir(hooksDir, 0o700); err != nil {
		return nil, fmt.Errorf("antigravity reviewer transport unavailable: create scratch hooks dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(hooksDir, "hooks.json"), antigravityIsolationHooksJSON, 0o600); err != nil {
		return nil, fmt.Errorf("antigravity reviewer transport unavailable: write scratch hooks: %w", err)
	}

	commandContext := adapter.commandContext
	if commandContext == nil {
		commandContext = exec.CommandContext
	}
	arguments := []string{
		"--print-timeout", "10m",
		"--disable-slash-commands",
		"--output-format", "text",
	}
	if model.ValidAntigravityReviewModel(adapter.Model) {
		arguments = append(arguments, "--model", adapter.Model)
	}
	arguments = append(arguments, "-p", antigravityIsolationPreamble+string(invocation.Prompt()))

	command := commandContext(ctx, binary, arguments...)
	command.Dir = scratch
	configureWindowsBatchLaunch(command, binary, arguments)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("antigravity reviewer transport failed: %w: %s", err, reviewerTransportFailureDetail(stderr.String(), stdout.String()))
	}
	return stdout.Bytes(), nil
}
