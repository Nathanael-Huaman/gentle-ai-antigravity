package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/gentleman-programming/gentle-ai/v5/internal/antigravityprofile"
	"github.com/gentleman-programming/gentle-ai/v5/internal/design"
	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

const (
	mcpServerName            = "gentle-ai-review"
	mcpDefaultProtocol       = "2024-11-05"
	mcpMaxMessageBytes       = 8 << 20
	mcpCostForecastSchema    = "gentle-ai.mcp.cost-forecast/v1"
	mcpCaptureGroupSchema    = "gentle-ai.mcp.capture-group-result/v1"
	mcpDefaultReviewContract = "gentle-ai.review-integration/v2"
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpToolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type mcpToolCallResult struct {
	Content []mcpTextContent `json:"content"`
	IsError bool             `json:"isError,omitempty"`
}

type mcpTextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpServer struct {
	version      string
	defaultAgent model.AgentID
	runReview    func(args []string, stdout io.Writer) error
	runMode      func(args []string, stdout io.Writer) error
	reviewModel  func() string
}

func newMCPServer(version string) *mcpServer {
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	return &mcpServer{
		version:      version,
		defaultAgent: model.AgentAntigravity,
		runReview:    RunReview,
		runMode:      RunReviewMode,
		reviewModel:  savedAntigravityReviewModel,
	}
}

// RunMCPServer runs Gentle AI's stdio JSON-RPC 2.0 MCP server exposing the
// native RDD review facade (`gentle_review`, `gentle_review_capture`,
// `gentle_review_capture_group`).
func RunMCPServer(args []string, version string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		_, err := fmt.Fprintln(stdout, "Usage: gentle-ai mcp-server\n\nStarts a stdio JSON-RPC 2.0 MCP server exposing gentle_review, gentle_review_capture, gentle_review_capture_group, gentle_profile, and gentle_design.")
		return err
	}
	if len(args) > 0 {
		return fmt.Errorf("unexpected arguments %v for `gentle-ai mcp-server`; run `gentle-ai mcp-server --help` for usage", args)
	}
	return newMCPServer(version).serve(stdin, stdout)
}

func (s *mcpServer) serve(stdin io.Reader, stdout io.Writer) error {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64<<10), mcpMaxMessageBytes)
	var writeMu sync.Mutex
	writeResp := func(resp mcpResponse) error {
		encoded, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, err = fmt.Fprintf(stdout, "%s\n", encoded)
		return err
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			if werr := writeResp(mcpResponse{
				JSONRPC: "2.0",
				Error:   &mcpRPCError{Code: -32700, Message: "parse error: invalid JSON-RPC payload; send valid JSON-RPC 2.0 to `gentle-ai mcp-server`"},
			}); werr != nil {
				return werr
			}
			continue
		}
		// Notifications carry no id and expect no reply.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := s.handleRequest(req)
		if err := writeResp(resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("mcp-server read stdin: %w", err)
	}
	return nil
}

func (s *mcpServer) handleRequest(req mcpRequest) mcpResponse {
	switch req.Method {
	case "initialize":
		proto := mcpDefaultProtocol
		var initParams struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &initParams) == nil && strings.TrimSpace(initParams.ProtocolVersion) != "" {
			proto = initParams.ProtocolVersion
		}
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    mcpServerName,
					"version": s.version,
				},
			},
		}
	case "ping":
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": s.tools()},
		}
	case "tools/call":
		var params mcpToolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return mcpResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &mcpRPCError{Code: -32602, Message: "invalid tools/call params; inspect `gentle-ai mcp-server` tools/list schema"},
			}
		}
		result := s.callTool(params.Name, params.Arguments)
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
	default:
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}
	}
}

