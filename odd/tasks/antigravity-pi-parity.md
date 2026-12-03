Objective: Bring Antigravity (`agy`) in `gentle-ai` toward Pi (`gentle-pi`) parity: Phase 1 (native RDD MCP facade + pre-delivery guard) and Phase 2 (Antigravity profiles system with per-lens models, CLI, and MCP tool).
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

- **S3 — Antigravity Profiles Store & Resolution (`internal/antigravityprofile`, `Risk: item 3 contracts`)**:
  - Persist global profiles in `~/.gentle-ai/antigravity-profiles.json` (`schema: gentle-ai.antigravity-profiles/v1`) with built-in presets (`default`, `performance`, `economy`, `strict`), per-role `model_tiers`, per-lens `review_models` (`default`, `risk`, `readability`, `reliability`, `resilience`, `refuter`, `validator`), `persona`, and `rigor` flags.
  - Support per-repo overrides in `<repo>/.agents/gentle-ai/profile.json` (selecting a named global profile and/or layering field overrides).
  - Validate profile names, tier values (`AntigravityModelTier.Valid()`), and CLI review model slugs (`ValidAntigravityReviewModel`), preserving backward fallback to `state.json` `AntigravityReviewModel`.

- **S4 — `gentle-ai profile` CLI & Per-Lens Reviewer Resolution (`Risk: item 3 contracts`)**:
  - Wire `gentle-ai profile <list|show|use|create>` in `internal/app/app.go` and `internal/cli/profile.go` with `--json`, `--cwd`, `--scope global|repo`, `--from`, `--description`, `--review-model role=slug`, `--tier role=tier`, and `--help`.
  - Update `internal/cli/review_provider_runtime.go` so `AntigravityAdapter` resolves per-lens CLI model slugs from the active profile (`ReviewModelFor(key)`) with fallback to legacy `AntigravityReviewModel`.

- **S5 — `gentle_profile` MCP Tool & `capture-correction-plan` `--agent` Fix (`Risk: item 2 security, item 3 contracts`)**:
  - Fix `buildCaptureArgs` in `internal/cli/mcp_server.go` so `capture-correction-plan` does not inject `--agent` (which the CLI rejects).
  - Expose `gentle_profile` (`list`, `show`, `use`, `create`) in `gentle-ai mcp-server` and reflect per-lens profile models in `dry_run_forecast`.

- **S6 — `gentle-design` Workspace & Local Canvas HTTP Server (`internal/design`, `Risk: item 2 security, item 3 contracts`)**:
  - Manage `design/<slug>/index.html`, `design/<slug>/comments.json`, and `design/system.md` with strict slug validation (`^[a-z0-9][a-z0-9_-]{0,47}$`), atomic JSON writes, and path-traversal containment.
  - Serve localhost-only (`127.0.0.1`) HTTP canvas (`/`, `/p/<slug>/`, `/api/prototypes`, `/api/comments/<slug>` GET/POST) with `DisallowUnknownFields` and body size cap.

- **S7 — `gentle-ai design` CLI & `gentle_design` MCP Tool (`Risk: item 2 security, item 3 contracts`)**:
  - Wire `gentle-ai design <init|list|comments|comment|serve>` in `internal/app/app.go` and `internal/cli/design.go`.
  - Expose `gentle_design` (`init`, `list`, `comments`, `comment`) in `internal/cli/mcp_server.go` with strict `DisallowUnknownFields` and per-operation field validation.

- **S8 — Antigravity `gentle-ai doctor` Checks & `Adapter.Detect()` (`Risk: item 3 contracts`)**:
  - Register `"antigravity": "agy"` in `agentToolBinaries` and add `antigravity:plugins` and `antigravity:agents` checks in `internal/cli/doctor.go`.
  - Report `agy` binary path in `internal/agents/antigravity/adapter.go` `Detect()` via injectable `lookPath`.

## Tasks

