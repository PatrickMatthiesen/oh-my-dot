package catalog

import (
	"fmt"
	"slices"
)

// Group describes an ordered preset. Only individual members are persisted.
type Group struct {
	Name        string   // Stable CLI identifier.
	Description string   // Short description for discovery.
	Members     []string // Catalog feature names in installation order.
}

// Groups returns the curated presets in display order.
func Groups() []Group {
	return []Group{
		{"devops", "Kubernetes, Docker, Terraform, AWS and Google Cloud completions", []string{
			"kubectl-completion", "docker-completion", "terraform-completion", "aws-completion", "gcloud-completion",
		}},
		{"environments", "Tool versions and per-directory environments", []string{"mise", "direnv"}},
		{"navigation", "Fuzzy search, directory jumps and history search", []string{"fzf", "zoxide", "atuin"}},
		{"node-dev", "Node version management and Bun and pnpm completions", []string{"nvm", "bun-completion", "pnpm-completion"}},
		{"powershell-productivity", "PowerShell aliases, editing, icons, Git and WinGet", []string{
			"powershell-aliases", "powershell-psreadline", "terminal-icons", "posh-git", "winget-completion",
		}},
		{"prompt-and-ui", "Oh My Posh with directory icons on PowerShell", []string{"terminal-icons", "oh-my-posh"}},
	}
}

// ResolveGroup expands a preset in declaration order, keeping the first
// occurrence of each member and collecting its supported target shells.
func ResolveGroup(name string) ([]FeatureMetadata, []string, error) {
	for _, group := range Groups() {
		if group.Name != name {
			continue
		}
		var features []FeatureMetadata
		var shells []string
		seen := map[string]bool{}
		for _, member := range group.Members {
			if seen[member] {
				continue
			}
			seen[member] = true
			feature, ok := GetFeature(member)
			if !ok {
				return nil, nil, fmt.Errorf("group %q references unknown feature %q", name, member)
			}
			features = append(features, feature)
			for _, target := range feature.SupportedShells {
				if !slices.Contains(shells, target) {
					shells = append(shells, target)
				}
			}
		}
		return features, shells, nil
	}
	return nil, nil, fmt.Errorf("unknown feature group %q (see feature group list)", name)
}