func (s *mcpServer) tools() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "gentle_review",
			Description: "Run native Gentle AI RDD lifecycle operations (mode-status, capabilities, assess, status, start, acknowledge-approved, recover, abandon, invalidate) in-process without terminal sandbox restrictions.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"operation": map[string]any{
						"type":        "string",
						"description": "RDD operation to execute.",
						"enum": []string{
							"mode-status",
							"capabilities",
							"assess",
							"status",
							"start",
							"acknowledge-approved",
							"recover",
							"abandon",
							"invalidate",
						},
					},
					"cwd": map[string]any{
						"type":        "string",
						"description": "Absolute path to the target Git repository.",
					},
					"args": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Exact provider-issued CLI argument tokens (e.g. from next_transition.execute.arguments or consent choices).",
					},
					"lenses": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Selected review lenses (risk, readability, reliability, resilience).",
					},
					"lenses_reason": map[string]any{
						"type":        "string",
						"description": "One-sentence explanation of what was touched and why those lenses apply.",
					},
					"consent": map[string]any{
						"type":        "string",
						"enum":        []string{"relay", "granted", "declined"},
						"description": "Consent token for review start.",
					},
					"escalate_item": map[string]any{
						"type":        "integer",
						"description": "Optional high-risk rubric item (1-6) for assess/status/start.",
					},
					"escalate_reason": map[string]any{
						"type":        "string",
						"description": "One-line reason paired with escalate_item.",
					},
					"untracked_scope": map[string]any{
						"type":        "string",
						"enum":        []string{"exclude", "select"},
						"description": "Untracked file handling scope.",
					},
					"intended_untracked": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Repo-relative untracked paths to include when untracked_scope=select.",
					},
					"expected_untracked_inventory": map[string]any{
						"type":        "string",
						"description": "Canonical eligible_untracked_inventory sha256 from status/assess.",
					},
					"base_ref": map[string]any{
						"type":        "string",
						"description": "Base git ref for committed-only range review.",
					},
					"committed_only": map[string]any{
						"type":        "boolean",
						"description": "Set true with base_ref to review committed range only.",
					},
				},
				"required": []string{"operation"},
			},
		},
		{
			Name:        "gentle_review_capture",
			Description: "Execute a single provider-issued RDD capture slot (capture-result, capture-refuter, capture-validation, capture-correction-plan) or return a cost forecast when dry_run_forecast is true.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"operation": map[string]any{
						"type":        "string",
						"description": "Capture command (default: capture-result).",
						"enum":        []string{"capture-result", "capture-refuter", "capture-validation", "capture-correction-plan"},
					},
					"cwd": map[string]any{
						"type":        "string",
						"description": "Absolute path to the target Git repository.",
					},
					"args": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Exact provider-issued argument tokens for this capture slot.",
					},
					"dry_run_forecast": map[string]any{
						"type":        "boolean",
						"description": "When true, runs no models and returns transport, model, and lens cost forecast.",
					},
				},
				"required": []string{"args"},
			},
		},
		{
			Name:        "gentle_review_capture_group",
			Description: "Execute a complete RDD reviewer capture group concurrently in provider order, returning ordered capture outputs and any terminal closure envelope, or a cost forecast when dry_run_forecast is true.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cwd": map[string]any{
						"type":        "string",
						"description": "Absolute path to the target Git repository.",
					},
					"slots": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"operation": map[string]any{
									"type":        "string",
									"description": "Capture command (default: capture-result).",
								},
								"args": map[string]any{
									"type":  "array",
									"items": map[string]any{"type": "string"},
								},
							},
							"required": []string{"args"},
						},
						"description": "Ordered capture slots from review.status collect.inputs.",
					},
					"dry_run_forecast": map[string]any{
						"type":        "boolean",
						"description": "When true, runs no models and returns a cost forecast for the whole group.",
					},
				},
				"required": []string{"slots"},
			},
		},
		{
			Name:        "gentle_profile",
			Description: "Inspect, switch, or create Antigravity execution and per-lens review model profiles (list, show, use, create).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"operation": map[string]any{
						"type":        "string",
						"description": "Profile operation to execute.",
						"enum":        []string{"list", "show", "use", "create"},
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Profile name (required for use/create, optional for show).",
					},
					"scope": map[string]any{
						"type":        "string",
						"description": "Activation scope for use (global or repo).",
						"enum":        []string{"global", "repo"},
					},
					"cwd": map[string]any{
						"type":        "string",
						"description": "Optional repository directory for repo-override resolution or --scope=repo.",
					},
					"from": map[string]any{
						"type":        "string",
						"description": "Base profile name when creating a custom profile.",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "Optional profile description for create.",
					},
					"persona": map[string]any{
						"type":        "string",
						"description": "Optional persona override for create.",
					},
					"review_models": map[string]any{
						"type":                 "object",
						"additionalProperties": map[string]any{"type": "string"},
						"description":          "Per-lens CLI model slugs (keys: default, risk, readability, reliability, resilience, refuter, validator).",
					},
					"model_tiers": map[string]any{
						"type":                 "object",
						"additionalProperties": map[string]any{"type": "string"},
						"description":          "Per-role subagent tiers (inherit, flash_lite, flash, pro).",
					},
				},
				"required": []string{"operation"},
			},
		},
		{
			Name:        "gentle_design",
			Description: "Manage local gentle-design prototypes and comments (init, list, comments, comment). After init/editing design/<slug>/index.html, launch the interactive localhost Studio canvas with `gentle-ai design serve` (Desktop/Tablet/Mobile viewports, inspect-to-comment, live reload at http://127.0.0.1:4173) instead of opening the raw HTML file directly, and read user comments via operation=comments.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"operation": map[string]any{
						"type":        "string",
						"description": "Design workspace operation to execute.",
						"enum":        []string{"init", "list", "comments", "comment"},
					},
					"slug": map[string]any{
						"type":        "string",
						"description": "Prototype slug (required for init, comments, comment).",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Optional prototype title for init.",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Comment text (required for comment).",
					},
					"author": map[string]any{
						"type":        "string",
						"description": "Optional comment author.",
					},
					"selector": map[string]any{
						"type":        "string",
						"description": "Optional CSS selector for comment.",
					},
					"cwd": map[string]any{
						"type":        "string",
						"description": "Optional target repository directory.",
					},
				},
				"required": []string{"operation"},
			},
		},
	}
}

