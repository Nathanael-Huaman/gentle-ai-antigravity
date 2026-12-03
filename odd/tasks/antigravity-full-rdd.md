Objective: Add first-class native Antigravity (`antigravity` / `agy`) support for all gentle-ai features including RDD, hooks, and model routing.
Branch: feat/antigravity-full-rdd (origin: Nathanael-Huaman/gentle-ai-antigravity, upstream: Gentleman-Programming/gentle-ai)
Delivery Strategy: ask-on-risk | Test Runner: GOCACHE=/tmp/go-build-cache go test ./...

## Specs

- **S1 — Closed RDD Gate & Capability Manifest (`Risk: item 2 security, item 3 contracts`)**:
  - Admit `AgentAntigravity` in `internal/model/rdd.go` (`receiptDrivenDevelopmentAgents`), `internal/agents/capabilitymanifest/manifest.go` (`ContractReviewTransportV1` and `ContractImmutableReviewExecutorV1` advertised), `internal/reviewerprovider/runtimes.go` (`registeredRuntimeIdentities` in lexical order: `"antigravity"` first), `internal/reviewerprovider/capture_runtimes.go` (`CapturesInProcess`), `internal/cli/review_transport_capability.go`, and `contracts/review-integration/v2/schemas/consent-v3.schema.json` (+ SHA-256 lock in `review_provider_artifact_contract_test.go`).
  - Preserve `RefuterProbeIsolated(AgentAntigravity) == false` (`internal/reviewerprovider/contract.go`).
  - Update parity tests (`internal/model/rdd_test.go`, `internal/agents/capabilitymanifest/manifest_test.go`, `internal/cli/review_transport_*_test.go`).

- **S2 — In-Process Isolated `AntigravityAdapter` (`Risk: item 2 security/sandbox`)**:
  - Implement `internal/reviewerprovider/antigravity_adapter.go` (`AntigravityAdapter`, `NewAntigravityAdapter()`) running `agy -p <isolated prompt> --disable-slash-commands --output-format text` (with `--model` only if a valid CLI slug is set) in an empty temporary directory initialized with `git init -q` and `.agents/hooks.json` (`PreToolUse` `matcher: "*"` denying all tool calls).
  - Pass `TestAdapterMinimalityGuard` (`internal/reviewerprovider/adapter_minimality_guard_test.go`): no loops (`for`/`range`), no `json`/`parser`/`/internal/cli`/`/internal/reviewtransaction` imports, no lifecycle/prompt identifiers or forbidden literals (`GENTLE_AI_REVIEW_`, `subject_hash`, `--cwd`, `repository_context`, `len(prompt)`).
  - Wire `case model.AgentAntigravity: return reviewerprovider.NewAntigravityAdapter(), nil` in `internal/cli/review_provider_runtime.go` and pass any configured CLI review model.

- **S3 — Native `review-*` Agents for Antigravity (`Risk: item 3 contracts`)**:
  - Add embedded assets `review-risk.md`, `review-readability.md`, `review-reliability.md`, `review-resilience.md`, `review-refuter.md` under `internal/assets/antigravity/agents/` using only `name`, `description`, `model: {{ANTIGRAVITY_MODEL}}` frontmatter.
  - Expand `NativeAgentManifest[model.AgentAntigravity]` (`internal/components/reviewassets/install.go`) and extend `RenderReviewerAsset` (`internal/components/reviewassets/render.go`) to render `antigravity/agents/` with `ClaudeReviewerPrompt` (tool-free/parent-owned prompt).
  - Update `antigravity_judgment_test.go`, `rdd_agents_test.go`, `antigravity_native_agents_test.go`, `rdd_agents_install_test.go`, `run_component_paths_test.go`.

- **S4 — RDD Orchestrator, Routing & `review-ledger-contract.md` (`Risk: item 3 contracts`)**:
  - Update `internal/assets/skills/_shared/review-ledger-contract.md` prose (`:45`, `:63`) to list `Antigravity` alongside `Claude Code, Codex, OpenCode, and Pi` (without literal `--agent antigravity` to satisfy `TestEmbeddedAssetsBindNoLiteralRuntimeIdentity`).
  - Verify `internal/components/agentguidance/orchestrator.go`, `routing.go`, `antigravityrules/render.go` (`MaxRuleFileBytes = 24000`, `AlwaysOnBudgetBytes = 54000`), and `internal/components/reviewassets/contract.go` render full RDD contracts cleanly for Antigravity.

- **S5 — Native Antigravity Hooks (`skill-registry`, `review stop-hook`, `permissions` `PreToolUse`) (`Risk: item 2 security, item 4 concurrency`)**:
  - Never modify `gentle-ai-engram/hooks.json` (byte-verified by `engram/inject.go`). Install Antigravity hooks into a separate managed plugin `~/.gemini/config/plugins/gentle-ai-hooks/` (`plugin.json` + `hooks.json`) under `acquireAntigravityCoordinationLock`:
    - `SessionStart`: `gentle-ai skill-registry refresh --quiet --no-gitignore --cwd "$PWD"` (emitting `{}` safely) and `gentle-ai review stop-hook --agent antigravity`.
    - `Stop`: `gentle-ai review stop-hook --agent antigravity` (extend `internal/cli/review_stop_hook.go` to accept `"antigravity"`, parse camelCase `conversationId`/`hookEventName`/`continuationActive`, and output `{"decision":"continue","reason":...}` or `{}`).
    - `PreToolUse`: `gentle-ai review permissions-hook` or `gentle-ai hook antigravity-permissions` (Go-native stdin/stdout `PreToolUse` hook denying `.env`, `.env.*`, `~/.ssh/**`, credentials, `rm -rf /` or `~` for parity with Claude `permissions.deny`).
  - Wire backup targets, workspace scope handling, and uninstall cleanup (`internal/cli/run.go`, `internal/cli/sync.go`, `internal/components/uninstall/service.go`).

