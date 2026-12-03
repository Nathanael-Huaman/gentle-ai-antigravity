package antigravityprofile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

func TestResolveDefaultsWithoutFiles(t *testing.T) {
	home := t.TempDir()
	res, err := Resolve(home, "")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if res.Profile.Name != DefaultProfileName {
		t.Fatalf("Profile.Name = %q, want %q", res.Profile.Name, DefaultProfileName)
	}
	if res.Source != SourceBuiltin {
		t.Fatalf("Source = %q, want %q", res.Source, SourceBuiltin)
	}
	if got := res.Profile.ModelTiers["risk"]; got != model.AntigravityModelInherit {
		t.Fatalf("default risk tier = %q, want inherit", got)
	}
	if got := res.Profile.ReviewModelFor("risk"); got != "" {
		t.Fatalf("default ReviewModelFor(risk) = %q, want empty", got)
	}
}

func TestSaveUseAndListProfiles(t *testing.T) {
	home := t.TempDir()

	custom := Profile{
		Name:        "security-heavy",
		Description: "Pro model for risk lens, flash for others",
		Persona:     "gentleman",
		Rigor: RigorConfig{
			StrictTDD:      true,
			VerifyHighRisk: true,
			AutoRDDAssess:  true,
		},
		ModelTiers: model.AntigravityModelPresetPerformance(),
		ReviewModels: map[string]string{
			"default": "gemini-2.5-flash",
			"risk":    "gemini-2.5-pro",
		},
	}

	if err := UpsertGlobal(home, custom); err != nil {
		t.Fatalf("UpsertGlobal() error = %v", err)
	}
	if err := SetActiveGlobal(home, "security-heavy"); err != nil {
		t.Fatalf("SetActiveGlobal() error = %v", err)
	}

	res, err := Resolve(home, "")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if res.Profile.Name != "security-heavy" || res.Source != SourceGlobal {
		t.Fatalf("unexpected resolved profile: %+v", res)
	}
	if got := res.Profile.ReviewModelFor("risk"); got != "gemini-2.5-pro" {
		t.Fatalf("ReviewModelFor(risk) = %q, want gemini-2.5-pro", got)
	}
	if got := res.Profile.ReviewModelFor("readability"); got != "gemini-2.5-flash" {
		t.Fatalf("ReviewModelFor(readability) = %q, want gemini-2.5-flash (fallback to default)", got)
	}

	listed, active, err := List(home, "")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if active != "security-heavy" {
		t.Fatalf("active = %q, want security-heavy", active)
	}
	found := false
	for _, p := range listed {
		if p.Name == "security-heavy" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected custom profile in List(), got %+v", listed)
	}
}

func TestRepoOverrideLayersOnGlobalProfile(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()

	if err := SetActiveGlobal(home, "performance"); err != nil {
		t.Fatalf("SetActiveGlobal() error = %v", err)
	}
	if err := WriteRepoOverride(repo, RepoOverride{
		Profile: "economy",
		ReviewModels: map[string]string{
			"risk": "gemini-2.5-pro",
		},
	}); err != nil {
		t.Fatalf("WriteRepoOverride() error = %v", err)
	}

	res, err := Resolve(home, repo)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if res.Source != SourceRepoOverride {
		t.Fatalf("Source = %q, want %q", res.Source, SourceRepoOverride)
	}
	if res.Profile.Name != "economy" {
		t.Fatalf("Profile.Name = %q, want economy", res.Profile.Name)
	}
	if got := res.Profile.ModelTiers["jd-fix-agent"]; got != model.AntigravityModelFlashLite {
		t.Fatalf("economy jd-fix-agent tier = %q, want flash_lite", got)
	}
	if got := res.Profile.ReviewModelFor("risk"); got != "gemini-2.5-pro" {
		t.Fatalf("repo override ReviewModelFor(risk) = %q, want gemini-2.5-pro", got)
	}
}

func TestValidationRejectsInvalidProfilesAndCorruptFiles(t *testing.T) {
	home := t.TempDir()

	cases := []struct {
		name    string
		profile Profile
	}{
		{
			name:    "empty name",
			profile: Profile{Name: ""},
		},
		{
			name:    "uppercase name",
			profile: Profile{Name: "BadName"},
		},
		{
			name:    "invalid model tier",
			profile: Profile{Name: "bad-tier", ModelTiers: map[string]model.AntigravityModelTier{"risk": "ultra"}},
		},
		{
			name:    "invalid review model tier alias",
			profile: Profile{Name: "bad-slug", ReviewModels: map[string]string{"risk": "pro"}},
		},
		{
			name:    "invalid review model flag injection",
			profile: Profile{Name: "bad-flag", ReviewModels: map[string]string{"risk": "--evil"}},
		},
		{
			name:    "unknown review model role key",
			profile: Profile{Name: "bad-role", ReviewModels: map[string]string{"unknown-lens": "gemini-2.5-pro"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := UpsertGlobal(home, tc.profile); err == nil {
				t.Fatalf("UpsertGlobal(%s) = nil, want validation error", tc.name)
			}
		})
	}

	if err := SetActiveGlobal(home, "nonexistent"); err == nil {
		t.Fatal("SetActiveGlobal(nonexistent) = nil, want error")
	}

	repo := t.TempDir()
	overridePath := RepoOverridePath(repo)
	if err := os.MkdirAll(filepath.Dir(overridePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overridePath, []byte(`{"profile":"does-not-exist"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(home, repo); err == nil || !strings.Contains(err.Error(), "does-not-exist") {
		t.Fatalf("expected unknown repo profile error, got %v", err)
	}
}

func TestListReturnsErrorOnCorruptRepoOverride(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	ovPath := RepoOverridePath(repo)
	if err := os.MkdirAll(filepath.Dir(ovPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ovPath, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := List(home, repo); err == nil {
		t.Fatal("List() with corrupt repo override = nil error, want error")
	}
}

func TestReadStoreRejectsInvalidHandEditedProfile(t *testing.T) {
	home := t.TempDir()
	stPath := GlobalStorePath(home)
	if err := os.MkdirAll(filepath.Dir(stPath), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{
		"schema": "gentle-ai.antigravity-profiles/v1",
		"active": "hand-edited",
		"profiles": {
			"hand-edited": {
				"name": "hand-edited",
				"model_tiers": {"bogus_role": "ultra"},
				"review_models": {"bogus_lens": "invalid slug!"}
			}
		}
	}`
	if err := os.WriteFile(stPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(home, ""); err == nil {
		t.Fatal("Resolve() with invalid hand-edited global store = nil error, want error")
	}
}