func (s *mcpServer) callTool(name string, rawArgs json.RawMessage) mcpToolCallResult {
	switch name {
	case "gentle_review":
		return s.callGentleReview(rawArgs)
	case "gentle_review_capture":
		return s.callGentleReviewCapture(rawArgs)
	case "gentle_review_capture_group":
		return s.callGentleReviewCaptureGroup(rawArgs)
	case "gentle_profile":
		return s.callGentleProfile(rawArgs)
	case "gentle_design":
		return s.callGentleDesign(rawArgs)
	default:
		return mcpErrorResult(fmt.Sprintf("unknown MCP tool %q", name))
	}
}

type gentleReviewInput struct {
	Operation                  string   `json:"operation"`
	Cwd                        string   `json:"cwd"`
	Args                       []string `json:"args"`
	Lenses                     []string `json:"lenses"`
	LensesReason               string   `json:"lenses_reason"`
	Consent                    string   `json:"consent"`
	EscalateItem               int      `json:"escalate_item"`
	EscalateReason             string   `json:"escalate_reason"`
	UntrackedScope             string   `json:"untracked_scope"`
	IntendedUntracked          []string `json:"intended_untracked"`
	ExpectedUntrackedInventory string   `json:"expected_untracked_inventory"`
	BaseRef                    string   `json:"base_ref"`
	CommittedOnly              bool     `json:"committed_only"`
}

var (
	allowedGentleReviewOps = map[string]bool{
		"mode-status":          true,
		"capabilities":         true,
		"assess":               true,
		"status":               true,
		"start":                true,
		"acknowledge-approved": true,
		"recover":              true,
		"abandon":              true,
		"invalidate":           true,
	}
	allowedGentleCaptureOps = map[string]bool{
		"capture-result":          true,
		"capture-refuter":         true,
		"capture-validation":      true,
		"capture-correction-plan": true,
	}
)

