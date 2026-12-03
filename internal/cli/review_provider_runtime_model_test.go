package cli

import (
	"os"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/antigravityprofile"
	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
	"github.com/gentleman-programming/gentle-ai/v5/internal/reviewerprovider"
	"github.com/gentleman-programming/gentle-ai/v5/internal/state"
)

func TestClaudeReviewAdapterUsesSavedModelForEachNativeRole(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	roles := []struct{ role, lens, model, effort string }{
		{reviewProviderRoleLens, "review-risk", "opus", "low"},
		{reviewProviderRoleLens, "review-readability", "haiku", ""},
		{reviewProviderRoleLens, "review-reliability", "sonnet", "high"},
		{reviewProviderRoleLens, "review-resilience", "fable", "xhigh"},
		{reviewProviderRoleRefuter, "", "opus", "medium"},
		{reviewProviderRoleTargetedValidator, "", "opus", "medium"},
	}
	keys := []string{"risk", "readability", "reliability", "resilience", "refuter", "validator"}
	persisted := state.InstallState{ClaudePhaseAssignments: make(map[string]state.ClaudePhaseAssignmentState)}
	for i, key := range keys {
		persisted.ClaudePhaseAssignments[key] = state.ClaudePhaseAssignmentState{Model: roles[i].model, Effort: roles[i].effort}
	}
	if err := state.Write(home, persisted); err != nil {
		t.Fatal(err)
	}
	loaded, err := state.Read(home)
	if err != nil {
		t.Fatal(err)
	}
	for i, key := range keys {
		if loaded.ClaudePhaseAssignments[key].Model != roles[i].model {
			t.Fatalf("persisted role %s was lost", key)
		}
		adapter, err := reviewProviderAdapter(roles[i].role, model.AgentClaudeCode, roles[i].lens)
		if err != nil {
			t.Fatal(err)
		}
		claude := adapter.(*reviewerprovider.ClaudeAdapter)
		if claude.Model != model.ClaudeModelAlias(roles[i].model) || claude.Effort != model.ClaudeEffort(roles[i].effort) {
			t.Errorf("%s selected model=%q effort=%q, want model=%q effort=%q", key, claude.Model, claude.Effort, roles[i].model, roles[i].effort)
		}
	}
}

