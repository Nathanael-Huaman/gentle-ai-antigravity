package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/gentleman-programming/gentle-ai/v5/internal/antigravityprofile"
	"github.com/gentleman-programming/gentle-ai/v5/internal/model"
)

const profileUsage = `Usage: gentle-ai profile <subcommand> [flags]

Manage Antigravity execution and per-lens review model profiles.

Subcommands:
  list    List built-in and custom profiles [--cwd <dir>] [--json]
  show    Show the active or named profile [name] [--cwd <dir>] [--json]
  use     Activate a profile globally or for a repo <name> [--scope global|repo] [--cwd <dir>] [--json]
  create  Create or update a custom profile <name> [--from <base>] [--description <text>]
          [--persona <name>] [--review-model <role=slug>]... [--tier <role=tier>]... [--json]
`

type repeatedStringFlag []string

func (r *repeatedStringFlag) String() string { return strings.Join(*r, ",") }
func (r *repeatedStringFlag) Set(v string) error {
	*r = append(*r, v)
	return nil
}

// RunProfile dispatches `gentle-ai profile <list|show|use|create>`.
func RunProfile(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("missing profile subcommand; run `gentle-ai profile --help` for usage")
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, err := io.WriteString(stdout, profileUsage)
		return err
	case "list":
		return runProfileList(args[1:], stdout)
	case "show":
		return runProfileShow(args[1:], stdout)
	case "use":
		return runProfileUse(args[1:], stdout)
	case "create":
		return runProfileCreate(args[1:], stdout)
	default:
		return fmt.Errorf("unknown profile subcommand %q; run `gentle-ai profile --help` for usage", args[0])
	}
}

func runProfileList(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("profile list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var cwd string
	var asJSON bool
	fs.StringVar(&cwd, "cwd", "", "optional repository directory for repo-override resolution")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("invalid `gentle-ai profile list` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai profile list --json`", fs.Args())
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory for `gentle-ai profile list`: %w", err)
	}
	profiles, active, err := antigravityprofile.List(home, cwd)
	if err != nil {
		return fmt.Errorf("`gentle-ai profile list`: %w", err)
	}
	if asJSON {
		return writeIndentedJSON(stdout, map[string]any{
			"schema":   antigravityprofile.StoreSchema,
			"active":   active,
			"profiles": profiles,
		})
	}
	for _, p := range profiles {
		marker := " "
		if p.Name == active {
			marker = "*"
		}
		origin := "custom"
		if p.Builtin {
			origin = "builtin"
		}
		_, _ = fmt.Fprintf(stdout, "%s %-16s (%s) %s\n", marker, p.Name, origin, p.Description)
	}
	return nil
}

func runProfileShow(args []string, stdout io.Writer) error {
	// Allow optional positional profile name before or after flags.
	var nameArg string
	flagArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if (args[i] == "--cwd" || args[i] == "-cwd") && i+1 < len(args) {
			flagArgs = append(flagArgs, args[i], args[i+1])
			i++
			continue
		}
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			continue
		}
		if nameArg == "" {
			nameArg = args[i]
		} else {
			return fmt.Errorf("unexpected extra argument %q; run `gentle-ai profile show [name] --json`", args[i])
		}
	}

	fs := flag.NewFlagSet("profile show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var cwd string
	var asJSON bool
	fs.StringVar(&cwd, "cwd", "", "optional repository directory for repo-override resolution")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(flagArgs); err != nil {
		return fmt.Errorf("invalid `gentle-ai profile show` flags: %w", err)
	}
	if nameArg != "" && strings.TrimSpace(cwd) != "" {
		return fmt.Errorf("cannot combine profile name %q with --cwd; run `gentle-ai profile show %s` or `gentle-ai profile show --cwd %s`", nameArg, nameArg, cwd)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory for `gentle-ai profile show`: %w", err)
	}

	var resolved antigravityprofile.ResolvedProfile
	if nameArg != "" {
		p, source, err := antigravityprofile.GetNamed(home, nameArg)
		if err != nil {
			return fmt.Errorf("`gentle-ai profile show`: %w", err)
		}
		resolved = antigravityprofile.ResolvedProfile{
			Profile:    p,
			Source:     source,
			GlobalPath: antigravityprofile.GlobalStorePath(home),
		}
	} else {
		resolved, err = antigravityprofile.Resolve(home, cwd)
		if err != nil {
			return fmt.Errorf("`gentle-ai profile show`: %w", err)
		}
	}
	if asJSON {
		return writeIndentedJSON(stdout, resolved)
	}
	_, _ = fmt.Fprintf(stdout, "Profile: %s (source: %s)\n", resolved.Profile.Name, resolved.Source)
	if resolved.Profile.Description != "" {
		_, _ = fmt.Fprintf(stdout, "Description: %s\n", resolved.Profile.Description)
	}
	if len(resolved.Profile.ReviewModels) > 0 {
		keys := make([]string, 0, len(resolved.Profile.ReviewModels))
		for k := range resolved.Profile.ReviewModels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		_, _ = fmt.Fprintln(stdout, "Review models:")
		for _, k := range keys {
			_, _ = fmt.Fprintf(stdout, "  %s: %s\n", k, resolved.Profile.ReviewModels[k])
		}
	}
	return nil
}