- **S6 — Antigravity Model Assignments, Build & Binary Install (`Risk: item 5 delivery/environment`)**:
  - Extend `AntigravityModelRoles` (`internal/model/antigravity_model.go`) and presets to cover RDD/ODD roles (`odd-explorer`, `odd-worker`, `odd-verify`, `jd-judge-a`, `jd-judge-b`, `jd-fix-agent`, `review-risk`, `review-readability`, `review-reliability`, `review-resilience`, `review-refuter`) plus optional CLI slug `antigravity_review_model` for `agy -p --model` in `state.json` / `AntigravityAdapter`.
  - Update `internal/tui/screens/antigravity_model_picker.go` labels/descriptions and tests (`antigravity_model_test.go`, `antigravity_model_picker_test.go`).
  - Run full `go test ./...`, build `gentle-ai`, install binary (replacing/shadowing cleanly), run `gentle-ai sync` / verify `agy` live behavior, and push `feat/antigravity-full-rdd` when authorized.

## Tasks

- [x] **T1** (S1): Unlock `AgentAntigravity` in `model/rdd.go`, `capabilitymanifest`, `reviewerprovider/runtimes.go`, `capture_runtimes.go`, `review_transport_capability.go`, `consent-v3.schema.json`, and parity tests. Route: `inline` | Commit: `f269c0b9b`
- [x] **T2** (S2): Implement `AntigravityAdapter` (`reviewerprovider/antigravity_adapter.go`) + AST guard registration + `review_provider_runtime.go` wiring + unit tests. Route: `inline` | Commit: `f269c0b9b`
- [x] **T3** (S3, S4): Add `antigravity/agents/review-*.md`, extend `reviewassets` manifest/renderer + `review-ledger-contract.md`, verify `agentguidance` & `antigravityrules` budgets/tests. Route: `inline` | Commit: `f269c0b9b`
- [x] **T4** (S5): Implement Antigravity hooks (`skill-registry`, `review stop-hook --agent antigravity` camelCase/continue, `PreToolUse` sensitive-path permissions hook, `gentle-ai-hooks` plugin installer/backup/uninstall) + tests. Route: `inline` | Commit: `08da05b26`
- [x] **T5** (S6): Extend `AntigravityModelRoles` + TUI picker + optional `antigravity_review_model` wiring + tests. Route: `inline` | Commit: `08da05b26`
- [x] **T6** (S1-S6): Verifier remediation (`MergeAgents` preservation, permissions hook hardening, unit tests), Antigravity rule-description/sandbox-bypass refinement, local binary install (`~/.local/bin/gentle-ai`), and live `sync`/RDD checks. Route: `delegated verifier + inline build` | Commit: `2c1bda056`, `cbfc77320`

## Log

- **L1** (user verbatim): "Necesito que https://github.com/Gentleman-Programming/gentle-ai sea compatible con este entorno con todas sus funciones incluso las capadas por rdd" -> "hagamos el fork" -> Authorized creating `Nathanael-Huaman/gentle-ai-antigravity` from `Gentleman-Programming/gentle-ai` and cloning at `/Users/xrigelv2/Desktop/oddAntigravity/gentle-ai`.
- **L2** (probe evidence): Verified `agy 1.5.23` `-p --disable-slash-commands --output-format text` inside a `git init` empty temp dir with `.agents/hooks.json` `PreToolUse` `matcher: "*"` deny-all blocks all tools and outputs raw `reviewer/v1` JSON cleanly; `-p` requires prompt as flag argument (`-p <prompt>`, `ARG_MAX=1048576` > `ApprovedRuntimeContextBudget=204800`); `--model` requires CLI slug (e.g. `gemini-4-hydrogen-medium`), rejecting tier names like `pro`.
- **L3** (verification): Independent verifier checked S1-S6 (`PASS` S1-S5; reported `MergeAgents` omitting `AntigravityReviewModel`, test gaps, and minor permissions hook edge cases in S6). Fixed all items and re-ran `go test -count=1` on `model`, `state`, `agenthooks`, `reviewerprovider`, `reviewassets`, `antigravityrules`, `uninstall`, `tui/...`, `gofmtcheck`, and targeted `internal/cli` Antigravity/contract tests (`PASS`).
- **L4** (live sessions & release): Audited live `agy` sessions confirming `PreToolUse` `.env` denials (`read_file` & `run_command`), `SessionStart`/`Stop` hooks, and end-to-end RDD review (`review-risk`, `review-readability`, `review-reliability` via isolated `agy -p` -> `consent/v3` -> `approved` -> `acknowledge-approved`). Refined `antigravityrules` `describe()` and sandbox-retry instructions (`cbfc77320`).
