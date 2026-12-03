package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gentleman-programming/gentle-ai/v5/internal/antigravityprofile"
)

func TestRunProfileListShowCreateUse(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// 1. list --json shows built-in presets with active=default
	var listOut bytes.Buffer
	if err := RunProfile([]string{"list", "--json"}, &listOut); err != nil {
		t.Fatalf("RunProfile(list) error = %v", err)
	}
	var listed struct {
		Active   string                       `json:"active"`
		Profiles []antigravityprofile.Profile `json:"profiles"`
	}
	if err := json.Unmarshal(listOut.Bytes(), &listed); err != nil {
		t.Fatalf("decode list JSON: %v\nraw: %s", err, listOut.String())
	}
	if listed.Active != "default" || len(listed.Profiles) < 4 {
		t.Fatalf("unexpected list result: %+v", listed)
	}

	// 2. create custom profile with per-lens review models and tiers
	var createOut bytes.Buffer
	err := RunProfile([]string{
		"create", "audit-pro",
		"--from", "performance",
		"--description", "Pro for risk, flash for readability",
		"--review-model", "risk=gemini-2.5-pro",
		"--review-model", "default=gemini-2.5-flash",
		"--tier", "jd-fix-agent=flash",
		"--json",
	}, &createOut)
	if err != nil {
		t.Fatalf("RunProfile(create) error = %v", err)
	}

	// 3. use --scope global
	var useOut bytes.Buffer
	if err := RunProfile([]string{"use", "audit-pro", "--scope", "global", "--json"}, &useOut); err != nil {
		t.Fatalf("RunProfile(use global) error = %v", err)
	}

	// 4. show --json reflects active global profile
	var showOut bytes.Buffer
	if err := RunProfile([]string{"show", "--json"}, &showOut); err != nil {
		t.Fatalf("RunProfile(show) error = %v", err)
	}
	var shown antigravityprofile.ResolvedProfile
	if err := json.Unmarshal(showOut.Bytes(), &shown); err != nil {
		t.Fatalf("decode show JSON: %v", err)
	}
	if shown.Profile.Name != "audit-pro" || shown.Profile.ReviewModelFor("risk") != "gemini-2.5-pro" || shown.Profile.ReviewModelFor("readability") != "gemini-2.5-flash" {
		t.Fatalf("unexpected shown profile: %+v", shown)
	}

	// 5. use --scope repo overrides only that repo
	var repoUseOut bytes.Buffer
	if err := RunProfile([]string{"use", "economy", "--scope", "repo", "--cwd", repo, "--json"}, &repoUseOut); err != nil {
		t.Fatalf("RunProfile(use repo) error = %v", err)
	}
	var repoShowOut bytes.Buffer
	if err := RunProfile([]string{"show", "--cwd", repo, "--json"}, &repoShowOut); err != nil {
		t.Fatalf("RunProfile(show repo) error = %v", err)
	}
	var repoShown antigravityprofile.ResolvedProfile
	if err := json.Unmarshal(repoShowOut.Bytes(), &repoShown); err != nil {
		t.Fatalf("decode repo show JSON: %v", err)
	}
	if repoShown.Profile.Name != "economy" || repoShown.Source != antigravityprofile.SourceRepoOverride {
		t.Fatalf("unexpected repo resolved profile: %+v", repoShown)
	}
}

func TestRunProfileValidationAndHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	var helpOut bytes.Buffer
	if err := RunProfile([]string{"--help"}, &helpOut); err != nil {
		t.Fatalf("RunProfile(--help) error = %v", err)
	}
	if !strings.Contains(helpOut.String(), "gentle-ai profile") {
		t.Fatalf("unexpected help output: %q", helpOut.String())
	}

	for _, args := range [][]string{
		{},
		{"unknown"},
		{"use"},
		{"use", "missing-profile"},
		{"use", "default", "--scope", "invalid"},
		{"create", "BadName"},
		{"create", "ok-name", "--review-model", "risk=pro"},
		{"create", "ok-name", "--review-model", "malformed"},
		{"create", "ok-name", "--tier", "risk=ultra"},
	} {
		var out bytes.Buffer
		if err := RunProfile(args, &out); err == nil {
			t.Fatalf("RunProfile(%v) = nil, want error", args)
		}
	}
}
