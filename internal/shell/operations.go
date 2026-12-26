package shell

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/catalog"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/fileops"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
)

// HelpersFileContent is the template content for the helpers.sh file
const HelpersFileContent = `#!/usr/bin/env sh
# oh-my-dot shell framework - helper functions
# Shared utilities for all shells

# Helper function to check if a command exists
omd_command_exists() {
    command -v "$1" >/dev/null 2>&1
}
`

// InitializeShellDirectory creates the directory structure for a shell
func InitializeShellDirectory(repoPath, shellName string) error {
	shellDir := GetShellDirectory(repoPath, shellName)

	// Create shell directory
	if err := os.MkdirAll(shellDir, 0755); err != nil {
		return fmt.Errorf("failed to create shell directory: %w", err)
	}

	// Create features subdirectory
	featuresDir := GetFeaturesDirectory(repoPath, shellName)
	if err := os.MkdirAll(featuresDir, 0755); err != nil {
		return fmt.Errorf("failed to create features directory: %w", err)
	}

	// Create lib directory (shared)
	libDir := filepath.Join(repoPath, "omd-shells", "lib")
	if err := os.MkdirAll(libDir, 0755); err != nil {
		return fmt.Errorf("failed to create lib directory: %w", err)
	}

	// Create helpers.sh if it doesn't exist
	helpersPath := filepath.Join(libDir, "helpers.sh")
	if _, err := os.Stat(helpersPath); os.IsNotExist(err) {
		if err := fileops.WriteTextFileLF(helpersPath, HelpersFileContent, 0644); err != nil {
			return fmt.Errorf("failed to create helpers.sh: %w", err)
		}
	}

	// Create empty enabled.json
	manifestPath := GetManifestPath(repoPath, shellName)
	emptyManifest := &manifest.FeatureManifest{
		Features: []manifest.FeatureConfig{},
	}
	if err := manifest.WriteManifest(manifestPath, emptyManifest); err != nil {
		return fmt.Errorf("failed to create manifest: %w", err)
	}

	// Create init script using the generator
	if err := RegenerateInitScript(repoPath, shellName); err != nil {
		return fmt.Errorf("failed to generate init script: %w", err)
	}

	return nil
}

// AddFeatureToShell adds a feature to a specific shell
func AddFeatureToShell(repoPath, shellName, featureName string, strategy string, onCommand []string, disabled bool, options map[string]any) error {
	return addFeatureToShell(repoPath, shellName, featureName, strategy, onCommand, disabled, options, nil)
}

// PreviewFeatureAddition checks the selected addition and reports its file changes.
func PreviewFeatureAddition(repoPath, shellName, featureName, strategy string, onCommand []string, disabled bool, options map[string]any, local bool) ([]FeatureFileChange, error) {
	preview := &featurePreview{}
	add := addFeatureToShell
	if local {
		add = addLocalFeatureToShell
	}
	err := add(repoPath, shellName, featureName, strategy, onCommand, disabled, options, preview)
	return preview.changes, err
}

