package doctor

import "github.com/PatrickMatthiesen/oh-my-dot/internal/fileops"

func registeredChecks() []check {
	return []check{
		{run: checkDirectoryStructure},
		{run: checkManifest},
		{run: checkLocalOverride},
		{run: checkFeatureFiles},
		{run: checkModulePrerequisites},
		{run: checkLineEndings},
		{run: checkProfileHooks},
		{run: checkInitScriptSyntax},
	}
}

func runChecks(repoPath string, shellsToCheck []string, fix bool) []result {
	return runChecksWithOptions(repoPath, shellsToCheck, fix, false, false)
}

func runChecksWithOptions(repoPath string, shellsToCheck []string, fix, quiet, offline bool) []result {
	ctx := context{repoPath: repoPath, fix: fix, quiet: quiet, offline: offline}
	allResults := checkRepository(ctx)
	allResults = append(allResults, checkLinkings(ctx)...)
	return append(allResults, checkShells(ctx, shellsToCheck)...)
}

func checkShells(ctx context, shellsToCheck []string) []result {
	var results []result
	for _, shellName := range shellsToCheck {
		if !ctx.quiet {
			fileops.ColorPrintfn(fileops.Cyan, "\nChecking %s shell...", shellName)
		}

		ctx.shellName = shellName
		for _, check := range registeredChecks() {
			results = append(results, check.run(ctx)...)
		}
	}

	return results
}