func (s *mcpServer) callGentleReview(raw json.RawMessage) mcpToolCallResult {
	var in gentleReviewInput
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid gentle_review arguments: %v", err))
		}
	}
	op := strings.TrimSpace(in.Operation)
	if op == "" {
		return mcpErrorResult("gentle_review requires operation")
	}
	if !allowedGentleReviewOps[op] {
		return mcpErrorResult(fmt.Sprintf("gentle_review: unsupported operation %q (allowed: mode-status, capabilities, assess, status, start, acknowledge-approved, recover, abandon, invalidate)", op))
	}

	if op == "mode-status" {
		if len(in.Args) > 0 || len(in.Lenses) > 0 || strings.TrimSpace(in.LensesReason) != "" ||
			strings.TrimSpace(in.Consent) != "" || in.EscalateItem != 0 || strings.TrimSpace(in.EscalateReason) != "" ||
			strings.TrimSpace(in.UntrackedScope) != "" || len(in.IntendedUntracked) > 0 ||
			strings.TrimSpace(in.ExpectedUntrackedInventory) != "" || strings.TrimSpace(in.BaseRef) != "" || in.CommittedOnly {
			return mcpErrorResult("gentle_review mode-status accepts only optional cwd; remove extra args or lifecycle fields")
		}
		args := []string{"status", "--json"}
		if strings.TrimSpace(in.Cwd) != "" {
			args = append(args, "--cwd", strings.TrimSpace(in.Cwd))
		}
		var out bytes.Buffer
		err := s.runMode(args, &out)
		return mcpCommandOutput(out.String(), err)
	}

	cmdArgs := []string{op}
	extra := append([]string(nil), in.Args...)
	if strings.TrimSpace(in.Cwd) != "" && !hasFlag(extra, "--cwd") {
		extra = append(extra, "--cwd="+strings.TrimSpace(in.Cwd))
	}
	switch op {
	case "capabilities":
		if !hasFlag(extra, "--contract") {
			extra = append(extra, "--contract="+mcpDefaultReviewContract)
		}
	case "assess":
		if !hasFlag(extra, "--agent") {
			extra = append(extra, fmt.Sprintf("--agent=%s", s.defaultAgent))
		}
		if !hasFlag(extra, "--json") {
			extra = append(extra, "--json")
		}
	case "status":
		if !hasFlag(extra, "--contract") {
			extra = append(extra, "--contract="+mcpDefaultReviewContract)
		}
		if !hasFlag(extra, "--next-transition") {
			extra = append(extra, "--next-transition=true")
		}
		if !hasFlag(extra, "--agent") {
			extra = append(extra, fmt.Sprintf("--agent=%s", s.defaultAgent))
		}
	case "start":
		if !hasFlag(extra, "--contract") {
			extra = append(extra, "--contract="+mcpDefaultReviewContract)
		}
		if !hasFlag(extra, "--agent") {
			extra = append(extra, fmt.Sprintf("--agent=%s", s.defaultAgent))
		}
	}

	if len(in.Lenses) > 0 && !hasFlag(extra, "--lenses") {
		extra = append(extra, "--lenses="+strings.Join(in.Lenses, ","))
	}
	if strings.TrimSpace(in.LensesReason) != "" && !hasFlag(extra, "--lenses-reason") {
		extra = append(extra, "--lenses-reason="+strings.TrimSpace(in.LensesReason))
	}
	if strings.TrimSpace(in.Consent) != "" && !hasFlag(extra, "--consent") {
		extra = append(extra, "--consent="+strings.TrimSpace(in.Consent))
	}
	if in.EscalateItem > 0 && !hasFlag(extra, "--escalate-item") {
		extra = append(extra, "--escalate-item="+strconv.Itoa(in.EscalateItem))
	}
	if strings.TrimSpace(in.EscalateReason) != "" && !hasFlag(extra, "--escalate-reason") {
		extra = append(extra, "--escalate-reason="+strings.TrimSpace(in.EscalateReason))
	}
	if strings.TrimSpace(in.UntrackedScope) != "" && !hasFlag(extra, "--untracked-scope") {
		extra = append(extra, "--untracked-scope="+strings.TrimSpace(in.UntrackedScope))
	}
	for _, p := range in.IntendedUntracked {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			extra = append(extra, "--intended-untracked="+trimmed)
		}
	}
	if strings.TrimSpace(in.ExpectedUntrackedInventory) != "" && !hasFlag(extra, "--expected-untracked-inventory") {
		extra = append(extra, "--expected-untracked-inventory="+strings.TrimSpace(in.ExpectedUntrackedInventory))
	}
	if strings.TrimSpace(in.BaseRef) != "" && !hasFlag(extra, "--base-ref") {
		extra = append(extra, "--base-ref="+strings.TrimSpace(in.BaseRef))
	}
	if in.CommittedOnly && !hasFlag(extra, "--committed-only") {
		extra = append(extra, "--committed-only=true")
	}

	cmdArgs = append(cmdArgs, extra...)
	var out bytes.Buffer
	err := s.runReview(cmdArgs, &out)
	return mcpCommandOutput(out.String(), err)
}

