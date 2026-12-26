package featurecmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func (state *commandState) runFeatureMove(cmd *cobra.Command, name string, shells, before, after []string) error {
	if len(shells) != 1 || shells[0] == "" {
		return usageErrorf(cmd, "specify exactly one --shell")
	}
	if len(before)+len(after) != 1 {
		return usageErrorf(cmd, "specify exactly one --before or --after feature")
	}
	direction, anchors := "before", before
	if len(after) == 1 {
		direction, anchors = "after", after
	}
	shellName, anchor := shells[0], anchors[0]
	repoPath := state.repoPathProvider()
	plan, err := shell.PrepareFeatureMove(repoPath, shellName, name, anchor, direction == "after")
	if err != nil {
		return err
	}
	if plan.Changed {
		if err := preflightFeatureMutation(repoPath); err != nil {
			return err
		}
	}
	if featureDryRun(cmd) {
		intent := fmt.Sprintf("move %s %s %s in the shared manifest", name, direction, anchor)
		return printPreparedFeaturePreview(cmd, repoPath, shellName, intent, plan)
	}
	if !plan.Changed {
		fmt.Fprintf(cmd.OutOrStdout(), "%s is already immediately %s %s in %s.\n", name, direction, anchor, shellName)
		return nil
	}
	if err := plan.Apply(); err != nil {
		return fmt.Errorf("move %s in %s: %w", name, shellName, err)
	}
	if err := autoCommitShellFeatureChanges("Move shell feature: " + name); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Moved %s %s %s in %s. Open a new shell session to use the new order.\n", name, direction, anchor, shellName)
	return nil
}
