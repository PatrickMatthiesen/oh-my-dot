package featurecmd

import "github.com/spf13/cobra"

type commandState struct {
	aliasProvider    func() string
	repoPathProvider func() string

	flagShell       []string
	flagAll         bool
	flagStrategy    string
	flagOnCommand   []string
	flagOption      []string
	flagDisabled    bool
	flagForce       bool
	flagInteractive bool
	flagLocal       bool
	flagResetOption []string
}

// NewCommand builds the feature command tree and keeps cmd/feature.go as a thin entrypoint.
func NewCommand(aliasProvider, repoPathProvider func() string) *cobra.Command {
	state := &commandState{
		aliasProvider:    aliasProvider,
		repoPathProvider: repoPathProvider,
	}

	featureCmd := &cobra.Command{
		Use:     "feature",
		Short:   "Manage shell features",
		Long:    `Add, remove, move, enable, disable, and list shell features`,
		GroupID: "dotfiles",
	}

	featureAddCmd := &cobra.Command{
		Use:   "add [feature]",
		Short: "Add a shell feature",
		Long: `Add a shell feature to one or more shells.

Run without a feature in a terminal to browse the catalog.
For scripts, specify the feature name, --shell (or --all), and required --option values.

The command will intelligently select which shell(s) to add the feature to based on:
- Feature compatibility (which shells support this feature)
- Your current shell
- Interactive prompts (if multiple options available)

Examples:
  oh-my-dot feature add -i                    # Browse catalog interactively
  oh-my-dot feature add git-prompt
  oh-my-dot feature add kubectl-completion --shell bash
  oh-my-dot feature add core-aliases --all`,
		Args: cobra.MaximumNArgs(1),
		RunE: state.runFeatureAdd,
	}

	featureUpdateCmd := &cobra.Command{
		Use:   "update [feature]",
		Short: "Refresh an installed feature from the catalog template",
		Long: `Refresh an installed shell feature file from the catalog template.

This rewrites the feature file in omd-shells/<shell>/features/ using the current
built-in template while preserving any stored feature options.
Use --local to refresh private templates without changing shared files or creating a commit.
Customized scripts require --force before replacement.

Run without a feature in a terminal to browse installed catalog features.
For scripts, specify a feature name, or use --all to refresh every installed catalog feature

Choose a feature name or --all to make the selection explicit.

Examples:
  oh-my-dot feature update -i
  oh-my-dot feature update powershell-aliases
  oh-my-dot feature update powershell-aliases --shell powershell
  oh-my-dot feature update --all
  oh-my-dot feature update --all --shell powershell
  oh-my-dot feature update --local --all`,
		Args: state.validateFeatureUpdateArgs,
		RunE: state.runFeatureUpdate,
	}

	featureRemoveCmd := &cobra.Command{
		Use:   "remove [feature]",
		Short: "Remove a shell feature",
		Long: `Remove a shell feature from one or more shells.

If this is the last feature in a shell, the shell integration will be automatically
cleaned up while preserving local-only configuration and custom files.

Run without a feature in a terminal to browse installed features.
For scripts, specify the feature name and --shell (or --all).
Use --local to remove a private feature or override and its private implementation.
Removing an override restores the shared settings; shared files are preserved.

Examples:
  oh-my-dot feature remove -i                     # Browse features interactively
  oh-my-dot feature remove git-prompt
  oh-my-dot feature remove kubectl-completion --shell bash
  oh-my-dot feature remove core-aliases --all`,
		Args: cobra.MaximumNArgs(1),
		RunE: state.runFeatureRemove,
	}

	var moveShells, moveBefore, moveAfter []string
	featureMoveCmd := &cobra.Command{
		Use:     "move FEATURE --shell SHELL (--before FEATURE | --after FEATURE)",
		Short:   "Move a feature in a shared shell manifest",
		Example: "  oh-my-dot feature move oh-my-posh --shell powershell --after posh-git",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return state.runFeatureMove(cmd, args[0], moveShells, moveBefore, moveAfter)
		},
	}
	featureMoveCmd.Flags().StringArrayVar(&moveShells, "shell", nil, "Select one shell")
	featureMoveCmd.Flags().StringArrayVar(&moveBefore, "before", nil, "Move immediately before this shared feature")
	featureMoveCmd.Flags().StringArrayVar(&moveAfter, "after", nil, "Move immediately after this shared feature")

	featureListCmd := &cobra.Command{
		Use:   "list",
		Short: "List shell features",
		Long: `List all enabled shell features, optionally filtered by shell.

Examples:
  oh-my-dot feature list
  oh-my-dot feature list --shell bash`,
		Args: cobra.NoArgs,
		RunE: silenceUsageOnRun(state.runFeatureList),
	}

	featureEnableCmd := &cobra.Command{
		Use:   "enable [feature]",
		Short: "Enable a disabled feature",
		Long: `Enable a previously disabled feature without re-adding it.

Examples:
  oh-my-dot feature enable git-prompt
  oh-my-dot feature enable kubectl-completion --shell bash`,
		Args: cobra.MaximumNArgs(1),
		RunE: state.runFeatureEnable,
	}

	featureDisableCmd := &cobra.Command{
		Use:   "disable [feature]",
		Short: "Disable a feature without removing it",
		Long: `Disable a feature without deleting its configuration file.
This allows you to temporarily turn off a feature.

Examples:
  oh-my-dot feature disable git-prompt
  oh-my-dot feature disable kubectl-completion --shell bash`,
		Args: cobra.MaximumNArgs(1),
		RunE: state.runFeatureDisable,
	}

	featureInfoCmd := &cobra.Command{
		Use:   "info [feature]",
		Short: "Show detailed information about a feature",
		Long: `Display metadata about a feature from the catalog, including:
- Description
- Default load strategy
- Supported shells
- Current configuration (if installed)

Examples:
  oh-my-dot feature info git-prompt
  oh-my-dot feature info kubectl-completion`,
		Args: cobra.MaximumNArgs(1),
		RunE: silenceUsageOnRun(state.runFeatureInfo),
	}

	featureConfigureCmd := &cobra.Command{
		Use: "configure [feature]", Aliases: []string{"config"}, Short: "Change installed feature options safely",
		Long: `Change an installed catalog feature's saved options and regenerate its implementation.
Run without --option in a terminal to edit current values. Scripts use --option key=value.
Changed options are shared unless --local selects private device settings. Customized scripts are preserved unless --force is explicit.
Local option values that match shared values inherit future shared changes.

Examples:
  oh-my-dot feature configure
  oh-my-dot feature configure oh-my-posh --shell powershell --option theme=pure
  oh-my-dot feature configure oh-my-posh --shell bash --reset-option config_file`,
		Args: cobra.MaximumNArgs(1), RunE: state.runFeatureConfigure,
	}
	featureConfigureCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Configure specific installed shells")
	featureConfigureCmd.Flags().StringSliceVar(&state.flagOption, "option", nil, "Change an option (key=value); repeatable")
	featureConfigureCmd.Flags().StringSliceVar(&state.flagResetOption, "reset-option", nil, "Restore the shared value with --local; otherwise restore a catalog default or clear an optional value")
	featureConfigureCmd.Flags().BoolVar(&state.flagLocal, "local", false, "Change this device only; private options and scripts are never committed")
	featureConfigureCmd.Flags().BoolVar(&state.flagForce, "force", false, "Replace a customized implementation with the configured catalog template")
	featureListCmd.Flags().Bool("json", false, "Print versioned JSON with effective options and shared/local origin")
	featureInfoCmd.Flags().Bool("json", false, "Print catalog metadata and effective installed configuration as JSON")
	featureInfoCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Filter installed configuration by shell")
	featureEnableCmd.Flags().BoolVar(&state.flagAll, "all", false, "Enable in every shell where installed")
	featureEnableCmd.Flags().BoolVar(&state.flagLocal, "local", false, "Set a device-local load override without committing")
	featureDisableCmd.Flags().BoolVar(&state.flagLocal, "local", false, "Set a device-local load override without committing")
	featureCmd.AddCommand(state.groupCommand(), featureConfigureCmd, featureAddCmd, featureUpdateCmd, featureRemoveCmd, featureMoveCmd, featureListCmd, featureEnableCmd, featureDisableCmd, featureInfoCmd)

	featureAddCmd.Flags().BoolVar(&state.flagLocal, "local", false, "Install this device only; private configuration and scripts are not committed")
	featureAddCmd.Flags().BoolVarP(&state.flagInteractive, "interactive", "i", false, "Browse and select features from catalog")
	featureAddCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Target specific shell(s)")
	featureAddCmd.Flags().BoolVar(&state.flagAll, "all", false, "Add to all supported shells")
	featureAddCmd.Flags().StringVar(&state.flagStrategy, "strategy", "", "Override load strategy (eager, defer, on-command)")
	featureAddCmd.Flags().StringSliceVar(&state.flagOnCommand, "on-command", nil, "Set trigger commands for on-command strategy")
	featureAddCmd.Flags().StringSliceVar(&state.flagOption, "option", nil, "Set feature option (key=value); repeatable")
	featureAddCmd.Flags().BoolVar(&state.flagDisabled, "disabled", false, "Add feature but keep it disabled")

	featureUpdateCmd.Flags().BoolVarP(&state.flagInteractive, "interactive", "i", false, "Browse and select features to update")
	featureUpdateCmd.Flags().BoolVar(&state.flagAll, "all", false, "Refresh all installed catalog features")
	featureUpdateCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Target specific shell(s)")
	featureUpdateCmd.Flags().BoolVar(&state.flagLocal, "local", false, "Refresh device-local catalog templates without committing")
	featureUpdateCmd.Flags().BoolVar(&state.flagForce, "force", false, "Replace customized or older implementations with catalog templates")

	featureRemoveCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Target specific shell(s)")
	featureRemoveCmd.Flags().BoolVar(&state.flagLocal, "local", false, "Remove private features or overrides; restore shared settings without committing")
	featureRemoveCmd.Flags().BoolVar(&state.flagAll, "all", false, "Remove from all shells")
	featureRemoveCmd.Flags().BoolVar(&state.flagForce, "force", false, "Skip confirmation prompts")
	featureRemoveCmd.Flags().BoolVarP(&state.flagInteractive, "interactive", "i", false, "Browse and select features to remove")

	featureListCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Filter by specific shell(s)")

	featureEnableCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Target specific shell(s)")
	featureEnableCmd.Flags().StringVar(&state.flagStrategy, "strategy", "", "Override load strategy")
	featureEnableCmd.Flags().StringSliceVar(&state.flagOnCommand, "on-command", nil, "Set trigger commands")

	featureDisableCmd.Flags().StringSliceVar(&state.flagShell, "shell", nil, "Target specific shell(s)")
	featureDisableCmd.Flags().BoolVar(&state.flagAll, "all", false, "Disable in all shells")

	for _, cmd := range []*cobra.Command{featureAddCmd, featureRemoveCmd, featureMoveCmd, featureEnableCmd, featureDisableCmd, featureConfigureCmd, featureUpdateCmd} {
		cmd.Flags().Bool("dry-run", false, "Preview feature changes without writing files")
		cmd.RunE = silenceUsageOnRun(state.featurePreviewRun(cmd.RunE))
	}

	return featureCmd
}