type gentleReviewCaptureInput struct {
	Operation      string   `json:"operation"`
	Cwd            string   `json:"cwd"`
	Args           []string `json:"args"`
	DryRunForecast bool     `json:"dry_run_forecast"`
}

func (s *mcpServer) callGentleReviewCapture(raw json.RawMessage) mcpToolCallResult {
	var in gentleReviewCaptureInput
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid gentle_review_capture arguments: %v", err))
		}
	}
	op := normalizeCaptureOperation(in.Operation)
	if !allowedGentleCaptureOps[op] {
		return mcpErrorResult(fmt.Sprintf("gentle_review_capture: unsupported operation %q (allowed: capture-result, capture-refuter, capture-validation, capture-correction-plan)", op))
	}
	if len(in.Args) == 0 {
		return mcpErrorResult("gentle_review_capture requires args")
	}
	if in.DryRunForecast {
		lens := extractFlagValue(in.Args, "--lens")
		lenses := []string{}
		if lens != "" {
			lenses = append(lenses, lens)
		}
		return s.costForecastResult(1, lenses, in.Cwd)
	}
	cmdArgs := s.buildCaptureArgs(op, in.Cwd, in.Args)
	var out bytes.Buffer
	err := s.runReview(cmdArgs, &out)
	return mcpCommandOutput(out.String(), err)
}

type gentleReviewCaptureSlot struct {
	Operation string   `json:"operation"`
	Args      []string `json:"args"`
}

type gentleReviewCaptureGroupInput struct {
	Cwd            string                    `json:"cwd"`
	Slots          []gentleReviewCaptureSlot `json:"slots"`
	DryRunForecast bool                      `json:"dry_run_forecast"`
}

