package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/antigravityprofile"
)

func TestMCPServerInitializeAndListTools(t *testing.T) {
	srv := newMCPServer("5.1.0-test")
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.serve(strings.NewReader(input), &out); err != nil {
		t.Fatalf("serve() error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d responses, want 3:\n%s", len(lines), out.String())
	}

	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatalf("decode initialize response: %v", err)
	}
	if initResp.Result.ProtocolVersion != "2025-03-26" || initResp.Result.ServerInfo.Name != mcpServerName {
		t.Fatalf("unexpected initialize result: %+v", initResp.Result)
	}

	var listResp struct {
		Result struct {
			Tools []mcpToolDef `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode tools/list response: %v", err)
	}
	names := make([]string, 0, len(listResp.Result.Tools))
	for _, tool := range listResp.Result.Tools {
		names = append(names, tool.Name)
	}
	if strings.Join(names, ",") != "gentle_review,gentle_review_capture,gentle_review_capture_group,gentle_profile,gentle_design" {
		t.Fatalf("tools/list = %v, want gentle_review, gentle_review_capture, gentle_review_capture_group, gentle_profile, gentle_design", names)
	}
}

func TestMCPServerGentleReviewAndModeStatus(t *testing.T) {
	var gotModeArgs, gotReviewArgs []string
	srv := newMCPServer("5.1.0-test")
	srv.runMode = func(args []string, stdout io.Writer) error {
		gotModeArgs = append([]string(nil), args...)
		_, _ = fmt.Fprintln(stdout, `{"enabled":true}`)
		return nil
	}
	srv.runReview = func(args []string, stdout io.Writer) error {
		gotReviewArgs = append([]string(nil), args...)
		_, _ = fmt.Fprintln(stdout, `{"schema":"gentle-ai.review-assessment/v1","risk":"medium"}`)
		return nil
	}

	res := srv.callTool("gentle_review", json.RawMessage(`{"operation":"mode-status","cwd":"/tmp/repo"}`))
	if res.IsError || !strings.Contains(res.Content[0].Text, `"enabled":true`) {
		t.Fatalf("mode-status result = %+v", res)
	}
	if strings.Join(gotModeArgs, " ") != "status --json --cwd /tmp/repo" {
		t.Fatalf("mode args = %v", gotModeArgs)
	}

	res = srv.callTool("gentle_review", json.RawMessage(`{"operation":"assess","cwd":"/tmp/repo","escalate_item":2,"escalate_reason":"auth check"}`))
	if res.IsError || !strings.Contains(res.Content[0].Text, `"risk":"medium"`) {
		t.Fatalf("assess result = %+v", res)
	}
	joined := strings.Join(gotReviewArgs, " ")
	for _, want := range []string{"assess", "--cwd=/tmp/repo", "--agent=antigravity", "--json", "--escalate-item=2", "--escalate-reason=auth check"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("assess args %q missing %q", joined, want)
		}
	}
}

func TestMCPServerCaptureGroupForecastAndConcurrentOrder(t *testing.T) {
	srv := newMCPServer("5.1.0-test")
	srv.reviewModel = func() string { return "claude-sonnet-5-5-high" }

	forecast := srv.callTool("gentle_review_capture_group", json.RawMessage(`{
		"cwd": "/tmp/repo",
		"dry_run_forecast": true,
		"slots": [
			{"operation": "review.capture-result", "args": ["--lens=review-risk", "--order=0"]},
			{"operation": "review.capture-result", "args": ["--lens=review-reliability", "--order=1"]}
		]
	}`))
	if forecast.IsError {
		t.Fatalf("forecast returned error: %+v", forecast)
	}
	if !strings.Contains(forecast.Content[0].Text, `"model_runs": 2`) || !strings.Contains(forecast.Content[0].Text, `"claude-sonnet-5-5-high"`) {
		t.Fatalf("unexpected forecast output:\n%s", forecast.Content[0].Text)
	}

	var mu sync.Mutex
	var calls int
	srv.runReview = func(args []string, stdout io.Writer) error {
		mu.Lock()
		calls++
		mu.Unlock()
		lens := extractFlagValue(args, "--lens")
		if lens == "review-reliability" {
			_, _ = fmt.Fprintln(stdout, `{"schema":"gentle-ai.review-last-event-closure/v1","state":"approved"}`)
			return nil
		}
		_, _ = fmt.Fprintf(stdout, `{"schema":"gentle-ai.review-result-artifact/v2","lens":%q}`, lens)
		return nil
	}

	group := srv.callTool("gentle_review_capture_group", json.RawMessage(`{
		"cwd": "/tmp/repo",
		"slots": [
			{"operation": "review.capture-result", "args": ["--lens=review-risk", "--order=0"]},
			{"operation": "review.capture-result", "args": ["--lens=review-reliability", "--order=1"]}
		]
	}`))
	if group.IsError {
		t.Fatalf("capture group returned error: %+v", group)
	}
	if calls != 2 {
		t.Fatalf("expected 2 capture invocations, got %d", calls)
	}
	var decoded struct {
		Count   int `json:"count"`
		Results []struct {
			Lens string `json:"lens"`
		} `json:"results"`
		Closure struct {
			State string `json:"state"`
		} `json:"closure"`
	}
	if err := json.Unmarshal([]byte(group.Content[0].Text), &decoded); err != nil {
		t.Fatalf("decode capture group output: %v", err)
	}
	if decoded.Count != 2 || decoded.Results[0].Lens != "review-risk" || decoded.Results[1].Lens != "review-reliability" {
		t.Fatalf("provider order not preserved: %+v", decoded)
	}
	if decoded.Closure.State != "approved" {
		t.Fatalf("closure state = %q, want approved", decoded.Closure.State)
	}

	srv.runReview = func(_ []string, stdout io.Writer) error {
		_, _ = fmt.Fprintln(stdout, `{"schema":"gentle-ai.review-integration.failure/v2","code":"invalid_request"}`)
		return errors.New("failed")
	}
	errRes := srv.callTool("gentle_review", json.RawMessage(`{"operation":"status","cwd":"/tmp/repo"}`))
	if !errRes.IsError || !strings.Contains(errRes.Content[0].Text, `"invalid_request"`) {
		t.Fatalf("expected error result with failure envelope, got %+v", errRes)
	}
}

func TestMCPServerRejectsDisallowedOperationsAndModeStatusExtraArgs(t *testing.T) {
	srv := newMCPServer("test")
	srv.runReview = func(args []string, stdout io.Writer) error {
		t.Errorf("unexpected RunReview invocation with args %v", args)
		return nil
	}
	srv.runMode = func(args []string, stdout io.Writer) error {
		t.Errorf("unexpected RunReviewMode invocation with args %v", args)
		return nil
	}

	cases := []struct {
		name string
		tool string
		args string
	}{
		{
			name: "gentle_review rejects capture-result",
			tool: "gentle_review",
			args: `{"operation":"capture-result","args":["--help"]}`,
		},
		{
			name: "gentle_review rejects unknown operation",
			tool: "gentle_review",
			args: `{"operation":"mode","args":["disable"]}`,
		},
		{
			name: "gentle_review mode-status rejects explicit extra args",
			tool: "gentle_review",
			args: `{"operation":"mode-status","cwd":"/tmp/repo","args":["--bogus-flag"]}`,
		},
		{
			name: "gentle_review mode-status rejects unsupported structured fields",
			tool: "gentle_review",
			args: `{"operation":"mode-status","cwd":"/tmp/repo","lenses":["risk"]}`,
		},
		{
			name: "gentle_review_capture rejects non-capture operation",
			tool: "gentle_review_capture",
			args: `{"operation":"assess","args":["--json"]}`,
		},
		{
			name: "gentle_review_capture_group rejects non-capture slot operation",
			tool: "gentle_review_capture_group",
			args: `{"slots":[{"operation":"assess","args":["--json"]}]}`,
		},
		{
			name: "gentle_review_capture_group rejects empty slot args",
			tool: "gentle_review_capture_group",
			args: `{"slots":[{"operation":"capture-result","args":[]}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := srv.callTool(tc.tool, json.RawMessage(tc.args))
			if !res.IsError {
				t.Fatalf("expected isError=true for %s, got %+v", tc.name, res)
			}
		})
	}
}

