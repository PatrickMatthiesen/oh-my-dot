package shell

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
)

// FeatureFileChange describes the resulting file change in a feature preview.
type FeatureFileChange struct {
	Path   string // File affected by the operation.
	Action string // Create, Update, Delete, or Unchanged.
}

// featurePreview supplies the proposed implementation when rendering init
// scripts and records the differences without changing the filesystem.
type featurePreview struct {
	changes    []FeatureFileChange
	scriptPath string
	script     []byte
}

func (preview *featurePreview) record(path string, before, after []byte) {
	action := "Unchanged"
	switch {
	case before == nil && after != nil:
		action = "Create"
	case before != nil && after == nil:
		action = "Delete"
	case !bytes.Equal(before, after):
		action = "Update"
	}
	preview.changes = append(preview.changes, FeatureFileChange{Path: path, Action: action})
}

func (preview *featurePreview) readScript(path string) ([]byte, error) {
	if preview != nil && path == preview.scriptPath {
		if preview.script == nil {
			return nil, &os.PathError{Op: "read", Path: path, Err: os.ErrNotExist}
		}
		return preview.script, nil
	}
	return readRuntimeFile(path)
}

func (preview *featurePreview) recordManifest(path string, original []byte, updated *manifest.FeatureManifest) error {
	data, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return err
	}
	preview.record(path, original, append(data, '\n'))
	return nil
}

func (preview *featurePreview) runtime(repoPath, shellName string, proposed *manifest.FeatureManifest, local bool) error {
	base, private, err := runtimeManifests(repoPath, shellName, proposed, local)
	if err != nil {
		return err
	}
	return prepareRuntimeScripts(repoPath, shellName, base, private, preview)
}

func (preview *featurePreview) featureAddition(repoPath, shellName string, initialize bool, manifestPath, scriptPath string, updated *manifest.FeatureManifest, script []byte) error {
	directories := []string{filepath.Dir(scriptPath)}
	if initialize {
		directories = append(directories, filepath.Join(repoPath, "omd-shells", "lib"))
	}
	for _, directory := range directories {
		if info, err := os.Stat(directory); err == nil && !info.IsDir() {
			return fmt.Errorf("feature directory is not a directory: %s", directory)
		} else if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("inspect feature directory: %w", err)
		}
	}
	original, err := readRuntimeFile(manifestPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := preview.recordManifest(manifestPath, original, updated); err != nil {
		return err
	}
	currentScript, err := readRuntimeFile(scriptPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	preview.scriptPath, preview.script = scriptPath, script
	preview.record(scriptPath, currentScript, script)
	if initialize {
		helpers := filepath.Join(repoPath, "omd-shells", "lib", "helpers.sh")
		if _, err := os.Stat(helpers); os.IsNotExist(err) {
			preview.record(helpers, nil, []byte(HelpersFileContent))
		}
	}
	return nil
}

func (preview *featurePreview) shellCleanup(repoPath, shellName, removedFeature string) error {
	allowed, err := shellDirectoryCanBeRemoved(repoPath, shellName, filepath.Base(removedFeature))
	if err != nil || !allowed {
		return err
	}
	initPath, err := GetInitScriptPath(repoPath, shellName)
	if err != nil {
		return err
	}
	for _, path := range []string{GetManifestPath(repoPath, shellName), initPath} {
		preview.changes = slices.DeleteFunc(preview.changes, func(change FeatureFileChange) bool { return change.Path == path })
		data, err := readRuntimeFile(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if data != nil {
			preview.record(path, data, nil)
		}
	}
	return nil
}

// Preview reports the files affected by a prepared configuration or refresh.
func (plan *FeatureConfigurationPlan) Preview() ([]FeatureFileChange, error) {
	preview := &featurePreview{}
	if !plan.Changed {
		return []FeatureFileChange{{Path: plan.manifestPath, Action: "Unchanged"}, {Path: plan.featurePath, Action: "Unchanged"}}, nil
	}
	var proposed *manifest.FeatureManifest
	if plan.refreshOnly {
		preview.changes = append(preview.changes, FeatureFileChange{Path: plan.manifestPath, Action: "Unchanged"})
	} else {
		proposed = plan.updatedManifest
		if err := preview.recordManifest(plan.manifestPath, plan.originalManifest, proposed); err != nil {
			return nil, err
		}
	}
	preview.scriptPath, preview.script = plan.featurePath, plan.updatedScript
	if plan.removeScript {
		preview.script = nil
	}
	preview.record(plan.featurePath, plan.originalScript, preview.script)
	err := preview.runtime(plan.repoPath, plan.shellName, proposed, plan.local)
	return preview.changes, err
}

// Preview reports the manifest and init changes for a prepared load setting.
func (plan *FeatureLoadPlan) Preview() ([]FeatureFileChange, error) {
	if !plan.Changed {
		return []FeatureFileChange{{Path: plan.path, Action: "Unchanged"}}, nil
	}
	preview := &featurePreview{}
	if err := preview.recordManifest(plan.path, plan.original, plan.updated); err != nil {
		return nil, err
	}
	err := preview.runtime(plan.repoPath, plan.shellName, plan.updated, plan.local)
	return preview.changes, err
}

// Preview reports the files affected by a prepared private feature removal.
func (plan *LocalFeatureRemovalPlan) Preview() ([]FeatureFileChange, error) {
	if !plan.Changed {
		return []FeatureFileChange{{Path: plan.manifestPath, Action: "Unchanged"}}, nil
	}
	preview := &featurePreview{scriptPath: plan.scriptPath}
	if err := preview.recordManifest(plan.manifestPath, plan.originalManifest, plan.updatedManifest); err != nil {
		return nil, err
	}
	if plan.scriptPath != "" {
		preview.record(plan.scriptPath, plan.originalScript, nil)
	}
	err := preview.runtime(plan.repoPath, plan.shellName, plan.updatedManifest, true)
	return preview.changes, err
}
