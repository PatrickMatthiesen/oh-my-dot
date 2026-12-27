package catalog

import "strings"

// Requirement describes a runtime prerequisite; configuring a feature never
// grants permission to install it or execute a package manager.
type Requirement struct {
	Kind        string // "command", "module", or "setup" for shell-specific guidance
	Name        string // Executable or PowerShell module name
	Instruction string // Explicit user-controlled setup guidance
}

// Requirements returns prerequisites for the feature and target shell.
func Requirements(feature, shell string) []Requirement {
	switch feature {
	case "nvm":
		if shell == "fish" {
			return []Requirement{{"setup", "NVM for Fish", "Install nvm.fish or use Bass with ~/.nvm/nvm.sh."}}
		}
		return []Requirement{{"setup", "NVM", "Install NVM with its shell script at ~/.nvm/nvm.sh."}}
	case "starship", "fzf", "zoxide", "atuin", "mise", "direnv",
		"gh-completion", "bun-completion", "pnpm-completion", "helm-completion",
		"kubectl-completion", "docker-completion", "terraform-completion", "gcloud-completion", "winget-completion":
		name := strings.TrimSuffix(feature, "-completion")
		return []Requirement{{"command", name, "Install " + name + " and make it available on PATH, then open a new shell."}}
	case "aws-completion":
		return []Requirement{
			{"command", "aws", "Install the AWS CLI and make it available on PATH."},
			{"command", "aws_completer", "Add the AWS CLI's aws_completer to PATH."},
		}
	case "az-completion":
		return []Requirement{
			{"command", "az", "Install the Azure CLI and make it available on PATH."},
			{"command", "register-python-argcomplete", "Install Python argcomplete and add register-python-argcomplete to PATH."},
		}
	case "powershell-psreadline":
		return []Requirement{{"module", "PSReadLine", "Run Install-Module PSReadLine -Scope CurrentUser, then open a new PowerShell session."}}
	case "oh-my-posh":
		return []Requirement{{"command", "oh-my-posh", "Install Oh My Posh using https://ohmyposh.dev/docs/installation, then open a new shell."}}
	case "posh-git":
		if shell == "powershell" {
			return []Requirement{{"module", "posh-git", "Run Install-Module posh-git -Scope CurrentUser, then open a new PowerShell session."}}
		}
	case "terminal-icons":
		if shell == "powershell" {
			return []Requirement{{"module", "Terminal-Icons", "Run Install-Module Terminal-Icons -Scope CurrentUser, then open a new PowerShell session."}}
		}
	}
	return nil
}