func TestRunMCPServerRejectsUnexpectedArgs(t *testing.T) {
	for _, args := range [][]string{
		{"--unknown"},
		{"--port", "8080"},
		{"extra"},
		{"--help", "extra"},
	} {
		var out bytes.Buffer
		err := RunMCPServer(args, "test", strings.NewReader(""), &out)
		if err == nil {
			t.Fatalf("RunMCPServer(%v) = nil, want error", args)
		}
	}

	var helpOut bytes.Buffer
	if err := RunMCPServer([]string{"--help"}, "test", strings.NewReader(""), &helpOut); err != nil {
		t.Fatalf("RunMCPServer(--help) error = %v", err)
	}
	if !strings.Contains(helpOut.String(), "Usage: gentle-ai mcp-server") {
		t.Fatalf("unexpected help output: %q", helpOut.String())
	}
}

func TestMCPServerGentleProfileAndCorrectionPlanNoAgentFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	srv := newMCPServer("test")

	// 1. capture-correction-plan must NOT inject --agent (CLI rejects --agent on capture-correction-plan)
	built := srv.buildCaptureArgs("capture-correction-plan", "/tmp/repo", []string{"--lineage=rev-1", "--correction-lines=10"})
	for _, tok := range built {
		if strings.HasPrefix(tok, "--agent") {
			t.Fatalf("capture-correction-plan unexpectedly injected %q in %v", tok, built)
		}
	}

	// 2. gentle_profile create -> use -> show -> list
	createRes := srv.callTool("gentle_profile", json.RawMessage(`{
		"operation": "create",
		"name": "mcp-prof",
		"from": "performance",
		"review_models": {"risk": "gemini-2.5-pro", "default": "gemini-2.5-flash"}
	}`))
	if createRes.IsError {
		t.Fatalf("gentle_profile create error: %+v", createRes)
	}
	useRes := srv.callTool("gentle_profile", json.RawMessage(`{"operation":"use","name":"mcp-prof","scope":"global"}`))
	if useRes.IsError {
		t.Fatalf("gentle_profile use error: %+v", useRes)
	}
	showRes := srv.callTool("gentle_profile", json.RawMessage(`{"operation":"show"}`))
	if showRes.IsError || !strings.Contains(showRes.Content[0].Text, `"mcp-prof"`) {
		t.Fatalf("gentle_profile show unexpected: %+v", showRes)
	}
	badRes := srv.callTool("gentle_profile", json.RawMessage(`{"operation":"delete","name":"mcp-prof"}`))
	if !badRes.IsError {
		t.Fatalf("expected error for unsupported gentle_profile operation, got %+v", badRes)
	}

	// 3. dry_run_forecast reflects per-lens models from active profile
	forecast := srv.callTool("gentle_review_capture_group", json.RawMessage(`{
		"dry_run_forecast": true,
		"slots": [
			{"operation":"capture-result","args":["--lens=review-risk"]},
			{"operation":"capture-result","args":["--lens=review-readability"]}
		]
	}`))
	if forecast.IsError {
		t.Fatalf("forecast returned error: %+v", forecast)
	}
	if !strings.Contains(forecast.Content[0].Text, `"gemini-2.5-pro"`) || !strings.Contains(forecast.Content[0].Text, `"gemini-2.5-flash"`) {
		t.Fatalf("expected per-lens models in forecast, got: %s", forecast.Content[0].Text)
	}
}

