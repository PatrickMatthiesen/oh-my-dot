package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/doctor"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check repository and shell framework health",
	Long: `Diagnose and validate repository and shell framework configuration.

Checks performed:
  - Git repository can be opened and commit identity is configured
  - Origin remote is configured and readable (warnings only)
  - Shell hooks are properly installed in profile files
  - Directory structure is correct
  - Manifest files are valid
  - Feature files exist
  - Local override security (permissions, ownership)
  - Init script syntax

Examples:
  oh-my-dot doctor              # Check repository and all shells
  oh-my-dot doctor --shell bash # Check repository and bash
  oh-my-dot doctor --fix --dry-run # Preview repairs without writing files`,
	GroupID:      "dotfiles",
	SilenceUsage: true,
	RunE:         runDoctor,
}

func init() {
	rootCmd.AddCommand(doctorCmd)
	doctorCmd.Flags().Bool("json", false, "Print versioned JSON diagnostics without prompts")
	doctorCmd.Flags().Bool("offline", false, "Check local health without contacting the remote")
	doctorCmd.Flags().StringSlice("shell", nil, "Check specific shell(s) only")
	doctorCmd.Flags().Bool("dry-run", false, "Preview repairs with --fix without changing files")
	doctorCmd.Flags().Bool("fix", false, "Attempt to fix issues automatically")
}

func runDoctor(cmd *cobra.Command, args []string) error {
	repoPath := viper.GetString("repo-path")
	selected, _ := cmd.Flags().GetStringSlice("shell")
	fix, _ := cmd.Flags().GetBool("fix")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	if dryRun && !fix {
		return fmt.Errorf("doctor --dry-run requires --fix")
	}

	shellsToCheck, err := doctor.ResolveShellsToCheck(repoPath, selected)
	if err != nil {
		return err
	}

	offline, _ := cmd.Flags().GetBool("offline")
	asJSON, _ := cmd.Flags().GetBool("json")
	if !asJSON && !dryRun {
		return doctor.RunWithOptions(repoPath, shellsToCheck, assumedAlias(), fix, offline)
	}

	out := cmd.OutOrStdout()
	report, checkErr := doctor.Inspect(repoPath, shellsToCheck, fix && !dryRun, offline)
	if asJSON {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return fmt.Errorf("write doctor JSON: %w", err)
		}
		return checkErr
	}

	fmt.Fprintln(out, "Dry run: no files were changed.")
	for _, check := range report.Checks {
		if check.Repair != "" {
			fmt.Fprintln(out, "Would "+check.Repair)
		} else if check.Status != "ok" {
			fmt.Fprintf(out, "%s: %s: %s\n", check.Status, check.Name, check.Message)
		}
	}
	fmt.Fprintf(out, "%d warnings, %d errors before repairs\n", report.Warnings, report.Errors)
	return checkErr
}