func (s *mcpServer) callGentleReviewCaptureGroup(raw json.RawMessage) mcpToolCallResult {
	var in gentleReviewCaptureGroupInput
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid gentle_review_capture_group arguments: %v", err))
		}
	}
	if len(in.Slots) == 0 {
		return mcpErrorResult("gentle_review_capture_group requires at least one slot")
	}
	for i, slot := range in.Slots {
		op := normalizeCaptureOperation(slot.Operation)
		if !allowedGentleCaptureOps[op] {
			return mcpErrorResult(fmt.Sprintf("gentle_review_capture_group: slot %d has unsupported operation %q (allowed: capture-result, capture-refuter, capture-validation, capture-correction-plan)", i, op))
		}
		if len(slot.Args) == 0 {
			return mcpErrorResult(fmt.Sprintf("gentle_review_capture_group: slot %d requires args", i))
		}
	}
	if in.DryRunForecast {
		lenses := make([]string, 0, len(in.Slots))
		for _, slot := range in.Slots {
			if lens := extractFlagValue(slot.Args, "--lens"); lens != "" {
				lenses = append(lenses, lens)
			}
		}
		return s.costForecastResult(len(in.Slots), lenses, in.Cwd)
	}

	type slotOutcome struct {
		Operation string          `json:"operation"`
		Lens      string          `json:"lens,omitempty"`
		Output    json.RawMessage `json:"output,omitempty"`
		RawOutput string          `json:"raw_output,omitempty"`
		Error     string          `json:"error,omitempty"`
	}

	outcomes := make([]slotOutcome, len(in.Slots))
	var wg sync.WaitGroup
	for i, slot := range in.Slots {
		wg.Add(1)
		go func(idx int, sl gentleReviewCaptureSlot) {
			defer wg.Done()
			op := normalizeCaptureOperation(sl.Operation)
			cmdArgs := s.buildCaptureArgs(op, in.Cwd, sl.Args)
			var out bytes.Buffer
			err := s.runReview(cmdArgs, &out)
			trimmed := strings.TrimSpace(out.String())
			entry := slotOutcome{
				Operation: op,
				Lens:      extractFlagValue(sl.Args, "--lens"),
			}
			if trimmed != "" && json.Valid([]byte(trimmed)) {
				entry.Output = json.RawMessage(trimmed)
			} else if trimmed != "" {
				entry.RawOutput = trimmed
			}
			if err != nil {
				entry.Error = err.Error()
			}
			outcomes[idx] = entry
		}(i, slot)
	}
	wg.Wait()

	var closure json.RawMessage
	hasErr := false
	for _, entry := range outcomes {
		if entry.Error != "" {
			hasErr = true
		}
		if len(entry.Output) > 0 {
			var probe struct {
				Schema string `json:"schema"`
			}
			if json.Unmarshal(entry.Output, &probe) == nil && probe.Schema == "gentle-ai.review-last-event-closure/v1" {
				closure = entry.Output
			}
		}
	}

	payload := map[string]any{
		"schema":  mcpCaptureGroupSchema,
		"count":   len(outcomes),
		"results": outcomes,
	}
	if len(closure) > 0 {
		payload["closure"] = closure
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("encode capture group result: %v", err))
	}
	return mcpToolCallResult{
		Content: []mcpTextContent{{Type: "text", Text: string(encoded)}},
		IsError: hasErr,
	}
}

func (s *mcpServer) costForecastResult(runs int, lenses []string, cwd string) mcpToolCallResult {
	modelName := "default (Antigravity settings.json)"
	if strings.TrimSpace(cwd) != "" {
		if slug := strings.TrimSpace(savedAntigravityReviewModelFor("default", cwd)); slug != "" {
			modelName = slug
		}
	}
	if modelName == "default (Antigravity settings.json)" && s.reviewModel != nil {
		if slug := strings.TrimSpace(s.reviewModel()); slug != "" {
			modelName = slug
		}
	}
	payload := map[string]any{
		"schema":     mcpCostForecastSchema,
		"transport":  "antigravity-isolated-print",
		"model_runs": runs,
		"model":      modelName,
		"lenses":     lenses,
	}
	if len(lenses) > 0 {
		lensModels := make(map[string]string, len(lenses))
		for _, l := range lenses {
			resolved := savedAntigravityReviewModelFor(l, cwd)
			if resolved == "" {
				resolved = modelName
			}
			lensModels[l] = resolved
		}
		payload["lens_models"] = lensModels
	}
	encoded, _ := json.MarshalIndent(payload, "", "  ")
	return mcpToolCallResult{
		Content: []mcpTextContent{{Type: "text", Text: string(encoded)}},
	}
}

type gentleProfileInput struct {
	Operation    string            `json:"operation"`
	Name         string            `json:"name"`
	Scope        string            `json:"scope"`
	Cwd          string            `json:"cwd"`
	From         string            `json:"from"`
	Description  string            `json:"description"`
	Persona      string            `json:"persona"`
	ReviewModels map[string]string `json:"review_models"`
	ModelTiers   map[string]string `json:"model_tiers"`
}