- [x] **T1** (S1): Implement `internal/cli/mcp_server.go`, `mcp_server_test.go`, and `internal/app/app.go` wiring (`case "mcp-server"`). Route: `inline` | Commit: `3787302d1`
- [x] **T2** (S1): Add `mcp_config.json` to `internal/components/agenthooks/antigravity.go` + tests + `antigravity/orchestrator.md` note. Route: `inline` | Commit: `3787302d1`
- [x] **T3** (S2): Implement pre-delivery `git push` / `gh pr create` RDD guard in `internal/cli/antigravity_permissions_hook.go` + unit tests. Route: `inline` | Commit: `3787302d1`
- [x] **T4** (S1-S2): Verify Go tests, independent verifier (`601d3deec`), and native RDD review (`review-954cf48f4b6ef51f`, `8bdf8f2ce`, `approved`/`burned`). Route: `inline` | Commits: `601d3deec`, `8bdf8f2ce`
- [x] **T5** (S3): Implement `internal/antigravityprofile` store, presets, repo override resolution, and validation (TDD RED -> GREEN). Route: `inline`
- [x] **T6** (S4): Implement `gentle-ai profile <list|show|use|create>` in `internal/cli/profile.go`, wire in `internal/app/app.go`, and integrate per-lens resolution in `internal/cli/review_provider_runtime.go` (TDD RED -> GREEN). Route: `inline`
- [x] **T7** (S5): Expose `gentle_profile` in `internal/cli/mcp_server.go`, fix `capture-correction-plan` `--agent` injection, and update `dry_run_forecast` per-lens models (TDD RED -> GREEN). Route: `inline`
- [x] **T8** (S3-S5): Run Go tests, static guards, `gofmtcheck`, independent verifier (`9c35a09a7`), and native RDD review (`review-0b63dc8a959ce8ca`, `approved`/`burned`). Route: `inline` | Commits: `df4b8a8a8`, `9c35a09a7`
- [x] **T9** (S6): Implement `internal/design` workspace store and localhost HTTP canvas handler (TDD RED -> GREEN). Route: `inline`
- [x] **T10** (S7): Implement `gentle-ai design` CLI (`internal/cli/design.go`, `internal/app/app.go`) and `gentle_design` MCP tool (`internal/cli/mcp_server.go`) (TDD RED -> GREEN). Route: `inline`
- [x] **T11** (S8): Add Antigravity `doctor` checks (`tool:agy`, `antigravity:plugins`, `antigravity:agents`) in `internal/cli/doctor.go` and `agy` binary detection in `internal/agents/antigravity/adapter.go` (TDD RED -> GREEN). Route: `inline`
- [x] **T12** (S6-S8): Run Go tests, static guards, `gofmtcheck`, independent verifier (`d906001c7`), and native RDD review (`review-3367fe1c1d83dcef`, `approved`/`burned`). Route: `inline` | Commits: `7db6de773`, `d906001c7`

## Log

