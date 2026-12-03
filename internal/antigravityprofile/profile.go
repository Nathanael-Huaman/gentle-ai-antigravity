package antigravityprofile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

const (
	StoreSchema        = "gentle-ai.antigravity-profiles/v1"
	DefaultProfileName = "default"

	SourceBuiltin      = "builtin"
	SourceGlobal       = "global"
	SourceRepoOverride = "repo-override"
)

// ValidReviewModelRoles enumerates the accepted keys in Profile.ReviewModels.
var ValidReviewModelRoles = []string{
	"default",
	"risk",
	"readability",
	"reliability",
	"resilience",
	"refuter",
	"validator",
}

// RigorConfig captures opt-in methodology/rigor defaults associated with a profile.
type RigorConfig struct {
	StrictTDD      bool `json:"strict_tdd"`
	VerifyHighRisk bool `json:"verify_high_risk"`
	AutoRDDAssess  bool `json:"auto_rdd_assess"`
}

// Profile defines a named Antigravity execution/review configuration.
type Profile struct {
	Name         string                               `json:"name"`
	Description  string                               `json:"description,omitempty"`
	Persona      string                               `json:"persona,omitempty"`
	Rigor        RigorConfig                          `json:"rigor"`
	ModelTiers   map[string]model.AntigravityModelTier `json:"model_tiers,omitempty"`
	ReviewModels map[string]string                    `json:"review_models,omitempty"`
	Builtin      bool                                 `json:"builtin,omitempty"`
}

// Store is persisted at ~/.gentle-ai/antigravity-profiles.json.
type Store struct {
	Schema   string             `json:"schema"`
	Active   string             `json:"active"`
	Profiles map[string]Profile `json:"profiles"`
}

// RepoOverride is persisted at <repo>/.agents/gentle-ai/profile.json.
type RepoOverride struct {
	Profile      string                               `json:"profile,omitempty"`
	Persona      string                               `json:"persona,omitempty"`
	Rigor        *RigorConfig                         `json:"rigor,omitempty"`
	ModelTiers   map[string]model.AntigravityModelTier `json:"model_tiers,omitempty"`
	ReviewModels map[string]string                    `json:"review_models,omitempty"`
}

// ResolvedProfile is the effective profile for a (homeDir, repoDir) pair.
type ResolvedProfile struct {
	Profile      Profile `json:"profile"`
	Source       string  `json:"source"`
	GlobalPath   string  `json:"global_path,omitempty"`
	OverridePath string  `json:"override_path,omitempty"`
}

// GlobalStorePath returns ~/.gentle-ai/antigravity-profiles.json.
func GlobalStorePath(homeDir string) string {
	return filepath.Join(homeDir, ".gentle-ai", "antigravity-profiles.json")
}

// RepoOverridePath returns <repo>/.agents/gentle-ai/profile.json.
func RepoOverridePath(repoDir string) string {
	return filepath.Join(repoDir, ".agents", "gentle-ai", "profile.json")
}

// BuiltinProfiles returns a fresh copy of the built-in Antigravity profiles.
func BuiltinProfiles() map[string]Profile {
	return map[string]Profile{
		"default": {
			Name:        "default",
			Description: "Balanced default — inherit session model for subagents and reviewer lenses",
			Persona:     "gentleman",
			Rigor: RigorConfig{
				StrictTDD:      true,
				VerifyHighRisk: true,
			},
			ModelTiers:   model.AntigravityModelPresetInherit(),
			ReviewModels: map[string]string{},
			Builtin:      true,
		},
		"performance": {
			Name:        "performance",
			Description: "High-capability pro tier for all subagent judges and fixers",
			Persona:     "gentleman",
			Rigor: RigorConfig{
				StrictTDD:      true,
				VerifyHighRisk: true,
			},
			ModelTiers:   model.AntigravityModelPresetPerformance(),
			ReviewModels: map[string]string{},
			Builtin:      true,
		},
		"economy": {
			Name:        "economy",
			Description: "Cost-efficient flash/flash_lite tiers for subagent judges and fixers",
			Persona:     "gentleman",
			Rigor: RigorConfig{
				StrictTDD:      true,
				VerifyHighRisk: true,
			},
			ModelTiers:   model.AntigravityModelPresetEconomy(),
			ReviewModels: map[string]string{},
			Builtin:      true,
		},
		"strict": {
			Name:        "strict",
			Description: "Maximum rigor — pro tiers, strict TDD, independent verification, and automatic RDD assess",
			Persona:     "gentleman",
			Rigor: RigorConfig{
				StrictTDD:      true,
				VerifyHighRisk: true,
				AutoRDDAssess:  true,
			},
			ModelTiers:   model.AntigravityModelPresetPerformance(),
			ReviewModels: map[string]string{},
			Builtin:      true,
		},
	}
}

