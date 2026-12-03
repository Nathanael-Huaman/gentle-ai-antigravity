Objective: Bring Antigravity (`agy`) in `gentle-ai` toward Pi (`gentle-pi`) parity, starting with Phase 1 (native RDD MCP facade + pre-delivery guard).
Branch: feat/antigravity-pi-parity
Delivery Strategy: ask-on-risk | Test Runner: GOCACHE=/tmp/go-build-cache go test ./...

## Specs

- **S1 — Native RDD MCP Server (`gentle-ai mcp-server`) & Plugin Registration (`Risk: item 2 security, item 3 contracts`)**:
  - Add `gentle-ai mcp-server` (zero-dependency JSON-RPC 2.0 stdio MCP server in `internal/cli/mcp_server.go`) wired in `internal/app/app.go`.
  - Expose tools:
    - `gentle_review`: runs `RunReview` lifecycle operations (`mode-status`, `capabilities`, `assess`, `status`, `start`, `acknowledge-approved`, `recover`, `abandon`, `invalidate`) with automatic `--agent antigravity` injection and opaque argument passthrough.
    - `gentle_review_capture`: executes a single capture slot (`capture-result`, `capture-refuter`, `capture-validation`, `capture-correction-plan`) with optional `dry_run_forecast` cost preview.
    - `gentle_review_capture_group`: executes multiple capture slots concurrently in provider order, returning ordered results plus terminal closure, with optional `dry_run_forecast` (`transport`, `model_runs`, `model`, `lenses`).
  - Register `mcp_config.json` (`gentle-ai-review` -> `gentle-ai mcp-server`) inside `~/.gemini/config/plugins/gentle-ai-hooks/` (`internal/components/agenthooks/antigravity.go`) and include it in backup/sync/uninstall paths.
  - Mention the `gentle-ai-review` MCP tools in `internal/assets/antigravity/orchestrator.md` (`part3`, preserving `AlwaysOnBudgetBytes`).

- **S2 — Pre-Delivery RDD Guard in `PreToolUse` (`Risk: item 2 security`)**:
  - Extend `gentle-ai hook antigravity-permissions` (`internal/cli/antigravity_permissions_hook.go`) to detect foreground `git push` and `gh pr create` commands (excluding `--dry-run`, `--help`, or `GENTLE_AI_SKIP_PRE_DELIVERY_GUARD=1`).
  - When RDD mode is enabled for the repo, check for an active/unacknowledged RDD lineage or `review_due: true` candidate and deny the push/PR command with an actionable resolution message until review is resolved or RDD is disabled for the clone.

## Tasks

- [x] **T1** (S1): Implement `internal/cli/mcp_server.go`, `mcp_server_test.go`, and `internal/app/app.go` wiring (`case "mcp-server"`). Route: `inline`
- [x] **T2** (S1): Add `mcp_config.json` to `internal/components/agenthooks/antigravity.go` + tests + `antigravity/orchestrator.md` note. Route: `inline`
- [x] **T3** (S2): Implement pre-delivery `git push` / `gh pr create` RDD guard in `internal/cli/antigravity_permissions_hook.go` + unit tests. Route: `inline`
- [x] **T4** (S1-S2): Verify Go tests, build/install binary (`5.1.0-antigravity.2`), run `gentle-ai sync --agent antigravity`, validate `agy plugin validate --strict`, smoke test MCP stdio, and commit. Route: `inline`

## Log

- **L1** (user verbatim): "ahora quiero que me des un plan para igualar a pi en gentle-ai" -> "empecemos por el orden que sugieres" -> Authorized Phase 1 (RDD MCP facade + pre-push guard).
- **L2** (verification): Verified `go test -count=1` on `agenthooks`, `antigravityrules`, `uninstall`, `assets`, `gofmtcheck`, and filtered `internal/cli` (`TestMCPServer*`, `TestAntigravityPermissionsHook*`, refusal ratchet & literal runtime guards). Built/installed `gentle-ai 5.1.0-antigravity.2`, synced `gentle-ai-hooks/mcp_config.json`, passed `agy plugin validate --strict` (`hooks 3 · mcpServers 1`), and verified live stdio JSON-RPC `initialize`/`tools/list`/`gentle_review`/`gentle_review_capture_group` forecast.
- **L3** (independent verification & hardening): Independent verifier (`odd-verifier`) identified 6 blockers (S1-B1 allowlist enforcement, S1-B2 `mode-status` extra-args rejection, S2-B1 relative `git -C` resolution, S2-B2 compound/quoted skip-flag bypass, S2-B3 env/path/global-flag git/gh bypass, S2-B4 quoted `; git push` false positive). Applied TDD RED -> GREEN correction batch with regression probes, passed `go test` + `gofmtcheck` + static guards, and passed scoped verifier recheck (`S1: MET`, `S2: MET`).