func (s *mcpServer) callGentleProfile(raw json.RawMessage) mcpToolCallResult {
	var in gentleProfileInput
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid gentle_profile arguments: %v", err))
		}
	}
	op := strings.TrimSpace(in.Operation)
	name := strings.TrimSpace(in.Name)
	scope := strings.TrimSpace(in.Scope)
	cwd := strings.TrimSpace(in.Cwd)
	from := strings.TrimSpace(in.From)
	description := strings.TrimSpace(in.Description)
	persona := strings.TrimSpace(in.Persona)
	hasCreateFields := from != "" || description != "" || persona != "" || len(in.ReviewModels) > 0 || len(in.ModelTiers) > 0

	var cmdArgs []string
	switch op {
	case "list":
		if name != "" || scope != "" || hasCreateFields {
			return mcpErrorResult("gentle_profile list accepts only optional cwd; remove unsupported fields")
		}
		cmdArgs = []string{"list", "--json"}
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	case "show":
		if scope != "" || hasCreateFields {
			return mcpErrorResult("gentle_profile show accepts only optional name or cwd; remove unsupported fields")
		}
		if name != "" && !antigravityprofile.ValidProfileName(name) {
			return mcpErrorResult(fmt.Sprintf("gentle_profile show: invalid profile name %q", name))
		}
		if name != "" && cwd != "" {
			return mcpErrorResult("gentle_profile show cannot combine name and cwd")
		}
		cmdArgs = []string{"show"}
		if name != "" {
			cmdArgs = append(cmdArgs, name)
		}
		cmdArgs = append(cmdArgs, "--json")
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	case "use":
		if hasCreateFields {
			return mcpErrorResult("gentle_profile use accepts only name, optional scope, and optional cwd")
		}
		if name == "" {
			return mcpErrorResult("gentle_profile use requires name")
		}
		if !antigravityprofile.ValidProfileName(name) {
			return mcpErrorResult(fmt.Sprintf("gentle_profile use: invalid profile name %q", name))
		}
		cmdArgs = []string{"use", name, "--json"}
		if scope != "" {
			cmdArgs = append(cmdArgs, "--scope", scope)
		}
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	case "create":
		if scope != "" || cwd != "" {
			return mcpErrorResult("gentle_profile create does not accept scope or cwd")
		}
		if name == "" {
			return mcpErrorResult("gentle_profile create requires name")
		}
		if !antigravityprofile.ValidProfileName(name) {
			return mcpErrorResult(fmt.Sprintf("gentle_profile create: invalid profile name %q", name))
		}
		cmdArgs = []string{"create", name, "--json"}
		if from != "" {
			cmdArgs = append(cmdArgs, "--from", from)
		}
		if description != "" {
			cmdArgs = append(cmdArgs, "--description", description)
		}
		if persona != "" {
			cmdArgs = append(cmdArgs, "--persona", persona)
		}
		for role, slug := range in.ReviewModels {
			cmdArgs = append(cmdArgs, "--review-model", fmt.Sprintf("%s=%s", role, slug))
		}
		for role, tier := range in.ModelTiers {
			cmdArgs = append(cmdArgs, "--tier", fmt.Sprintf("%s=%s", role, tier))
		}
	default:
		return mcpErrorResult(fmt.Sprintf("gentle_profile: unsupported operation %q (allowed: list, show, use, create)", op))
	}

	var out bytes.Buffer
	err := RunProfile(cmdArgs, &out)
	return mcpCommandOutput(out.String(), err)
}