// ValidProfileName checks whether name is a safe lowercase profile identifier.
func ValidProfileName(name string) bool {
	if len(name) == 0 || len(name) > 48 {
		return false
	}
	for i, c := range name {
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !(isLower || isDigit) {
			return false
		}
		if !(isLower || isDigit || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Validate checks profile name, model tiers, and review model CLI slugs.
func (p Profile) Validate() error {
	if !ValidProfileName(p.Name) {
		return fmt.Errorf("invalid profile name %q (must match ^[a-z0-9][a-z0-9_-]{0,47}$)", p.Name)
	}
	if err := validateModelTiers(p.ModelTiers); err != nil {
		return err
	}
	return validateReviewModels(p.ReviewModels)
}

// ReviewModelFor resolves the CLI model slug for a reviewer role key
// (risk, readability, reliability, resilience, refuter, validator),
// falling back to the profile's "default" review model or empty string.
func (p Profile) ReviewModelFor(roleKey string) string {
	key := strings.TrimPrefix(strings.TrimSpace(roleKey), "review-")
	if key != "" {
		if slug := strings.TrimSpace(p.ReviewModels[key]); slug != "" && model.ValidAntigravityReviewModel(slug) {
			return slug
		}
	}
	if slug := strings.TrimSpace(p.ReviewModels["default"]); slug != "" && model.ValidAntigravityReviewModel(slug) {
		return slug
	}
	return ""
}

// ReadStore loads ~/.gentle-ai/antigravity-profiles.json, returning an empty
// default store when the file does not exist yet.
func ReadStore(homeDir string) (Store, bool, error) {
	path := GlobalStorePath(homeDir)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Store{
				Schema:   StoreSchema,
				Active:   DefaultProfileName,
				Profiles: map[string]Profile{},
			}, false, nil
		}
		return Store{}, false, fmt.Errorf("read antigravity profiles store %s: %w", path, err)
	}
	var st Store
	if err := json.Unmarshal(data, &st); err != nil {
		return Store{}, false, fmt.Errorf("parse antigravity profiles store %s: %w", path, err)
	}
	if st.Schema == "" {
		st.Schema = StoreSchema
	}
	if st.Active == "" {
		st.Active = DefaultProfileName
	}
	if st.Profiles == nil {
		st.Profiles = map[string]Profile{}
	}
	for name, p := range st.Profiles {
		if p.Name == "" {
			p.Name = name
		}
		if err := p.Validate(); err != nil {
			return Store{}, false, fmt.Errorf("validate antigravity profiles store %s: %w", path, err)
		}
		st.Profiles[name] = p
	}
	return st, true, nil
}

// WriteStore persists the global profiles store atomically.
func WriteStore(homeDir string, st Store) error {
	if st.Schema == "" {
		st.Schema = StoreSchema
	}
	if st.Active == "" {
		st.Active = DefaultProfileName
	}
	if st.Profiles == nil {
		st.Profiles = map[string]Profile{}
	}
	for name, p := range st.Profiles {
		if p.Name == "" {
			p.Name = name
		}
		if err := p.Validate(); err != nil {
			return err
		}
		st.Profiles[name] = p
	}
	return writeJSONAtomic(GlobalStorePath(homeDir), st)
}

// UpsertGlobal validates and saves a custom profile to the global store.
func UpsertGlobal(homeDir string, p Profile) error {
	p.Builtin = false
	if err := p.Validate(); err != nil {
		return err
	}
	st, _, err := ReadStore(homeDir)
	if err != nil {
		return err
	}
	st.Profiles[p.Name] = cloneProfile(p)
	return WriteStore(homeDir, st)
}

// SetActiveGlobal sets the active global profile after verifying it exists
// (either built-in or custom).
func SetActiveGlobal(homeDir, name string) error {
	trimmed := strings.TrimSpace(name)
	if !ValidProfileName(trimmed) {
		return fmt.Errorf("invalid profile name %q", name)
	}
	st, _, err := ReadStore(homeDir)
	if err != nil {
		return err
	}
	catalog := mergeCatalog(st)
	if _, ok := catalog[trimmed]; !ok {
		return fmt.Errorf("profile %q not found", trimmed)
	}
	st.Active = trimmed
	return WriteStore(homeDir, st)
}

// WriteRepoOverride writes <repo>/.agents/gentle-ai/profile.json atomically.
func WriteRepoOverride(repoDir string, ov RepoOverride) error {
	if strings.TrimSpace(ov.Profile) != "" && !ValidProfileName(strings.TrimSpace(ov.Profile)) {
		return fmt.Errorf("invalid profile name %q", ov.Profile)
	}
	if err := validateModelTiers(ov.ModelTiers); err != nil {
		return err
	}
	if err := validateReviewModels(ov.ReviewModels); err != nil {
		return err
	}
	return writeJSONAtomic(RepoOverridePath(repoDir), ov)
}

// SetActiveRepo updates only the `profile` field of <repo>/.agents/gentle-ai/profile.json,
// preserving any existing field overrides (persona, rigor, model_tiers, review_models).
func SetActiveRepo(repoDir, name string) error {
	trimmed := strings.TrimSpace(name)
	if !ValidProfileName(trimmed) {
		return fmt.Errorf("invalid profile name %q", name)
	}
	overridePath := RepoOverridePath(repoDir)
	var ov RepoOverride
	data, err := os.ReadFile(overridePath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read repo profile override %s: %w", overridePath, err)
		}
	} else {
		if err := json.Unmarshal(data, &ov); err != nil {
			return fmt.Errorf("parse repo profile override %s: %w", overridePath, err)
		}
	}
	ov.Profile = trimmed
	return WriteRepoOverride(repoDir, ov)
}