func TestClaudeReviewAdapterMissingAndInvalidAssignmentsUseNativeDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, persisted := range []state.InstallState{
		{},
		{ClaudePhaseAssignments: map[string]state.ClaudePhaseAssignmentState{"risk": {Model: "invalid"}}},
		{ClaudePhaseAssignments: map[string]state.ClaudePhaseAssignmentState{"risk": {Model: "opus", Effort: "invalid"}}},
		{ClaudePhaseAssignments: map[string]state.ClaudePhaseAssignmentState{"risk": {Model: "haiku", Effort: "low"}}},
		{ClaudeModelAssignments: map[string]string{"risk": "invalid"}},
	} {
		if err := state.Write(home, persisted); err != nil {
			t.Fatal(err)
		}
		adapter, err := reviewProviderAdapter(reviewProviderRoleLens, model.AgentClaudeCode, "review-risk")
		if err != nil {
			t.Fatal(err)
		}
		claude := adapter.(*reviewerprovider.ClaudeAdapter)
		if claude.Model != "" || claude.Effort != model.ClaudeEffortDefault {
			t.Errorf("invalid or absent assignment selected model=%q effort=%q", claude.Model, claude.Effort)
		}
	}
	if err := state.Write(home, state.InstallState{ClaudeModelAssignments: map[string]string{"refuter": "sonnet"}}); err != nil {
		t.Fatal(err)
	}
	adapter, err := reviewProviderAdapter(reviewProviderRoleRefuter, model.AgentClaudeCode)
	if err != nil || adapter.(*reviewerprovider.ClaudeAdapter).Model != model.ClaudeModelSonnet || adapter.(*reviewerprovider.ClaudeAdapter).Effort != model.ClaudeEffortDefault {
		t.Fatalf("legacy assignment = %v, %v", adapter, err)
	}
	if err := state.Write(home, state.InstallState{
		ClaudePhaseAssignments: map[string]state.ClaudePhaseAssignmentState{"refuter": {Model: "invalid"}},
		ClaudeModelAssignments: map[string]string{"refuter": "sonnet"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := savedClaudeReviewAssignment("refuter"); got != (model.ClaudePhaseAssignment{Model: model.ClaudeModelSonnet}) {
		t.Fatalf("invalid phase assignment should preserve valid legacy fallback with default effort, got %+v", got)
	}
	if err := state.Write(home, state.InstallState{
		ClaudePhaseAssignments: map[string]state.ClaudePhaseAssignmentState{"refuter": {Model: "opus", Effort: "invalid"}},
		ClaudeModelAssignments: map[string]string{"refuter": "sonnet"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := savedClaudeReviewAssignment("refuter"); got != (model.ClaudePhaseAssignment{Model: model.ClaudeModelSonnet}) {
		t.Fatalf("invalid effort should preserve valid legacy fallback with default effort, got %+v", got)
	}
	if err := state.Write(home, state.InstallState{
		ClaudePhaseAssignments: map[string]state.ClaudePhaseAssignmentState{"refuter": {Model: "opus", Effort: "high"}},
		ClaudeModelAssignments: map[string]string{"refuter": "sonnet"},
	}); err != nil {
		t.Fatal(err)
	}
	adapter, err = reviewProviderAdapter(reviewProviderRoleRefuter, model.AgentClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if got := adapter.(*reviewerprovider.ClaudeAdapter).Model; got != model.ClaudeModelOpus {
		t.Fatalf("valid model+effort selected %q, want opus", got)
	}
	if err := os.WriteFile(state.Path(home), []byte("invalid JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := savedClaudeReviewAssignment("refuter"); got != (model.ClaudePhaseAssignment{}) {
		t.Fatalf("invalid persisted state selected %+v", got)
	}
}

func TestAntigravityReviewAdapterUsesSavedCLIModelSlugOnlyWhenValid(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if err := state.Write(home, state.InstallState{AntigravityReviewModel: "gemini-4-hydrogen-medium"}); err != nil {
		t.Fatal(err)
	}
	adapter, err := reviewProviderAdapter(reviewProviderRoleLens, model.AgentAntigravity, "review-risk")
	if err != nil {
		t.Fatal(err)
	}
	agyAdapter := adapter.(*reviewerprovider.AntigravityAdapter)
	if agyAdapter.Model != "gemini-4-hydrogen-medium" {
		t.Fatalf("AntigravityAdapter.Model = %q, want %q", agyAdapter.Model, "gemini-4-hydrogen-medium")
	}

	if err := state.Write(home, state.InstallState{AntigravityReviewModel: "pro"}); err != nil {
		t.Fatal(err)
	}
	adapter, err = reviewProviderAdapter(reviewProviderRoleLens, model.AgentAntigravity, "review-risk")
	if err != nil {
		t.Fatal(err)
	}
	agyAdapter = adapter.(*reviewerprovider.AntigravityAdapter)
	if agyAdapter.Model != "" {
		t.Fatalf("tier name persisted in AntigravityReviewModel should fall back to empty slug, got %q", agyAdapter.Model)
	}
}

func TestAntigravityReviewAdapterUsesActiveProfilePerLensModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if err := state.Write(home, state.InstallState{AntigravityReviewModel: "legacy-fallback-model"}); err != nil {
		t.Fatal(err)
	}
	if err := antigravityprofile.UpsertGlobal(home, antigravityprofile.Profile{
		Name: "per-lens",
		ReviewModels: map[string]string{
			"default":     "gemini-2.5-flash",
			"risk":        "gemini-2.5-pro",
			"reliability": "gemini-4-hydrogen-high",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := antigravityprofile.SetActiveGlobal(home, "per-lens"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		role string
		lens string
		want string
	}{
		{reviewProviderRoleLens, "review-risk", "gemini-2.5-pro"},
		{reviewProviderRoleLens, "review-reliability", "gemini-4-hydrogen-high"},
		{reviewProviderRoleLens, "review-readability", "gemini-2.5-flash"},
		{reviewProviderRoleRefuter, "", "gemini-2.5-flash"},
	}
	for _, tc := range cases {
		adapter, err := reviewProviderAdapter(tc.role, model.AgentAntigravity, tc.lens)
		if err != nil {
			t.Fatalf("reviewProviderAdapter(%s, %s) error = %v", tc.role, tc.lens, err)
		}
		got := adapter.(*reviewerprovider.AntigravityAdapter).Model
		if got != tc.want {
			t.Errorf("role=%s lens=%s model=%q, want %q", tc.role, tc.lens, got, tc.want)
		}
	}
}

func TestReviewProviderAdapterAntigravityUsesRepoOverride(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if err := antigravityprofile.WriteRepoOverride(repo, antigravityprofile.RepoOverride{
		Profile:      "default",
		ReviewModels: map[string]string{"risk": "gemini-2.5-pro"},
	}); err != nil {
		t.Fatal(err)
	}
	adapter, err := reviewProviderAdapterForRepo(repo, reviewProviderRoleLens, model.AgentAntigravity, "review-risk")
	if err != nil {
		t.Fatalf("reviewProviderAdapterForRepo() error = %v", err)
	}
	agy, ok := adapter.(*reviewerprovider.AntigravityAdapter)
	if !ok {
		t.Fatalf("adapter type = %T, want *reviewerprovider.AntigravityAdapter", adapter)
	}
	if agy.Model != "gemini-2.5-pro" {
		t.Fatalf("agy.Model = %q, want %q from repo override", agy.Model, "gemini-2.5-pro")
	}
}
