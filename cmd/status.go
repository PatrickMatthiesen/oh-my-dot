package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/doctor"
)

func init() {
	command := &cobra.Command{
		Use:          "status",
		Short:        "Summarize repository, linked files, and shell features",
		GroupID:      "dotfiles",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         runStatus,
	}
	command.Flags().Bool("json", false, "Print versioned JSON status")
	command.Flags().Bool("offline", false, "Show local status without contacting origin")
	command.Flags().StringSlice("shell", nil, "Check specific shell(s) only")
	rootCmd.AddCommand(command)
}

func runStatus(cmd *cobra.Command, args []string) error {
	repoPath := viper.GetString("repo-path")
	selectedShells, _ := cmd.Flags().GetStringSlice("shell")
	shells, err := doctor.ResolveShellsToCheck(repoPath, selectedShells)
	if err != nil {
		return err
	}
	offline, _ := cmd.Flags().GetBool("offline")
	asJSON, _ := cmd.Flags().GetBool("json")
	report := doctor.InspectStatus(repoPath, shells, offline)
	if asJSON {
		if err := json.NewEncoder(cmd.OutOrStdout()).Encode(report); err != nil {
			return fmt.Errorf("write status JSON: %w", err)
		}
		return nil
	}
	if err := writeStatus(cmd.OutOrStdout(), report); err != nil {
		return fmt.Errorf("write status: %w", err)
	}
	return nil
}

func writeStatus(out io.Writer, report doctor.StatusReport) error {
	var output strings.Builder
	fmt.Fprintf(&output, "Repository: %s\n", report.RepoPath)
	fmt.Fprintf(&output, "Git: %s (origin: %s)\n", report.Git.Worktree, strings.ReplaceAll(report.Git.Origin, "-", " "))
	drift := "unknown"
	if report.LinkedFileDrift != nil {
		drift = strconv.Itoa(*report.LinkedFileDrift)
	}
	fmt.Fprintf(&output, "Linked file drift: %s\n", drift)
	fmt.Fprintf(&output, "Doctor: %d warnings, %d errors\n", report.Doctor.Warnings, report.Doctor.Errors)
	if len(report.Shells) == 0 {
		fmt.Fprintln(&output, "No shell features configured")
	}
	for _, shell := range report.Shells {
		if shell.Features == nil {
			fmt.Fprintf(&output, "Features (%s): unknown\n", shell.Name)
			continue
		}
		fmt.Fprintf(&output, "Features (%s): %d enabled, %d disabled\n", shell.Name, shell.Features.Enabled, shell.Features.Disabled)
	}
	_, err := io.WriteString(out, output.String())
	return err
}