// List returns all profiles sorted by name plus the active profile name for (homeDir, repoDir).
func List(homeDir, repoDir string) ([]Profile, string, error) {
	st, _, err := ReadStore(homeDir)
	if err != nil {
		return nil, "", err
	}
	catalog := mergeCatalog(st)
	names := make([]string, 0, len(catalog))
	for name := range catalog {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Profile, 0, len(names))
	for _, name := range names {
		out = append(out, catalog[name])
	}
	active := st.Active
	if strings.TrimSpace(repoDir) != "" {
		resolved, rerr := Resolve(homeDir, repoDir)
		if rerr != nil {
			return nil, "", rerr
		}
		active = resolved.Profile.Name
	}
	return out, active, nil
}

// GetNamed returns a single named profile from the merged catalog (custom overrides built-in).
func GetNamed(homeDir, name string) (Profile, string, error) {
	st, exists, err := ReadStore(homeDir)
	if err != nil {
		return Profile{}, "", err
	}
	if p, ok := st.Profiles[name]; ok {
		return cloneProfile(p), SourceGlobal, nil
	}
	builtins := BuiltinProfiles()
	if p, ok := builtins[name]; ok {
		if exists && st.Active == name {
			return cloneProfile(p), SourceGlobal, nil
		}
		return cloneProfile(p), SourceBuiltin, nil
	}
	return Profile{}, "", fmt.Errorf("profile %q not found", name)
}

