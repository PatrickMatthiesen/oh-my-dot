package doctor

import (
	"slices"

	"github.com/go-git/go-git/v6"

	internalgit "github.com/PatrickMatthiesen/oh-my-dot/internal/git"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

// StatusReport is the versioned snapshot produced by the status command.
type StatusReport struct {
	SchemaVersion   int              `json:"schemaVersion"`
	RepoPath        string           `json:"repoPath"`
	Git             GitStatus        `json:"git"`
	LinkedFileDrift *int             `json:"linkedFileDrift"` // Nil when registrations cannot be inspected.
	Doctor          DiagnosticCounts `json:"doctor"`
	Shells          []ShellStatus    `json:"shells"`
}

// GitStatus describes the local worktree and its relationship to origin.
type GitStatus struct {
	Worktree string `json:"worktree"` // clean, dirty, or unknown.
	Origin   string `json:"origin"`   // up-to-date, ahead, behind, diverged, no-remote, or unknown.
}

// DiagnosticCounts summarizes the doctor checks run for status.
type DiagnosticCounts struct {
	Warnings int `json:"warnings"`
	Errors   int `json:"errors"`
}

// ShellStatus describes the effective feature configuration for a shell.
type ShellStatus struct {
	Name     string         `json:"name"`
	Features *FeatureCounts `json:"features"` // Nil when the shared manifest cannot be read.
}

// FeatureCounts summarizes the features in a shell's merged manifest.
type FeatureCounts struct {
	Enabled  int `json:"enabled"`
	Disabled int `json:"disabled"`
}

// InspectStatus collects a read-only status snapshot without presentation output.
func InspectStatus(repoPath string, shells []string, offline bool) StatusReport {
	ctx := context{repoPath: repoPath, quiet: true, offline: offline}
	shells = slices.Compact(slices.Sorted(slices.Values(shells)))
	report := StatusReport{
		SchemaVersion: 1,
		RepoPath:      repoPath,
		Git:           GitStatus{Worktree: "unknown", Origin: "unknown"},
		Shells:        make([]ShellStatus, 0, len(shells)),
	}
	repo, results := checkLocalRepository(ctx)
	if repo != nil {
		defer repo.Close()
		report.Git.Worktree = worktreeState(repo)
		origin := inspectOrigin(ctx, repo)
		switch {
		case origin.missing:
			report.Git.Origin = "no-remote"
		case origin.diagnostic.status == statusOK:
			state, _ := internalgit.CompareRemoteRefs(repo, origin.refs)
			report.Git.Origin = originState(state)
		case !origin.skipped:
			results = append(results, origin.diagnostic)
		}
	}
	linkResults, drift := inspectLinkings(ctx)
	report.LinkedFileDrift = drift
	results = append(results, linkResults...)
	results = append(results, checkShells(ctx, shells)...)
	counts := countResults(results)
	report.Doctor = DiagnosticCounts{Warnings: counts.warningCount, Errors: counts.errorCount}

	for _, name := range shells {
		item := ShellStatus{Name: name}
		merged, err := manifest.ParseManifestWithLocal(shell.GetManifestPath(repoPath, name), shell.GetLocalManifestPath(repoPath, name))
		if err == nil {
			enabled := len(merged.GetEnabledFeatures())
			item.Features = &FeatureCounts{Enabled: enabled, Disabled: len(merged.Features) - enabled}
		}
		report.Shells = append(report.Shells, item)
	}
	return report
}

func worktreeState(repo *git.Repository) string {
	worktree, err := repo.Worktree()
	if err != nil {
		return "unknown"
	}
	status, err := worktree.Status()
	if err != nil {
		return "unknown"
	}
	if status.IsClean() {
		return "clean"
	}
	return "dirty"
}

func originState(state internalgit.RemoteSyncState) string {
	switch state {
	case internalgit.RemoteSyncUpToDate:
		return "up-to-date"
	case internalgit.RemoteSyncLocalAhead:
		return "ahead"
	case internalgit.RemoteSyncRemoteAhead, internalgit.RemoteSyncRemoteSignificantlyAhead:
		return "behind"
	case internalgit.RemoteSyncDiverged:
		return "diverged"
	default:
		return "unknown"
	}
}
