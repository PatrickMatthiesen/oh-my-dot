package shell

import (
	"os"
	"strings"
	"testing"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
)

func TestRequirementInspectionWithoutInstallation(t *testing.T) {
	oldLookup, oldModules := lookupRequirementCommand, listPowerShellModules
	t.Cleanup(func() { lookupRequirementCommand, listPowerShellModules = oldLookup, oldModules })
	lookupRequirementCommand = func(string) (string, error) { return "", os.ErrNotExist }
	listPowerShellModules = func() (map[string]bool, error) { return map[string]bool{"posh-git": true}, nil }
	features := []manifest.FeatureConfig{{Name: "oh-my-posh"}, {Name: "posh-git"}, {Name: "terminal-icons"}}
	warnings, err := CheckRequirementsForFeatures("powershell", features)
	if err != nil || len(warnings) != 2 {
		t.Fatalf("prerequisites %v %v", warnings, err)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "Install-Module Terminal-Icons") {
		t.Fatal("missing actionable setup")
	}
	for i := range features {
		features[i].Disabled = true
	}
	warnings, err = CheckRequirementsForFeatures("powershell", features)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("disabled prerequisite %v %v", warnings, err)
	}
}

func TestGroupRequirementsDistinguishSetupFromExecutables(t *testing.T) {
	oldLookup, oldModules := lookupRequirementCommand, listPowerShellModules
	t.Cleanup(func() { lookupRequirementCommand, listPowerShellModules = oldLookup, oldModules })
	lookupRequirementCommand = func(name string) (string, error) {
		if name == "az" {
			return "/bin/az", nil
		}
		if name != "register-python-argcomplete" {
			t.Fatalf("unexpected executable check for %s", name)
		}
		return "", os.ErrNotExist
	}
	listPowerShellModules = func() (map[string]bool, error) {
		t.Fatal("shell setup guidance must not trigger module inspection")
		return nil, nil
	}
	features := []manifest.FeatureConfig{{Name: "nvm"}, {Name: "az-completion"}, {Name: "gh-completion", Disabled: true}}
	warnings, err := CheckRequirementsForFeatures("bash", features)
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "register-python-argcomplete") {
		t.Fatalf("expected only the missing argcomplete helper: %v %v", warnings, err)
	}
}