// Resolve computes the effective profile for (homeDir, repoDir).
func Resolve(homeDir, repoDir string) (ResolvedProfile, error) {
	st, exists, err := ReadStore(homeDir)
	if err != nil {
		return ResolvedProfile{}, err
	}
	catalog := mergeCatalog(st)

	activeName := strings.TrimSpace(st.Active)
	if activeName == "" {
		activeName = DefaultProfileName
	}
	base, ok := catalog[activeName]
	if !ok {
		return ResolvedProfile{}, fmt.Errorf("active global profile %q not found", activeName)
	}
	source := SourceBuiltin
	if exists {
		source = SourceGlobal
	}
	res := ResolvedProfile{
		Profile:    cloneProfile(base),
		Source:     source,
		GlobalPath: GlobalStorePath(homeDir),
	}

	if strings.TrimSpace(repoDir) == "" {
		return res, nil
	}
	overridePath := RepoOverridePath(repoDir)
	data, err := os.ReadFile(overridePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return res, nil
		}
		return ResolvedProfile{}, fmt.Errorf("read repo profile override %s: %w", overridePath, err)
	}
	var ov RepoOverride
	if err := json.Unmarshal(data, &ov); err != nil {
		return ResolvedProfile{}, fmt.Errorf("parse repo profile override %s: %w", overridePath, err)
	}
	if err := validateModelTiers(ov.ModelTiers); err != nil {
		return ResolvedProfile{}, err
	}
	if err := validateReviewModels(ov.ReviewModels); err != nil {
		return ResolvedProfile{}, err
	}
	if name := strings.TrimSpace(ov.Profile); name != "" {
		selected, ok := catalog[name]
		if !ok {
			return ResolvedProfile{}, fmt.Errorf("repo override profile %q not found", name)
		}
		res.Profile = cloneProfile(selected)
	}
	if strings.TrimSpace(ov.Persona) != "" {
		res.Profile.Persona = strings.TrimSpace(ov.Persona)
	}
	if ov.Rigor != nil {
		res.Profile.Rigor = *ov.Rigor
	}
	if len(ov.ModelTiers) > 0 {
		if res.Profile.ModelTiers == nil {
			res.Profile.ModelTiers = map[string]model.AntigravityModelTier{}
		}
		for k, v := range ov.ModelTiers {
			res.Profile.ModelTiers[k] = v
		}
	}
	if len(ov.ReviewModels) > 0 {
		if res.Profile.ReviewModels == nil {
			res.Profile.ReviewModels = map[string]string{}
		}
		for k, v := range ov.ReviewModels {
			res.Profile.ReviewModels[k] = strings.TrimSpace(v)
		}
	}
	res.Source = SourceRepoOverride
	res.OverridePath = overridePath
	return res, nil
}

func mergeCatalog(st Store) map[string]Profile {
	out := BuiltinProfiles()
	for name, p := range st.Profiles {
		if p.Name == "" {
			p.Name = name
		}
		p.Builtin = false
		out[name] = cloneProfile(p)
	}
	return out
}

func cloneProfile(p Profile) Profile {
	cp := p
	if p.ModelTiers != nil {
		cp.ModelTiers = make(map[string]model.AntigravityModelTier, len(p.ModelTiers))
		for k, v := range p.ModelTiers {
			cp.ModelTiers[k] = v
		}
	}
	if p.ReviewModels != nil {
		cp.ReviewModels = make(map[string]string, len(p.ReviewModels))
		for k, v := range p.ReviewModels {
			cp.ReviewModels[k] = v
		}
	}
	return cp
}

func validateModelTiers(tiers map[string]model.AntigravityModelTier) error {
	allowedRoles := make(map[string]bool, len(model.AntigravityModelRoles))
	for _, r := range model.AntigravityModelRoles {
		allowedRoles[r] = true
	}
	for role, tier := range tiers {
		if !allowedRoles[role] {
			return fmt.Errorf("unknown model_tiers role %q", role)
		}
		if !tier.Valid() {
			return fmt.Errorf("invalid model tier %q for role %q (allowed: inherit, flash_lite, flash, pro)", tier, role)
		}
	}
	return nil
}

func validateReviewModels(models map[string]string) error {
	allowedRoles := make(map[string]bool, len(ValidReviewModelRoles))
	for _, r := range ValidReviewModelRoles {
		allowedRoles[r] = true
	}
	for role, slug := range models {
		if !allowedRoles[role] {
			return fmt.Errorf("unknown review_models role %q (allowed: %s)", role, strings.Join(ValidReviewModelRoles, ", "))
		}
		trimmed := strings.TrimSpace(slug)
		if trimmed != "" && !model.ValidAntigravityReviewModel(trimmed) {
			return fmt.Errorf("invalid review model CLI slug %q for role %q", slug, role)
		}
	}
	return nil
}

func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