func addFeatureToShell(repoPath, shellName, featureName, strategy string, onCommand []string, disabled bool, options map[string]any, preview *featurePreview) error {
	initialize := !ShellDirectoryExists(repoPath, shellName)
	manifestPath := GetManifestPath(repoPath, shellName)
	m := &manifest.FeatureManifest{Features: []manifest.FeatureConfig{}}
	if !initialize {
		var err error
		m, err = manifest.ParseManifest(manifestPath)
		if err != nil {
			return fmt.Errorf("failed to parse manifest: %w", err)
		}
	}

	// Get feature metadata from catalog
	metadata, inCatalog := catalog.GetFeature(featureName)

	// Determine strategy (use provided or default from catalog)
	if strategy == "" && inCatalog {
		strategy = metadata.DefaultStrategy
	}

	// Determine onCommand (use provided or default from catalog)
	if len(onCommand) == 0 && inCatalog && metadata.DefaultStrategy == "on-command" {
		onCommand = metadata.DefaultCommands
	}

	// Create feature config
	featureConfig := manifest.FeatureConfig{
		Name:      featureName,
		Strategy:  strategy,
		OnCommand: onCommand,
		Disabled:  disabled,
		Options:   options,
	}

	// Add to manifest
	if err := m.AddFeature(featureConfig); err != nil {
		return fmt.Errorf("failed to add feature to manifest: %w", err)
	}

	featurePath, err := GetFeatureFilePath(repoPath, shellName, featureName)
	if err != nil {
		return err
	}
	content, err := renderFeatureAddition(shellName, featureName, metadata, options)
	if err != nil {
		return fmt.Errorf("render feature template: %w", err)
	}
	if preview != nil {
		if err := preview.featureAddition(repoPath, shellName, initialize, manifestPath, featurePath, m, []byte(fileops.NormalizeLineEndings(content))); err != nil {
			return err
		}
		return preview.runtime(repoPath, shellName, m, false)
	}
	if initialize {
		if err := InitializeShellDirectory(repoPath, shellName); err != nil {
			return fmt.Errorf("failed to initialize shell directory: %w", err)
		}
	}
	if err := manifest.WriteManifest(manifestPath, m); err != nil {
		return fmt.Errorf("failed to write manifest: %w", err)
	}
	if err := fileops.WriteTextFileLF(featurePath, content, 0644); err != nil {
		return fmt.Errorf("failed to write feature template: %w", err)
	}

	// Regenerate init script to include the new feature
	if err := RegenerateInitScript(repoPath, shellName); err != nil {
		return fmt.Errorf("failed to regenerate init script: %w", err)
	}

	return nil
}

// RefreshFeatureTemplate refreshes a shared catalog implementation. Customized
// or older code requires explicit force; preparation never modifies files.
func RefreshFeatureTemplate(repoPath, shellName, featureName string, force ...bool) error {
	replace := len(force) > 0 && force[0]
	plan, err := PrepareFeatureRefresh(repoPath, shellName, featureName, replace)
	if err != nil {
		return err
	}
	return plan.Apply()
}

func renderFeatureAddition(shellName, featureName string, metadata catalog.FeatureMetadata, options map[string]any) (string, error) {
	if !catalog.HasFeatureTemplate(featureName, shellName) {
		return generateFeatureTemplate(shellName, featureName, metadata, options), nil
	}
	template, err := catalog.GetFeatureTemplate(featureName, shellName)
	if err != nil {
		return "", err
	}
	return catalog.RenderFeatureTemplate(template, featureName, shellName, options)
}

// generateFeatureTemplate creates a template feature file
func generateFeatureTemplate(shellName, featureName string, metadata catalog.FeatureMetadata, options map[string]any) string {
	description := featureName
	if metadata.Description != "" {
		description = metadata.Description
	}

	template := fmt.Sprintf(`# oh-my-dot feature: %s
# %s
# 
# Add your shell configuration below

`, featureName, description)

	// Add option comments if provided
	if len(options) > 0 {
		template += "# Configured options:\n"
		for _, key := range slices.Sorted(maps.Keys(options)) {
			template += fmt.Sprintf("#   %q: %q\n", key, fmt.Sprint(options[key]))
		}
		template += "\n"
	}

	return template
}

// RemoveFeatureFromShell removes a feature from a shell
func RemoveFeatureFromShell(repoPath, shellName, featureName string) error {
	return removeFeatureFromShell(repoPath, shellName, featureName, nil, false)
}

// PreviewSharedFeatureRemoval reports the effect of removing a shared feature.
// If cleanup is requested, it includes deletion of any unused shell integration.
func PreviewSharedFeatureRemoval(repoPath, shellName, featureName string, cleanup bool) ([]FeatureFileChange, error) {
	preview := &featurePreview{}
	err := removeFeatureFromShell(repoPath, shellName, featureName, preview, cleanup)
	return preview.changes, err
}

