package catalog

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPowerShellIntegrations(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("PowerShell unavailable")
	}
	root := t.TempDir()
	var script strings.Builder
	script.WriteString("$ErrorActionPreference = 'Stop'\n")
	for _, tt := range []struct{ name, args string }{
		{"starship", "init powershell"}, {"zoxide", "init powershell"},
		{"gh-completion", "completion -s powershell"}, {"helm-completion", "completion powershell"},
		{"pnpm-completion", "completion pwsh"},
	} {
		code, err := GetFeatureTemplate(tt.name, "powershell")
		if err != nil {
			t.Fatal(err)
		}
		tool := strings.TrimSuffix(tt.name, "-completion")
		fmt.Fprintf(&script, "function %s { if (($args -join ' ') -ne '%s') { throw 'wrong arguments for %s' }; $global:LASTEXITCODE = 0; '$loaded = $true' }\n", tool, tt.args, tool)
		fmt.Fprintf(&script, "$loaded = $false\n%s\nif (-not $loaded) { throw 'did not source %s' }\n", code, tt.name)
	}
	path := filepath.Join(root, "hooks.ps1")
	if err := os.WriteFile(path, []byte(script.String()), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-File", path)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("load PowerShell integrations: %s %v", out, err)
	}
}

func TestBuiltInGroups(t *testing.T) {
	seen := map[string]bool{}
	for _, group := range Groups() {
		if seen[group.Name] || len(group.Members) == 0 {
			t.Fatalf("duplicate or empty group %s", group.Name)
		}
		seen[group.Name] = true
		features, targets, err := ResolveGroup(group.Name)
		if err != nil || len(features) != len(group.Members) || len(targets) == 0 {
			t.Fatalf("invalid group %s: %v %v", group.Name, features, err)
		}
		for i, member := range features {
			if member.Name != group.Members[i] {
				t.Fatalf("unexpected member %s at %s[%d]", member.Name, group.Name, i)
			}
			for _, target := range member.SupportedShells {
				if !slices.Contains(targets, target) || !HasFeatureTemplate(member.Name, target) {
					t.Errorf("missing support for %s on %s", member.Name, target)
				}
			}
		}
	}
}

func TestExpandedCatalog(t *testing.T) {
	for _, name := range []string{"starship", "fzf", "zoxide", "atuin", "mise", "direnv", "gh-completion", "bun-completion", "pnpm-completion", "helm-completion", "az-completion"} {
		t.Run(name, func(t *testing.T) {
			member, ok := GetFeature(name)
			if !ok || member.Name != name || member.Category == "" || member.DefaultStrategy != "eager" || len(member.SupportedShells) == 0 {
				t.Fatalf("invalid metadata: %+v", member)
			}
			for _, target := range member.SupportedShells {
				req := Requirements(name, target)
				if len(req) == 0 || req[0].Name != strings.TrimSuffix(name, "-completion") || req[0].Instruction == "" {
					t.Fatalf("unexpected prerequisites for %s: %v", target, req)
				}
				source, err := GetFeatureTemplate(name, target)
				if err != nil {
					t.Fatal(err)
				}
				code, err := RenderFeatureTemplate(source, name, target, nil)
				if name == "gh-completion" && !strings.Contains(code, "gh completion -s "+target) {
					t.Errorf("missing GitHub CLI shell selector for %s", target)
				}
				if err != nil || strings.HasPrefix(code, "#!") || !strings.Contains(code, req[0].Name) || strings.Contains(code, "{{") {
					t.Errorf("invalid %s template: %q %v", target, code, err)
				}
			}
		})
	}
}