func runProfileUse(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("missing profile name; run `gentle-ai profile use <name> [--scope global|repo]`")
	}
	name := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("profile use", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var scope string
	var cwd string
	var asJSON bool
	fs.StringVar(&scope, "scope", "global", "scope: global or repo")
	fs.StringVar(&cwd, "cwd", "", "target repository directory when --scope=repo")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("invalid `gentle-ai profile use` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai profile use <name>`", fs.Args())
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory for `gentle-ai profile use`: %w", err)
	}

	switch scope {
	case "global":
		if strings.TrimSpace(cwd) != "" {
			return fmt.Errorf("--cwd is only valid with --scope repo; run `gentle-ai profile use %s --scope repo --cwd %s` or omit --cwd", name, cwd)
		}
		if err := antigravityprofile.SetActiveGlobal(home, name); err != nil {
			return fmt.Errorf("`gentle-ai profile use`: %w", err)
		}
	case "repo":
		if _, _, err := antigravityprofile.GetNamed(home, name); err != nil {
			return fmt.Errorf("`gentle-ai profile use`: %w", err)
		}
		targetCwd := strings.TrimSpace(cwd)
		if targetCwd == "" {
			targetCwd, err = os.Getwd()
			if err != nil {
				return fmt.Errorf("resolve working directory for `gentle-ai profile use --scope repo`: %w", err)
			}
		}
		if err := antigravityprofile.SetActiveRepo(targetCwd, name); err != nil {
			return fmt.Errorf("`gentle-ai profile use --scope repo`: %w", err)
		}
	default:
		return fmt.Errorf("invalid --scope %q (allowed: global, repo); run `gentle-ai profile use %s --scope global`", scope, name)
	}

	if asJSON {
		return writeIndentedJSON(stdout, map[string]any{
			"active": name,
			"scope":  scope,
		})
	}
	_, _ = fmt.Fprintf(stdout, "Active profile set to %q (scope: %s)\n", name, scope)
	return nil
}

func runProfileCreate(args []string, stdout io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("missing profile name; run `gentle-ai profile create <name>`")
	}
	name := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("profile create", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var from string
	var description string
	var persona string
	var reviewModels repeatedStringFlag
	var tiers repeatedStringFlag
	var asJSON bool
	fs.StringVar(&from, "from", antigravityprofile.DefaultProfileName, "base profile to copy defaults from")
	fs.StringVar(&description, "description", "", "profile description")
	fs.StringVar(&persona, "persona", "", "persona override")
	fs.Var(&reviewModels, "review-model", "per-lens CLI model slug in role=slug form (repeatable)")
	fs.Var(&tiers, "tier", "per-role subagent model tier in role=tier form (repeatable)")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("invalid `gentle-ai profile create` flags: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %v; run `gentle-ai profile create <name>`", fs.Args())
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home directory for `gentle-ai profile create`: %w", err)
	}
	base, _, err := antigravityprofile.GetNamed(home, strings.TrimSpace(from))
	if err != nil {
		return fmt.Errorf("`gentle-ai profile create --from %s`: %w", from, err)
	}
	p := base
	p.Name = name
	p.Builtin = false
	if description != "" {
		p.Description = description
	}
	if persona != "" {
		p.Persona = persona
	}
	if p.ModelTiers == nil {
		p.ModelTiers = map[string]model.AntigravityModelTier{}
	}
	if p.ReviewModels == nil {
		p.ReviewModels = map[string]string{}
	}

	for _, entry := range reviewModels {
		role, slug, ok := strings.Cut(entry, "=")
		role = strings.TrimSpace(role)
		slug = strings.TrimSpace(slug)
		if !ok || role == "" {
			return fmt.Errorf("invalid --review-model %q (expected role=slug); run `gentle-ai profile --help`", entry)
		}
		p.ReviewModels[role] = slug
	}
	for _, entry := range tiers {
		role, tierVal, ok := strings.Cut(entry, "=")
		role = strings.TrimSpace(role)
		tierVal = strings.TrimSpace(tierVal)
		if !ok || role == "" || tierVal == "" {
			return fmt.Errorf("invalid --tier %q (expected role=tier); run `gentle-ai profile --help`", entry)
		}
		p.ModelTiers[role] = model.AntigravityModelTier(tierVal)
	}

	if err := antigravityprofile.UpsertGlobal(home, p); err != nil {
		return fmt.Errorf("`gentle-ai profile create`: %w", err)
	}
	if asJSON {
		return writeIndentedJSON(stdout, p)
	}
	_, _ = fmt.Fprintf(stdout, "Saved profile %q\n", p.Name)
	return nil
}

func writeIndentedJSON(w io.Writer, v any) error {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", encoded)
	return err
}