func removeFeatureFromShell(repoPath, shellName, featureName string, preview *featurePreview, cleanup bool) error {
	if err := ValidateSharedFeatureRemoval(repoPath, shellName, featureName); err != nil {
		return err
	}
	// Load manifest
	manifestPath := GetManifestPath(repoPath, shellName)
	originalManifest, err := readRuntimeFile(manifestPath)
	if err != nil {
		return err
	}
	m, err := manifest.ParseManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to parse manifest: %w", err)
	}

	// Remove from manifest
	if err := m.RemoveFeature(featureName); err != nil {
		return fmt.Errorf("failed to remove feature from manifest: %w", err)
	}
	featurePath, err := GetFeatureFilePath(repoPath, shellName, featureName)
	if err != nil {
		return err
	}
	originalScript, err := readRuntimeFile(featurePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if preview != nil {
		preview.scriptPath = featurePath
		preview.record(featurePath, originalScript, nil)
		if err := preview.recordManifest(manifestPath, originalManifest, m); err != nil {
			return err
		}
		if err := preview.runtime(repoPath, shellName, m, false); err != nil {
			return err
		}
		if cleanup {
			local, err := strictLocalManifest(GetLocalManifestPath(repoPath, shellName))
			if err != nil {
				return err
			}
			if len(manifest.MergeManifests(m, local).Features) == 0 {
				return preview.shellCleanup(repoPath, shellName, featurePath)
			}
		}
		return nil
	}
	scriptMode := os.FileMode(0644)
	if info, err := os.Lstat(featurePath); err == nil {
		scriptMode = info.Mode().Perm()
	}
	restore := func(cause error) error {
		manifestErr := restoreFeatureSnapshot(manifestPath, originalManifest, 0644)
		scriptErr := restoreFeatureSnapshot(featurePath, originalScript, scriptMode)
		return fmt.Errorf("remove shared feature: %w", errors.Join(cause, manifestErr, scriptErr, RegenerateInitScript(repoPath, shellName)))
	}

	// Write manifest
	if err := manifest.WriteManifest(manifestPath, m); err != nil {
		return restore(fmt.Errorf("failed to write manifest: %w", err))
	}

	if err := os.Remove(featurePath); err != nil && !os.IsNotExist(err) {
		return restore(fmt.Errorf("failed to delete feature file: %w", err))
	}

	// Regenerate init script to remove the feature
	if err := RegenerateInitScript(repoPath, shellName); err != nil {
		return restore(fmt.Errorf("failed to regenerate init script: %w", err))
	}

	return nil
}

// ValidateSharedFeatureRemoval refuses an ambiguous shared-to-local ownership
// conversion before writes. Remove the private override explicitly first so
// partial local settings are never silently turned into a standalone feature.
func ValidateSharedFeatureRemoval(repoPath, shellName, featureName string) error {
	if err := CheckLocalRuntimeTracking(repoPath); err != nil {
		return err
	}
	base, err := manifest.ParseManifest(GetManifestPath(repoPath, shellName))
	if err != nil {
		return err
	}
	if _, err := base.GetFeature(featureName); err != nil {
		return fmt.Errorf("feature %q is not shared in %s; use --local to remove a private feature", featureName, shellName)
	}
	local, err := strictLocalManifest(GetLocalManifestPath(repoPath, shellName))
	if err != nil {
		return err
	}
	if local != nil {
		if _, err := local.GetFeature(featureName); err == nil {
			return fmt.Errorf("feature %q has a private override in %s; remove it first with 'oh-my-dot feature remove %s --shell %s --local', then retry shared removal; no files were changed", featureName, shellName, featureName, shellName)
		}
	}
	return ValidateRuntimeScripts(repoPath, shellName)
}

// NeedsCleanup reports whether a shell has no effective features or user files.
// Local manifests and unrecognized files always prevent automatic cleanup.
func NeedsCleanup(repoPath, shellName string) (bool, error) {
	merged, err := manifest.ParseManifestWithLocal(GetManifestPath(repoPath, shellName), GetLocalManifestPath(repoPath, shellName))
	if err != nil {
		return false, fmt.Errorf("read effective features: %w", err)
	}
	if len(merged.Features) > 0 {
		return false, nil
	}
	return shellDirectoryCanBeRemoved(repoPath, shellName, "")
}