func TestMCPServerGentleProfileRejectsFlagInjectionAndExtraFields(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := newMCPServer("test")

	for _, raw := range []string{
		`{"operation":"show","name":"--cwd"}`,
		`{"operation":"list","name":"unexpected"}`,
		`{"operation":"list","unknown_field":true}`,
		`{"operation":"show","name":"default","cwd":"/tmp/repo"}`,
		`{"operation":"create","name":"ok","cwd":"/tmp/repo"}`,
	} {
		res := srv.callTool("gentle_profile", json.RawMessage(raw))
		if !res.IsError {
			t.Fatalf("gentle_profile(%s) succeeded unexpectedly: %s", raw, res.Content[0].Text)
		}
	}
}

func TestMCPServerDryRunForecastUsesRepoOverrideDefaultModel(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if err := antigravityprofile.WriteRepoOverride(repo, antigravityprofile.RepoOverride{
		Profile: "default",
		ReviewModels: map[string]string{
			"default":     "gemini-2.5-pro",
			"readability": "gemini-2.5-flash",
		},
	}); err != nil {
		t.Fatal(err)
	}

	srv := newMCPServer("test")
	raw := fmt.Sprintf(`{"cwd":%q,"dry_run_forecast":true,"slots":[{"operation":"capture-result","args":["--lens","review-risk"]},{"operation":"capture-result","args":["--lens","review-readability"]}]}`, repo)
	res := srv.callTool("gentle_review_capture_group", json.RawMessage(raw))
	if res.IsError {
		t.Fatalf("forecast failed: %s", res.Content[0].Text)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
		t.Fatalf("unmarshal forecast: %v", err)
	}
	if payload["model"] != "gemini-2.5-pro" {
		t.Fatalf("payload.model = %v, want %q from repo override", payload["model"], "gemini-2.5-pro")
	}
}

