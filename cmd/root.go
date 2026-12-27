package cmd

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/fileops"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/interactive"
)

//go:embed templates/helpTemplate.go.tpl
var HelpTemplate string

//go:embed templates/usageTemplate.go.tpl
var UsageTemplate string

var rootCmd = &cobra.Command{
	Use:   "oh-my-dot",
	Short: "oh-my-dot is a tool to manage your dotfiles",
	Long: `oh-my-dot is a small and fast config management tool for your dotfiles, written in Go 😉
oh-my-dot uses git to manage your dotfiles, so you can easily push and pull your dotfiles to and from a remote repository.`,
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Help()
		if !viper.IsSet("remote-url") || !viper.IsSet("repo-path") {
			fmt.Print("\n\n")
			fileops.ColorPrintfn("Run "+cmd.Root().Name()+" init to initialize your dotfiles repository", fileops.Green)
			fileops.ColorPrintln("Use the --help flag for more information on the init command", fileops.Yellow)
		}
	},
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if err := interactive.ValidateMode(cmd); err != nil {
			return fmt.Errorf("invalid interaction mode: %w", err)
		}
		// Skip this check if we're running the root command itself
		if cmd == cmd.Root() {
			return nil
		}

		cmdName := topLevelCommandName(cmd)
		catalogQuery := cmdName == "feature" && (cmd.Name() == "info" || cmd.Parent().Name() == "group" && cmd.Name() == "list")
		if !viper.GetBool("initialized") && !catalogQuery && !(cmdName == "init" || cmdName == "help" || cmdName == "config" || cmdName == "version" || cmdName == "update" || cmdName == "profile" || cmdName == cobra.ShellCompRequestCmd) {
			return fmt.Errorf("dotfiles repository has not been initialized; run %s init to initialize your dotfiles repository", cmd.Root().Name())
		}

		StartAsyncUpdateCheck(cmd)
		return nil
	},
	PersistentPostRun: func(cmd *cobra.Command, args []string) {
		if cmd == cmd.Root() {
			return
		}

		FinishAsyncUpdateCheck(cmd)
	},
}

func detectInvokedName() string {
	invokedAs := filepath.Base(os.Args[0])

	// Sanitize the invoked name to prevent control characters or special sequences
	// This protects against malicious symlinks with control characters
	invokedAs = strings.Map(func(r rune) rune {
		// Only allow letters, digits, hyphen, underscore, and dot
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return -1 // Drop other characters
	}, invokedAs)

	// Strip executable file extensions like .exe, .bat, .cmd on Windows
	invokedAs = strings.TrimSuffix(invokedAs, filepath.Ext(invokedAs))

	// Fallback to "oh-my-dot" if the sanitized name is empty
	if invokedAs == "" {
		invokedAs = "oh-my-dot"
	}

	return invokedAs
}

func assumedAlias() string {
	if alias := rootCmd.Name(); alias != "" {
		return alias
	}
	return detectInvokedName()
}

