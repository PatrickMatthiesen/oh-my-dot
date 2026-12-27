package featurecmd

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/catalog"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/interactive"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/options"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func (state *commandState) groupCommand() *cobra.Command {
	group := &cobra.Command{Use: "group", Short: "Discover and install ordered sets of shell features"}
	list := &cobra.Command{
		Use: "list", Short: "List built-in feature groups", Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			for _, g := range catalog.Groups() {
				fmt.Fprintf(cmd.OutOrStdout(), "%s - %s\n", g.Name, g.Description)
			}
		},
	}
	info := &cobra.Command{
		Use: "info GROUP", Short: "Show members in installation order, defaults and prerequisites", Args: cobra.ExactArgs(1),
		RunE: silenceUsageOnRun(func(cmd *cobra.Command, args []string) error {
			members, _, err := catalog.ResolveGroup(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Group: %s\n", args[0])
			for _, member := range members {
				fmt.Fprintf(cmd.OutOrStdout(), "  %s [%s] (%s) - %s\n", member.Name, member.Category, memberDefaults(member), strings.Join(member.SupportedShells, ", "))
				for _, opt := range member.Options {
					label := "optional"
					if opt.Required {
						label = "required"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "    --option %s=... (%s)\n", opt.Name, label)
				}
				seen := map[catalog.Requirement]bool{}
				for _, target := range member.SupportedShells {
					for _, req := range catalog.Requirements(member.Name, target) {
						if !seen[req] {
							fmt.Fprintf(cmd.OutOrStdout(), "    Requires %s %s. %s\n", req.Kind, req.Name, req.Instruction)
							seen[req] = true
						}
					}
				}
			}
			return nil
		}),
	}
	add := &cobra.Command{
		Use: "add [GROUP]", Short: "Add compatible members, preserving installed features",
		Example: "  oh-my-dot feature group add devops --shell bash --dry-run\n  oh-my-dot feature group add prompt-and-ui --shell powershell --option theme=pure",
		Args:    cobra.MaximumNArgs(1), RunE: silenceUsageOnRun(state.featurePreviewRun(state.runGroupAdd)),
	}
	add.Flags().BoolVarP(&state.flagInteractive, "interactive", "i", false, "Select a group and confirm its members")
	add.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Target specific shell(s)")
	add.Flags().BoolVar(&state.flagAll, "all", false, "Target all supported shells")
	add.Flags().BoolVar(&state.flagLocal, "local", false, "Install privately on this device without committing")
	add.Flags().BoolVar(&state.flagDisabled, "disabled", false, "Keep new members disabled")
	add.Flags().StringSliceVar(&state.flagOption, "option", nil, "Set a member option (key=value); repeatable")
	add.Flags().Bool("dry-run", false, "Preview group changes without writing files")
	group.AddCommand(list, info, add)
	return group
}

func memberDefaults(member catalog.FeatureMetadata) string {
	strategy := member.DefaultStrategy
	if len(member.DefaultCommands) > 0 {
		strategy += ": " + strings.Join(member.DefaultCommands, ", ")
	}
	return strategy
}

