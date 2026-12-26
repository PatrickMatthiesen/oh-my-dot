package doctor

import (
	"errors"
	"fmt"

	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/transport"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/fileops"
	internalgit "github.com/PatrickMatthiesen/oh-my-dot/internal/git"
)

// checkRepository runs once, independently of configured shells.
func checkRepository(ctx context) []result {
	repo, results := checkLocalRepository(ctx)
	if repo == nil {
		return results
	}
	defer repo.Close()
	origin := inspectOrigin(ctx, repo)
	return addResult(results, ctx, origin.diagnostic, nil)
}

func checkLocalRepository(ctx context) (*git.Repository, []result) {
	if !ctx.quiet {
		fileops.ColorPrintfn(fileops.Cyan, "\nChecking repository...")
	}
	var results []result
	repo, err := git.PlainOpen(ctx.repoPath)
	if err != nil {
		return nil, addResult(results, ctx, errorResult("Git repository", fmt.Sprintf("Cannot open %s: %v", ctx.repoPath, err), false), nil)
	}
	results = addResult(results, ctx, okResult("Git repository"), nil)

	// Use the same configuration resolution and validation as Commit, including
	// author overrides and repository, global, and system identity settings.
	options := &git.CommitOptions{}
	if err := options.Validate(repo); err != nil {
		message := fmt.Sprintf("Cannot prepare a commit: %v", err)
		if errors.Is(err, git.ErrMissingAuthor) {
			message = fmt.Sprintf("Missing Git author identity. Run git -C \"%s\" config user.name \"Your Name\" and git -C \"%s\" config user.email \"you@example.com\" (or set them with git config --global).", ctx.repoPath, ctx.repoPath)
		}
		results = addResult(results, ctx, errorResult("Git commit identity", message, false), nil)
	} else {
		results = addResult(results, ctx, okResult("Git commit identity"), nil)
	}
	return repo, results
}

type originInspection struct {
	diagnostic result
	refs       []*plumbing.Reference
	missing    bool
	skipped    bool
}

func inspectOrigin(ctx context, repo *git.Repository) originInspection {
	remote, err := repo.Remote("origin")
	if errors.Is(err, git.ErrRemoteNotFound) {
		return originInspection{missing: true, diagnostic: warningResult("Git remote", "No origin remote configured; local operations work, but push/pull require a remote.", false)}
	}
	if err != nil {
		return originInspection{diagnostic: warningResult("Git remote", fmt.Sprintf("Cannot inspect origin: %v", err), false)}
	}

	if len(remote.Config().URLs) == 0 {
		return originInspection{diagnostic: warningResult("Git remote", "Origin has no URL configured.", false)}
	}

	if ctx.offline {
		return originInspection{skipped: true, diagnostic: warningResult("Git remote read access", "Skipped (--offline); remote connectivity was not checked.", false)}
	}
	// Listing refs checks connectivity and read access, not push permission.
	// Bound the transport check so an unreachable remote cannot wait forever.
	// An empty remote was reached successfully and is ready for its first push.
	refs, err := internalgit.ListRemote(ctx.repoPath, remote.Config().URLs[0], 15)
	if err != nil && !errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return originInspection{diagnostic: warningResult("Git remote", fmt.Sprintf("Cannot access origin: %v. Local operations can continue.\n%s", err, internalgit.RemoteErrorHelp(err, remote.Config().URLs[0])), false)}
	}
	return originInspection{refs: refs, diagnostic: okResult("Git remote read access")}
}
