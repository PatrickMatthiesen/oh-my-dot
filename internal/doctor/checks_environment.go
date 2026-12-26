package doctor

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/fileops"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/hooks"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func checkLocalOverride(ctx context) []result {
	var results []result

	localManifestPath := shell.GetLocalManifestPath(ctx.repoPath, ctx.shellName)
	if _, err := os.Stat(localManifestPath); os.IsNotExist(err) {
		return results
	}

	if err := manifest.ValidateLocalManifest(localManifestPath); err != nil {
		return addResult(results, ctx, errorResult("Local override security", fmt.Sprintf("Unsafe: %v", err), false), nil)
	}

	if _, err := manifest.ParseManifest(localManifestPath); err != nil {
		return addResult(results, ctx, errorResult("Local override validity", fmt.Sprintf("Invalid: %v", err), false), nil)
	}

	return addResult(results, ctx, okResult("Local override"), nil)
}

func checkProfileHooks(ctx context) []result {
	var results []result

	shellConfig, ok := shell.GetShellConfig(ctx.shellName)
	if !ok {
		return addResult(results, ctx, warningResult("Profile hook", "Shell not supported for hook checking", false), nil)
	}

	if !shell.IsShellExecutableAvailable(ctx.shellName) {
		return addResult(results, ctx, warningResult("Profile hook", fmt.Sprintf("%s executable not found; skipping hook check", shellConfig.Name), false), nil)
	}

	profilePath, err := shell.ResolveProfilePath(shellConfig)
	if err != nil {
		return addResult(results, ctx, warningResult("Profile hook", fmt.Sprintf("Cannot resolve profile: %v", err), false), nil)
	}

	hasHook, err := hooks.HasHook(profilePath)
	if err != nil {
		return addResult(results, ctx, errorResult("Profile hook", fmt.Sprintf("Cannot check hook: %v", err), false), nil)
	}

	if !hasHook {
		return addResult(
			results,
			ctx,
			errorResult("Profile hook", fmt.Sprintf("Hook missing in %s", profilePath), true).withRepair("insert hook in "+profilePath),
			func() (string, error) {
				initScriptPath, err := shell.GetInitScriptPath(ctx.repoPath, ctx.shellName)
				if err != nil {
					return "", fmt.Errorf("resolve init script path: %w", err)
				}

				hookContent := hooks.GenerateHook(ctx.shellName, initScriptPath)
				added, err := hooks.InsertHook(profilePath, hookContent)
				if err != nil {
					return "", fmt.Errorf("insert hook: %w", err)
				}
				if !added {
					return "", fmt.Errorf("hook was not inserted")
				}

				return fmt.Sprintf("Added hook to %s", profilePath), nil
			},
		)
	}

	initScriptPath, pathErr := shell.GetInitScriptPath(ctx.repoPath, ctx.shellName)
	if pathErr != nil {
		return addResult(results, ctx, errorResult("Profile hook", pathErr.Error(), false), nil)
	}
	expected := hooks.GenerateHook(ctx.shellName, initScriptPath)
	matches, matchErr := hooks.HookMatches(profilePath, expected)
	if matchErr != nil {
		return addResult(results, ctx, errorResult("Profile hook", matchErr.Error(), false), nil)
	}
	if !matches {
		return addResult(results, ctx, errorResult("Profile hook", "Managed block points to a different init script; run apply to update it.", true).withRepair("update hook in "+profilePath), func() (string, error) {
			if err := hooks.ReplaceHook(profilePath, expected); err != nil {
				return "", err
			}
			return "Updated the managed hook; other profile content was preserved", nil
		})
	}
	return addResult(results, ctx, okResult("Profile hook"), nil)
}

func checkInitScriptSyntax(ctx context) []result {
	var results []result

	initScriptPath, err := shell.GetInitScriptPath(ctx.repoPath, ctx.shellName)
	if err != nil {
		return results
	}

	executable, err := shell.ResolveShellExecutable(ctx.shellName)
	if err != nil {
		return addResult(results, ctx, warningResult("Init script syntax", fmt.Sprintf("%s executable not found; skipping syntax check", ctx.shellName), false), nil)
	}

	if _, err := os.Stat(initScriptPath); os.IsNotExist(err) {
		return initRepair(results, ctx, "Init script", "File missing: "+initScriptPath)
	}

	results = addResult(results, ctx, okResult("Init script"), nil)

	cmd := initScriptSyntaxCommand(ctx.shellName, executable, initScriptPath)
	if cmd == nil {
		return results
	}

	output, err := cmd.CombinedOutput()
	if err != nil && !ctx.fix {
		// Doctor fixes line endings before checking syntax. Preview that same
		// input without replacing a valid script just because it contains CRLF.
		if data, readErr := os.ReadFile(initScriptPath); readErr == nil && strings.Contains(string(data), "\r") {
			normalized := exec.Command(executable, "-n")
			normalized.Stdin = strings.NewReader(fileops.NormalizeLineEndings(string(data)))
			output, err = normalized.CombinedOutput()
		}
	}
	if err != nil {
		// A shell that failed to start or was interrupted did not diagnose
		// the script. Never overwrite it on that basis.
		if exit, ok := err.(*exec.ExitError); !ok || !exit.Exited() {
			message := fmt.Sprintf("Cannot run %s syntax check: %v", ctx.shellName, err)
			return addResult(results, ctx, errorResult("Init script syntax", message, false), nil)
		}
		syntaxMessage := fmt.Sprintf("Syntax error: %s", strings.TrimSpace(string(output)))
		return initRepair(results, ctx, "Init script syntax", syntaxMessage)
	}

	return addResult(results, ctx, okResult("Init script syntax"), nil)
}

func initRepair(results []result, ctx context, name, message string) []result {
	files, err := shell.PreviewRuntimeScripts(ctx.repoPath, ctx.shellName)
	if err != nil {
		return addResult(results, ctx, errorResult(name, message+". Cannot regenerate: "+err.Error(), false), nil)
	}
	var actions []string
	for _, file := range files {
		if file.Action != "Unchanged" {
			actions = append(actions, strings.ToLower(file.Action)+" "+file.Path)
		}
	}
	item := errorResult(name, message, len(actions) > 0).withRepair(strings.Join(actions, ", "))
	return addResult(results, ctx, item, func() (string, error) {
		if err := shell.RegenerateInitScript(ctx.repoPath, ctx.shellName); err != nil {
			return "", fmt.Errorf("regenerate init script: %w", err)
		}
		return "Regenerated " + ctx.shellName + " runtime", nil
	})
}

func initScriptSyntaxCommand(shellName, executable, initScriptPath string) *exec.Cmd {
	switch shellName {
	case "bash", "zsh", "fish", "posix":
		return exec.Command(executable, "-n", shellValidationPath(initScriptPath))
	default:
		return nil
	}
}

func shellValidationPath(path string) string {
	return shellValidationPathForGOOS(runtime.GOOS, path)
}

func shellValidationPathForGOOS(goos, path string) string {
	if goos == "windows" {
		return strings.ReplaceAll(path, "\\", "/")
	}

	return path
}