func shellDirectoryCanBeRemoved(repoPath, shellName, removedFeature string) (bool, error) {
	entries, err := os.ReadDir(GetShellDirectory(repoPath, shellName))
	if err != nil {
		return false, fmt.Errorf("inspect shell directory: %w", err)
	}
	initPath, err := GetInitScriptPath(repoPath, shellName)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return false, nil
		}
		switch entry.Name() {
		case filepath.Base(GetManifestPath(repoPath, shellName)), filepath.Base(initPath):
			if entry.IsDir() {
				return false, nil
			}
		case "features":
			if !entry.IsDir() {
				return false, nil
			}
			files, err := os.ReadDir(GetFeaturesDirectory(repoPath, shellName))
			if err != nil {
				return false, fmt.Errorf("inspect remaining feature files: %w", err)
			}
			for _, file := range files {
				if file.Name() != removedFeature {
					return false, nil
				}
			}
		default:
			return false, nil
		}
	}
	return true, nil
}

// CleanupShellDirectory removes only an unused generated shell directory.
// It never recursively deletes files and refuses cleanup if user content exists.
func CleanupShellDirectory(repoPath, shellName string) error {
	allowed, err := NeedsCleanup(repoPath, shellName)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("shell directory contains features or local files; preserving it")
	}
	initPath, err := GetInitScriptPath(repoPath, shellName)
	if err != nil {
		return err
	}
	for _, path := range []string{GetFeaturesDirectory(repoPath, shellName), initPath, GetManifestPath(repoPath, shellName), GetShellDirectory(repoPath, shellName)} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove unused generated path: %w", err)
		}
	}
	return nil
}

// EnableFeatureWithOptions enables a disabled feature and optionally updates its configuration
func EnableFeatureWithOptions(repoPath, shellName, featureName, strategy string, onCommand []string) error {
	manifestPath := GetManifestPath(repoPath, shellName)
	m, err := manifest.ParseManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to parse manifest: %w", err)
	}

	err = m.UpdateFeature(featureName, func(f *manifest.FeatureConfig) {
		f.Disabled = false
		if strategy != "" {
			f.Strategy = strategy
		}
		if len(onCommand) > 0 {
			f.OnCommand = onCommand
		}
	})
	if err != nil {
		return err
	}

	if err := manifest.WriteManifest(manifestPath, m); err != nil {
		return err
	}

	// Regenerate init script to include the enabled feature
	return RegenerateInitScript(repoPath, shellName)
}

// EnableFeature enables a disabled feature
func EnableFeature(repoPath, shellName, featureName string) error {
	manifestPath := GetManifestPath(repoPath, shellName)
	m, err := manifest.ParseManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to parse manifest: %w", err)
	}

	err = m.UpdateFeature(featureName, func(f *manifest.FeatureConfig) {
		f.Disabled = false
	})
	if err != nil {
		return err
	}

	if err := manifest.WriteManifest(manifestPath, m); err != nil {
		return err
	}

	// Regenerate init script to include the enabled feature
	return RegenerateInitScript(repoPath, shellName)
}

// DisableFeature disables a feature
func DisableFeature(repoPath, shellName, featureName string) error {
	manifestPath := GetManifestPath(repoPath, shellName)
	m, err := manifest.ParseManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to parse manifest: %w", err)
	}

	err = m.UpdateFeature(featureName, func(f *manifest.FeatureConfig) {
		f.Disabled = true
	})
	if err != nil {
		return err
	}

	if err := manifest.WriteManifest(manifestPath, m); err != nil {
		return err
	}

	// Regenerate init script to exclude the disabled feature
	return RegenerateInitScript(repoPath, shellName)
}

// ListShellsWithFeatures returns a list of shells that have been initialized
func ListShellsWithFeatures(repoPath string) ([]string, error) {
	omdShellsDir := filepath.Join(repoPath, "omd-shells")

	// Check if omd-shells directory exists
	if _, err := os.Stat(omdShellsDir); os.IsNotExist(err) {
		return []string{}, nil
	}

	// Read directory
	entries, err := os.ReadDir(omdShellsDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read omd-shells directory: %w", err)
	}

	var shells []string
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "lib" {
			// Verify it's a valid shell by checking if enabled.json exists
			manifestPath := GetManifestPath(repoPath, entry.Name())
			if _, err := os.Stat(manifestPath); err == nil {
				shells = append(shells, entry.Name())
			}
		}
	}

	return shells, nil
}