type gentleDesignInput struct {
	Operation string `json:"operation"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Author    string `json:"author"`
	Selector  string `json:"selector"`
	Cwd       string `json:"cwd"`
}

func (s *mcpServer) callGentleDesign(raw json.RawMessage) mcpToolCallResult {
	var in gentleDesignInput
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid gentle_design arguments: %v", err))
		}
	}
	op := strings.TrimSpace(in.Operation)
	slug := strings.TrimSpace(in.Slug)
	title := strings.TrimSpace(in.Title)
	body := strings.TrimSpace(in.Body)
	author := strings.TrimSpace(in.Author)
	selector := strings.TrimSpace(in.Selector)
	cwd := strings.TrimSpace(in.Cwd)

	var cmdArgs []string
	switch op {
	case "list":
		if slug != "" || title != "" || body != "" || author != "" || selector != "" {
			return mcpErrorResult("gentle_design list accepts only optional cwd")
		}
		cmdArgs = []string{"list", "--json"}
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	case "init":
		if body != "" || author != "" || selector != "" {
			return mcpErrorResult("gentle_design init accepts only slug, optional title, and optional cwd")
		}
		if !design.ValidSlug(slug) {
			return mcpErrorResult(fmt.Sprintf("gentle_design init: invalid slug %q", slug))
		}
		cmdArgs = []string{"init", slug, "--json"}
		if title != "" {
			cmdArgs = append(cmdArgs, "--title", title)
		}
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	case "comments":
		if title != "" || body != "" || author != "" || selector != "" {
			return mcpErrorResult("gentle_design comments accepts only slug and optional cwd")
		}
		if !design.ValidSlug(slug) {
			return mcpErrorResult(fmt.Sprintf("gentle_design comments: invalid slug %q", slug))
		}
		cmdArgs = []string{"comments", slug, "--json"}
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	case "comment":
		if title != "" {
			return mcpErrorResult("gentle_design comment does not accept title")
		}
		if !design.ValidSlug(slug) {
			return mcpErrorResult(fmt.Sprintf("gentle_design comment: invalid slug %q", slug))
		}
		if body == "" {
			return mcpErrorResult("gentle_design comment requires body")
		}
		cmdArgs = []string{"comment", slug, "--body", body, "--json"}
		if author != "" {
			cmdArgs = append(cmdArgs, "--author", author)
		}
		if selector != "" {
			cmdArgs = append(cmdArgs, "--selector", selector)
		}
		if cwd != "" {
			cmdArgs = append(cmdArgs, "--cwd", cwd)
		}
	default:
		return mcpErrorResult(fmt.Sprintf("gentle_design: unsupported operation %q (allowed: init, list, comments, comment)", op))
	}

	var out bytes.Buffer
	err := RunDesign(cmdArgs, &out)
	if err == nil && op == "init" {
		return mcpCommandOutput(enrichGentleDesignInitOutput(out.String()), nil)
	}
	return mcpCommandOutput(out.String(), err)
}

func enrichGentleDesignInitOutput(raw string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload == nil {
		return raw
	}
	payload["serve_command"] = "gentle-ai design serve"
	payload["studio_url"] = "http://127.0.0.1:4173"
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return raw
	}
	return string(encoded) + "\n"
}

func (s *mcpServer) buildCaptureArgs(op, cwd string, rawArgs []string) []string {
	args := []string{op}
	extra := append([]string(nil), rawArgs...)
	if strings.TrimSpace(cwd) != "" && !hasFlag(extra, "--cwd") {
		extra = append(extra, "--cwd="+strings.TrimSpace(cwd))
	}
	if op != "capture-correction-plan" && !hasFlag(extra, "--agent") {
		extra = append(extra, fmt.Sprintf("--agent=%s", s.defaultAgent))
	}
	return append(args, extra...)
}

func normalizeCaptureOperation(op string) string {
	trimmed := strings.TrimSpace(op)
	trimmed = strings.TrimPrefix(trimmed, "review.")
	trimmed = strings.TrimPrefix(trimmed, "review/")
	if trimmed == "" {
		return "capture-result"
	}
	return trimmed
}

func hasFlag(args []string, flagName string) bool {
	for _, a := range args {
		if a == flagName || strings.HasPrefix(a, flagName+"=") {
			return true
		}
	}
	return false
}

func extractFlagValue(args []string, flagName string) string {
	for i, a := range args {
		if val, ok := strings.CutPrefix(a, flagName+"="); ok {
			return val
		}
		if a == flagName && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func mcpCommandOutput(stdout string, err error) mcpToolCallResult {
	trimmed := strings.TrimSpace(stdout)
	if err != nil {
		if trimmed != "" {
			return mcpToolCallResult{
				Content: []mcpTextContent{{Type: "text", Text: trimmed}},
				IsError: true,
			}
		}
		return mcpErrorResult(err.Error())
	}
	if trimmed == "" {
		trimmed = "{}"
	}
	return mcpToolCallResult{
		Content: []mcpTextContent{{Type: "text", Text: trimmed}},
	}
}

func mcpErrorResult(msg string) mcpToolCallResult {
	return mcpToolCallResult{
		Content: []mcpTextContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}