func TestMCPServerGentleDesignTool(t *testing.T) {
	repo := t.TempDir()
	srv := newMCPServer("test")

	initRes := srv.callTool("gentle_design", json.RawMessage(fmt.Sprintf(`{"operation":"init","slug":"dash","title":"Dashboard","cwd":%q}`, repo)))
	if initRes.IsError || !strings.Contains(initRes.Content[0].Text, `"dash"`) {
		t.Fatalf("gentle_design init failed: %+v", initRes)
	}
	if !strings.Contains(initRes.Content[0].Text, `"serve_command": "gentle-ai design serve"`) ||
		!strings.Contains(initRes.Content[0].Text, `"studio_url": "http://127.0.0.1:4173"`) {
		t.Fatalf("gentle_design init missing Studio serve guidance: %s", initRes.Content[0].Text)
	}
	var designDesc string
	for _, tool := range srv.tools() {
		if tool.Name == "gentle_design" {
			designDesc = tool.Description
		}
	}
	if !strings.Contains(designDesc, "gentle-ai design serve") {
		t.Fatalf("gentle_design tool description = %q, want mention of gentle-ai design serve", designDesc)
	}

	commentRes := srv.callTool("gentle_design", json.RawMessage(fmt.Sprintf(`{"operation":"comment","slug":"dash","body":"Refine sidebar","author":"qa","selector":"aside","cwd":%q}`, repo)))
	if commentRes.IsError {
		t.Fatalf("gentle_design comment failed: %+v", commentRes)
	}

	listRes := srv.callTool("gentle_design", json.RawMessage(fmt.Sprintf(`{"operation":"list","cwd":%q}`, repo)))
	if listRes.IsError || !strings.Contains(listRes.Content[0].Text, `"comment_count": 1`) {
		t.Fatalf("gentle_design list failed: %+v", listRes)
	}

	commentsRes := srv.callTool("gentle_design", json.RawMessage(fmt.Sprintf(`{"operation":"comments","slug":"dash","cwd":%q}`, repo)))
	if commentsRes.IsError || !strings.Contains(commentsRes.Content[0].Text, `"Refine sidebar"`) {
		t.Fatalf("gentle_design comments failed: %+v", commentsRes)
	}

	// Reject unknown fields, invalid slugs, and inapplicable fields.
	for _, raw := range []string{
		`{"operation":"list","unknown":true}`,
		`{"operation":"list","slug":"dash"}`,
		`{"operation":"init","slug":"--bad"}`,
		`{"operation":"comments","slug":"dash","body":"extra"}`,
		`{"operation":"serve","cwd":"/tmp"}`,
	} {
		res := srv.callTool("gentle_design", json.RawMessage(raw))
		if !res.IsError {
			t.Fatalf("gentle_design(%s) succeeded unexpectedly: %s", raw, res.Content[0].Text)
		}
	}
}
