package featurecmd

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/interactive"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func featureDryRun(cmd *cobra.Command) bool {
	preview, _ := cmd.Flags().GetBool("dry-run")
	return preview
}

func shouldPromptForFeature(cmd *cobra.Command) bool {
	return !featureDryRun(cmd) && interactive.ShouldPrompt(cmd, false)
}

func (state *commandState) featurePreviewRun(run func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if !featureDryRun(cmd) {
			return run(cmd, args)
		}
		if forced, _ := cmd.Flags().GetBool("interactive"); forced {
			return usageErrorf(cmd, "--dry-run requires an explicit selection and cannot be combined with --interactive")
		}
		if len(args) == 0 && (cmd.Name() != "update" || !state.flagAll) {
			return usageErrorf(cmd, "feature name required for --dry-run")
		}
		if err := run(cmd, args); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Unchanged profile hooks. Run '%s apply --dry-run' to preview profile changes.\n", state.aliasProvider())
		return nil
	}
}

func printPreparedFeaturePreview(cmd *cobra.Command, repoPath, shellName, intent string, plan interface {
	Preview() ([]shell.FeatureFileChange, error)
}) error {
	changes, err := plan.Preview()
	if err != nil {
		return fmt.Errorf("preview %s in %s: %w", intent, shellName, err)
	}
	printFeaturePreview(cmd, repoPath, shellName, intent, changes)
	return nil
}

func printFeaturePreview(cmd *cobra.Command, repoPath, shellName, intent string, changes []shell.FeatureFileChange) {
	fmt.Fprintf(cmd.OutOrStdout(), "Dry run for %s in %s\n", intent, shellName)
	for _, change := range changes {
		path, err := filepath.Rel(repoPath, change.Path)
		if err != nil {
			path = change.Path
		}
		fmt.Fprintf(cmd.OutOrStdout(), "  %s %s\n", change.Action, filepath.ToSlash(path))
	}
}
