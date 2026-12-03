package reviewerprovider

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const antigravityAdapterHelperEnvironment = "GENTLE_AI_REVIEWER_PROVIDER_ANTIGRAVITY_HELPER"
const antigravityAdapterArgumentsPathEnvironment = "GENTLE_AI_REVIEWER_PROVIDER_ANTIGRAVITY_ARGUMENTS_PATH"
const antigravityAdapterHooksPathEnvironment = "GENTLE_AI_REVIEWER_PROVIDER_ANTIGRAVITY_HOOKS_PATH"

func TestAntigravityAdapterReturnsNoBytesWhenUnavailable(t *testing.T) {
	adapter := &AntigravityAdapter{LookPath: func(string) (string, error) { return "", errors.New("not found") }}
	raw, err := adapter.Review(context.Background(), NewInvocation([]byte("provider prompt")))
	if err == nil || !strings.Contains(err.Error(), "antigravity reviewer transport unavailable") {
		t.Fatalf("Review() error = %v, want unavailable transport error", err)
	}
	if raw != nil {
		t.Fatalf("Review() raw = %q with transport error, want no result bytes", raw)
	}
}

func TestAntigravityAdapterIsolatesScratchAndReturnsUntouchedOutput(t *testing.T) {
	argumentsPath := filepath.Join(t.TempDir(), "arguments")
	hooksPath := filepath.Join(t.TempDir(), "hooks.json")
	t.Setenv(antigravityAdapterHelperEnvironment, "1")
	t.Setenv(antigravityAdapterArgumentsPathEnvironment, argumentsPath)
	t.Setenv(antigravityAdapterHooksPathEnvironment, hooksPath)

	adapter := &AntigravityAdapter{
		LookPath: func(string) (string, error) { return "agy", nil },
		Model:    "gemini-4-hydrogen-medium",
		commandContext: func(ctx context.Context, _ string, arguments ...string) *exec.Cmd {
			return exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestAntigravityAdapterHelperProcess$", "--"}, arguments...)...)
		},
	}
	prompt := []byte("provider prompt\nwith bytes")
	raw, err := adapter.Review(context.Background(), NewInvocation(prompt))
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte("raw\x00agy\xffoutput"); !bytes.Equal(raw, want) {
		t.Fatalf("Review() = %q, want untouched raw bytes %q", raw, want)
	}

	argumentsBytes, err := os.ReadFile(argumentsPath)
	if err != nil {
		t.Fatal(err)
	}
	arguments := string(argumentsBytes)
	for _, wantFlag := range []string{
		"--print-timeout", "--disable-slash-commands", "--output-format", "text",
		"--model", "gemini-4-hydrogen-medium", "-p", string(prompt),
	} {
		if !strings.Contains(arguments, wantFlag) {
			t.Fatalf("agy arguments = %q, missing %q", arguments, wantFlag)
		}
	}

	hooksBytes, err := os.ReadFile(hooksPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hooksBytes), `"PreToolUse"`) || !strings.Contains(string(hooksBytes), `\"deny\"`) {
		t.Fatalf("scratch hooks.json = %q, want PreToolUse deny-all hook", hooksBytes)
	}
}

func TestAntigravityAdapterOmitsInvalidOrTierModelFlags(t *testing.T) {
	for _, modelValue := range []string{"", "inherit", "pro", "flash", "flash_lite", "--unsafe", "bad model"} {
		t.Run(modelValue, func(t *testing.T) {
			argumentsPath := filepath.Join(t.TempDir(), "arguments")
			hooksPath := filepath.Join(t.TempDir(), "hooks.json")
			t.Setenv(antigravityAdapterHelperEnvironment, "1")
			t.Setenv(antigravityAdapterArgumentsPathEnvironment, argumentsPath)
			t.Setenv(antigravityAdapterHooksPathEnvironment, hooksPath)

			adapter := &AntigravityAdapter{
				LookPath: func(string) (string, error) { return "agy", nil },
				Model:    modelValue,
				commandContext: func(ctx context.Context, _ string, arguments ...string) *exec.Cmd {
					return exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestAntigravityAdapterHelperProcess$", "--"}, arguments...)...)
				},
			}
			if _, err := adapter.Review(context.Background(), NewInvocation([]byte("prompt"))); err != nil {
				t.Fatal(err)
			}
			argumentsBytes, err := os.ReadFile(argumentsPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(argumentsBytes), "--model") {
				t.Fatalf("model %q unexpectedly emitted --model in %q", modelValue, argumentsBytes)
			}
		})
	}
}

func TestAntigravityAdapterHelperProcess(t *testing.T) {
	if os.Getenv(antigravityAdapterHelperEnvironment) != "1" {
		return
	}
	var arguments []string
	for i, arg := range os.Args {
		if arg == "--" {
			arguments = os.Args[i+1:]
			break
		}
	}
	if err := os.WriteFile(os.Getenv(antigravityAdapterArgumentsPathEnvironment), []byte(strings.Join(arguments, "\n")), 0o600); err != nil {
		os.Exit(2)
	}
	hooks, err := os.ReadFile(filepath.Join(".agents", "hooks.json"))
	if err != nil {
		os.Exit(3)
	}
	if err := os.WriteFile(os.Getenv(antigravityAdapterHooksPathEnvironment), hooks, 0o600); err != nil {
		os.Exit(4)
	}
	_, _ = os.Stdout.Write([]byte("raw\x00agy\xffoutput"))
	os.Exit(0)
}