func (state *commandState) runGroupAdd(cmd *cobra.Command, args []string) error {
	if err := interactive.ValidateMode(cmd); err != nil {
		return fmt.Errorf("invalid interaction mode: %w", err)
	}
	if state.flagAll && len(state.flagShell) > 0 {
		return usageErrorf(cmd, "choose --shell or --all, not both")
	}
	prompt := shouldPromptForFeature(cmd)
	var name string
	if len(args) > 0 {
		name = args[0]
	} else {
		if !prompt {
			return usageErrorf(cmd, "group name required (see feature group list)")
		}
		groups := catalog.Groups()
		var labels []string
		for _, g := range groups {
			labels = append(labels, g.Name+" - "+g.Description)
		}
		index, err := interactive.PromptSelect("Select a feature group:", labels)
		if err != nil {
			return fmt.Errorf("select group: %w", err)
		}
		name = groups[index].Name
	}
	members, supported, err := catalog.ResolveGroup(name)
	if err != nil {
		return err
	}
	targets := state.flagShell
	if state.flagAll {
		targets = supported
	} else if len(targets) == 0 {
		targets, err = state.selectShells(cmd, catalog.FeatureMetadata{Name: name, SupportedShells: supported})
		if err != nil {
			return err
		}
	}
	var selected []string
	for _, target := range targets {
		if !slices.Contains(supported, target) {
			return fmt.Errorf("group %q does not support shell %q", name, target)
		}
		if !slices.Contains(selected, target) {
			selected = append(selected, target)
		}
	}
	if len(selected) == 0 {
		return nil
	}
	repo := state.repoPathProvider()
	if err := preflightFeatureManifests(repo, selected); err != nil {
		return err
	}
	installed := make(map[string]map[string]bool)
	for _, target := range selected {
		installed[target] = map[string]bool{}
		if _, err := os.Stat(shell.GetManifestPath(repo, target)); os.IsNotExist(err) {
			continue
		}
		_, _, merged, err := readFeatureManifest(repo, target)
		if err != nil {
			return err
		}
		for _, feature := range merged.Features {
			installed[target][feature.Name] = true
		}
	}

	fmt.Fprintf(cmd.OutOrStdout(), "Group: %s\n", name)
	membersForShells := filterFeaturesByShells(members, selected)
	var pending []catalog.FeatureMetadata
	for _, member := range members {
		if hasPendingFeatureInstall(member, selected, installed) {
			pending = append(pending, member)
		}
		for _, target := range selected {
			action := "add (" + memberDefaults(member) + ")"
			switch {
			case !member.SupportsShell(target):
				action = "skip (not supported)"
			case installed[target][member.Name]:
				action = "skip (already installed), keeping current settings"
			default:
				if state.flagLocal {
					action += " private"
				}
				if state.flagDisabled {
					action += " disabled"
				}
				for _, req := range catalog.Requirements(member.Name, target) {
					if req.Kind == "setup" {
						action += ". " + req.Instruction
					} else {
						action += ", requires " + req.Kind + " " + req.Name
					}
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s - %s\n", target, member.Name, action)
		}
	}
	if len(pending) > 0 && !state.flagLocal {
		if err := preflightFeatureMutation(repo); err != nil {
			return err
		}
	}
	values, err := state.groupOptions(cmd, membersForShells, selected, installed)
	if err != nil {
		return err
	}
	pending = slices.DeleteFunc(pending, func(member catalog.FeatureMetadata) bool {
		_, included := values[member.Name]
		return !included
	})
	if len(pending) == 0 {
		return nil
	}
	// Render and validate every target before the first write, including the
	// private runtime. Shared paths such as init scripts are listed only once.
	seen := map[shell.FeatureFileChange]bool{}
	for _, member := range pending {
		for _, target := range selected {
			if !member.SupportsShell(target) || installed[target][member.Name] {
				continue
			}
			if !state.flagLocal {
				path, err := shell.GetFeatureFilePath(repo, target, member.Name)
				if err != nil {
					return err
				}
				if _, err := os.Lstat(path); err == nil {
					return fmt.Errorf("cannot add %s in %s: unmanaged feature script already exists at %s", member.Name, target, path)
				} else if !os.IsNotExist(err) {
					return fmt.Errorf("inspect %s: %w", path, err)
				}
			}
			changes, err := shell.PreviewFeatureAddition(repo, target, member.Name, "", nil, state.flagDisabled, values[member.Name], state.flagLocal)
			if err != nil {
				return fmt.Errorf("prepare %s in %s: %w", member.Name, target, err)
			}
			if !featureDryRun(cmd) {
				continue
			}
			changes = slices.DeleteFunc(changes, func(change shell.FeatureFileChange) bool {
				shown := seen[change]
				seen[change] = true
				return shown
			})
			printFeaturePreview(cmd, repo, target, "add "+member.Name, changes)
		}
	}
	if featureDryRun(cmd) {
		return nil
	}
	if prompt {
		yes, err := interactive.Confirm("Install these features?", false)
		if err != nil || !yes {
			return err
		}
	}
	return state.addFeatureBatch(repo, selected, pending, installed, func(member catalog.FeatureMetadata) (map[string]any, error) {
		return values[member.Name], nil
	}, "Add shell feature group: "+name)
}

// Resolve options once per pending member across all selected shells. Reject
// ambiguous options instead of applying one value to unrelated members.
func (state *commandState) groupOptions(cmd *cobra.Command, members []catalog.FeatureMetadata, selected []string, installed map[string]map[string]bool) (map[string]map[string]any, error) {
	byFeature := map[string][]string{}
	for _, pair := range state.flagOption {
		key, _, _ := strings.Cut(pair, "=")
		var owner string
		for _, member := range members {
			for _, opt := range member.Options {
				if opt.Name == strings.TrimSpace(key) {
					if owner != "" {
						return nil, fmt.Errorf("ambiguous option %q; add features individually", key)
					}
					owner = member.Name
				}
			}
		}
		if owner == "" {
			return nil, fmt.Errorf("no group member accepts option %q", key)
		}
		byFeature[owner] = append(byFeature[owner], pair)
	}
	result := map[string]map[string]any{}
	for _, member := range members {
		overrides, err := options.ParseOptionOverrides(member, byFeature[member.Name])
		if err != nil {
			return nil, fmt.Errorf("options for %s: %w", member.Name, err)
		}
		// Overrides apply only to new entries. Rerunning the same mixed-shell
		// selection must preserve earlier settings even after the last install.
		if !hasPendingFeatureInstall(member, selected, installed) {
			continue
		}
		values, err := options.ResolveOptionsForNonInteractiveWithOverrides(member, overrides)
		if err != nil && shouldPromptForFeature(cmd) {
			values, err = options.PromptForOptionsWithOverrides(member, overrides)
			if errors.Is(err, interactive.ErrSkip) {
				fmt.Fprintf(cmd.OutOrStdout(), "Skipped %s\n", member.Name)
				continue
			}
		}
		if err != nil {
			return nil, fmt.Errorf("resolve %s options (use --option key=value): %w", member.Name, err)
		}
		result[member.Name] = values
	}
	return result, nil
}