func Execute(funcs ...func(*cobra.Command)) error {
	if err := viper.ReadInConfig(); err != nil {
		_, notConfigured := err.(viper.ConfigFileNotFoundError)
		if !notConfigured && !os.IsNotExist(err) {
			configErr := fmt.Errorf("read configuration %q: %w; repair this file before retrying", viper.ConfigFileUsed(), err)
			fmt.Fprintf(os.Stderr, "Error: %v\n", configErr)
			return configErr
		}
	}

	invokedAs := detectInvokedName()

	rootCmd.Use = invokedAs

	// Update the root command example dynamically
	// Try to find the init command and create an example, fallback to a generic example if not found
	if initCmd, _, err := rootCmd.Find([]string{"init"}); err == nil {
		rootCmd.Example = invokedAs + " help " + initCmd.Name()
	} else {
		rootCmd.Example = invokedAs + " help [command]"
	}

	// Update examples in all subcommands to use the invoked name
	// Skip if we're already using the default name to avoid unnecessary work
	if invokedAs != "oh-my-dot" {
		// This walks through all commands recursively to handle any nested commands
		var updateExamples func(*cobra.Command)
		updateExamples = func(cmd *cobra.Command) {
			if cmd.Example != "" {
				// Replace "oh-my-dot" at word boundaries to avoid incorrect replacements in URLs or paths
				// This ensures we only replace the command name, not parts of other text
				cmd.Example = strings.ReplaceAll(cmd.Example, "oh-my-dot ", invokedAs+" ")
				cmd.Example = strings.ReplaceAll(cmd.Example, "oh-my-dot\n", invokedAs+"\n")
			}
			if cmd.Long != "" {
				cmd.Long = strings.ReplaceAll(cmd.Long, "oh-my-dot ", invokedAs+" ")
				cmd.Long = strings.ReplaceAll(cmd.Long, "oh-my-dot\n", invokedAs+"\n")
			}
			for _, subCmd := range cmd.Commands() {
				updateExamples(subCmd)
			}
		}
		// Update all subcommands, but not the root command (we set it explicitly above)
		for _, cmd := range rootCmd.Commands() {
			updateExamples(cmd)
		}
	}

	// fmt.Println("padding:", rootCmd.UsagePadding())
	// fmt.Println("help:", rootCmd.HelpTemplate())
	// fmt.Println("usage:", rootCmd.UsageTemplate())

	cobra.AddTemplateFuncs(*templateColorMap)
	rootCmd.SetHelpTemplate(HelpTemplate)
	rootCmd.SetUsageTemplate(UsageTemplate)

	rootCmd.AddGroup(&cobra.Group{
		ID:    "basics",
		Title: "Basic Commands",
	})
	rootCmd.AddGroup(&cobra.Group{
		ID:    "dotfiles",
		Title: "Dotfile:",
	})

	// Add global interactive flags (only if not already added)
	if rootCmd.PersistentFlags().Lookup("interactive") == nil {
		rootCmd.PersistentFlags().BoolP("interactive", "i", false,
			"Force interactive mode with prompts and file selection")
		rootCmd.PersistentFlags().Bool("no-interactive", false,
			"Disable all interactive prompts (for CI/scripting)")
		rootCmd.MarkFlagsMutuallyExclusive("interactive", "no-interactive")
	}

	// rootCmd.SetOut(os.Stdout)
	// rootCmd.SetErr(os.Stderr)
	// fmt.Println(rootCmd.UsageString())
	// fmt.Println(rootCmd.HelpTemplate())

	// Apply optional functions to rootCmd
	for _, f := range funcs {
		f(rootCmd)
	}

	originalSilenceErrors := rootCmd.SilenceErrors
	originalSilenceUsage := rootCmd.SilenceUsage
	rootCmd.SilenceErrors = true
	rootCmd.SilenceUsage = true
	defer func() {
		rootCmd.SilenceErrors = originalSilenceErrors
		rootCmd.SilenceUsage = originalSilenceUsage
	}()

	executedCmd, err := rootCmd.ExecuteC()
	if onlyCancellation(err) {
		fileops.ColorPrintln("Cancelled", fileops.Yellow)
		return nil
	}
	if err != nil {
		if shouldPrintCommandError(executedCmd) {
			fmt.Fprintf(rootCmd.ErrOrStderr(), "%s: %s\n\n", fileops.SColorPrint("Error", fileops.Red), err)
		}

		if shouldPrintCommandUsage(executedCmd, err) {
			_ = executedCmd.Usage()
		}
	}

	return err
}

func shouldPrintCommandError(cmd *cobra.Command) bool {
	return !hasLocalSilenceErrorSetting(cmd)
}

type usageVisibilityError interface {
	ShowUsage() bool
}

func shouldPrintCommandUsage(cmd *cobra.Command, err error) bool {
	var visibility usageVisibilityError
	if errors.As(err, &visibility) {
		return visibility.ShowUsage()
	}
	return !hasLocalSilenceUsageSetting(cmd)
}

func hasLocalSilenceErrorSetting(cmd *cobra.Command) bool {
	for current := cmd; current != nil && current != rootCmd; current = current.Parent() {
		if current.SilenceErrors {
			return true
		}
	}

	return false
}

func hasLocalSilenceUsageSetting(cmd *cobra.Command) bool {
	for current := cmd; current != nil && current != rootCmd; current = current.Parent() {
		if current.SilenceUsage {
			return true
		}
	}

	return false
}

var templateColorMap = &template.FuncMap{
	"color":  fileops.SColorPrint,
	"red":    func() string { return fileops.Red },
	"green":  func() string { return fileops.Green },
	"yellow": func() string { return fileops.Yellow },
	"blue":   func() string { return fileops.Blue },
	"purple": func() string { return fileops.Purple },
	"cyan":   func() string { return fileops.Cyan },
	"white":  func() string { return fileops.White },
	"weird":  func() string { return fileops.WeirdColor },
	"reset":  func() string { return fileops.Reset },
}

// onlyCancellation preserves real errors when a batch also contains cancellation.
func onlyCancellation(err error) bool {
	if err == nil {
		return false
	}
	if err == interactive.ErrCancelled {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		children := joined.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !onlyCancellation(child) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return onlyCancellation(wrapped.Unwrap())
	}
	return false
}