- **L1** (user verbatim): "ahora quiero que me des un plan para igualar a pi en gentle-ai" -> "empecemos por el orden que sugieres" -> Authorized Phase 1 (RDD MCP facade + pre-push guard).
- **L2** (verification): Verified `go test -count=1` on `agenthooks`, `antigravityrules`, `uninstall`, `assets`, `gofmtcheck`, and filtered `internal/cli` (`TestMCPServer*`, `TestAntigravityPermissionsHook*`, refusal ratchet & literal runtime guards). Built/installed `gentle-ai 5.1.0-antigravity.2`, synced `gentle-ai-hooks/mcp_config.json`, passed `agy plugin validate --strict` (`hooks 3 · mcpServers 1`), and verified live stdio JSON-RPC `initialize`/`tools/list`/`gentle_review`/`gentle_review_capture_group` forecast.
- **L3** (independent verification & hardening): Independent verifier (`odd-verifier`) identified 6 blockers (S1-B1 allowlist enforcement, S1-B2 `mode-status` extra-args rejection, S2-B1 relative `git -C` resolution, S2-B2 compound/quoted skip-flag bypass, S2-B3 env/path/global-flag git/gh bypass, S2-B4 quoted `; git push` false positive). Applied TDD RED -> GREEN correction batch (`601d3deec`) with regression probes, passed `go test` + `gofmtcheck` + static guards, and passed scoped verifier recheck (`S1: MET`, `S2: MET`).
- **L4** (native RDD review): Ran 3-lens RDD review (`review-954cf48f4b6ef51f`, `review-risk`/`review-readability`/`review-reliability`) via `gentle_review_capture_group`. `review-reliability` flagged `R3-1` (`RunMCPServer` ignoring unexpected args); submitted correction plan, applied TDD fix (`8bdf8f2ce`), passed targeted validator (`approved`), and burned authority via `acknowledge-approved` (`target_identity: sha256:dbe1ff6c32f624c5d72fcf827f37331b88bbde79160c12ede2b69d0707b1e246`). Reviewed boundary advances to `8bdf8f2ce`.
- **L5** (Phase 2 start): User confirmed "sigamos con todas las directivas". Starting Phase 2 (`S3`-`S5`: Antigravity profiles store, CLI, per-lens reviewer resolution, and `gentle_profile` MCP tool).
- **L6** (Phase 2 TDD): Completed T5 (`internal/antigravityprofile`), T6 (`internal/cli/profile.go`, `internal/app/app.go`, `internal/cli/review_provider_runtime.go`), and T7 (`gentle_profile` MCP tool + `capture-correction-plan` `--agent` fix + per-lens `dry_run_forecast`) with strict RED -> GREEN tests. Verified `go test -count=1 ./internal/antigravityprofile ./internal/gofmtcheck` and filtered `internal/cli` tests + refusal ratchet + literal runtime identity guards -> PASS.
- **L7** (Phase 2 independent verification & hardening): Independent verifier (`odd-verifier`) identified 9 blockers (`S3-B1..B3`, `S4-B1..B3`, `S5-B1..B3`). Applied TDD RED -> GREEN correction batch (fail-closed `ReadStore`/`List`, `SetActiveRepo` preserving overrides, `-cwd` & `show`/`use` flag validation, `reviewProviderAdapterForRepo` wired in `review_artifact.go` and `review_provider_role_capture.go`, strict `DisallowUnknownFields` + `ValidProfileName` in `gentle_profile`, repo-override top-level model in `costForecastResult`), passed `go test` + `gofmtcheck` + static guards, and passed scoped verifier recheck (`S3: MET`, `S4: MET`, `S5: MET`).
- **L8** (Phase 2 native RDD review): Ran 3-lens RDD review (`review-0b63dc8a959ce8ca`, `review-risk`/`review-readability`/`review-reliability`) via `gentle_review_capture_group`. Approved on first pass (`review-risk`: 0 findings) and burned authority via `acknowledge-approved` (`target_identity: sha256:03abbe95c70fd73fff34678f8512fcd497735b037f3cf7f6c28f2efdae2195a8`). Reviewed boundary advances to `9c35a09a7`. Starting Phase 3 (`S6`-`S8`).
- **L9** (Phase 3 TDD): Completed T9 (`internal/design`), T10 (`internal/cli/design.go`, `internal/app/app.go`, `gentle_design` MCP tool), and T11 (`internal/cli/doctor.go` `tool:agy`/`antigravity:plugins`/`antigravity:agents`, `internal/agents/antigravity/adapter.go` `lookPath("agy")`) with strict RED -> GREEN tests. Verified `go test -count=1 ./internal/agents/antigravity ./internal/design ./internal/gofmtcheck` and filtered `internal/cli` (`TestRunDesign*`, `TestMCPServer*`, `TestDoctor*`, `TestCheckAntigravity*`, refusal ratchet & literal runtime identity guards) -> PASS.
- **L10** (Phase 3 independent verification & hardening): Independent verifier (`odd-verifier`) identified 3 blockers (`S6-B1` symlink escape in `/p/<slug>/...`, `S6-B2` trailing JSON tokens on `POST /api/comments/<slug>`, `S8-B1` duplicate doctor checks on repeated `installed_agents`). Applied TDD RED -> GREEN correction batch, passed `go test` + `gofmtcheck` + static guards, and passed scoped verifier recheck (`S6: MET`, `S7: MET`, `S8: MET`).
- **L11** (Phase 3 native RDD review): Ran 3-lens RDD review (`review-3367fe1c1d83dcef`, `review-risk`/`review-readability`/`review-reliability`) via `gentle_review_capture_group`. Approved on first pass and burned authority via `acknowledge-approved` (`target_identity: sha256:8a88c495d9dc35a8e82a1f406b625ace810ac83434bac5e7044556563bd6c88e`). All 3 Pi-parity phases (S1-S8) complete and verified.
