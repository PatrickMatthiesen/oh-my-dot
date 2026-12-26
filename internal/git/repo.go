package git

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/go-git/go-git/v6/plumbing/transport"
	"github.com/spf13/viper"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/fileops"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/repopath"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

// RemoteSyncState describes local/remote relationship for the current branch.
type RemoteSyncState string

const (
	// RemoteSyncUpToDate indicates local and remote point to the same commit.
	RemoteSyncUpToDate RemoteSyncState = "up-to-date"
	// RemoteSyncRemoteAhead indicates remote contains commits missing locally.
	RemoteSyncRemoteAhead RemoteSyncState = "remote-ahead"
	// RemoteSyncRemoteSignificantlyAhead indicates local is at least 100 commits behind remote.
	RemoteSyncRemoteSignificantlyAhead RemoteSyncState = "remote-significantly-ahead"
	// RemoteSyncLocalAhead indicates local contains commits missing on remote.
	RemoteSyncLocalAhead RemoteSyncState = "local-ahead"
	// RemoteSyncDiverged indicates both sides contain unique commits.
	RemoteSyncDiverged RemoteSyncState = "diverged"
)

var maxAncestorSearchDepth = 100

// SetMaxAncestorSearchDepthForTesting overrides the remote sync ancestor search depth.
// It returns a restore function so tests can reset the previous value.
func SetMaxAncestorSearchDepthForTesting(depth int) func() {
	original := maxAncestorSearchDepth
	maxAncestorSearchDepth = depth

	return func() {
		maxAncestorSearchDepth = original
	}
}

// Check if folder has git repo
func IsGitRepo(path string) bool {
	_, err := git.PlainOpen(path)
	return err == nil
}

// GetWorktree returns the worktree of the git repository located at the specified path.
func GetWorktree(rootGitRepoPath string) (*git.Worktree, error) {
	r, err := GetRepository(rootGitRepoPath)
	if err != nil {
		return nil, err
	}

	worktree, err := r.Worktree()
	if err != nil {
		return nil, fmt.Errorf("failed to get worktree: %w", err)
	}

	return worktree, nil
}

// GetRepository opens the git repository located at the specified path.
func GetRepository(rootGitRepoPath string) (*git.Repository, error) {
	r, err := git.PlainOpen(rootGitRepoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open repository: %w", err)
	}

	return r, nil
}

// InitGitRepo initializes a new git repository at the specified path,
// with an optional remote URL and bare repository flag.
// If a remote URL is provided and the remote repository exists, it clones the repository.
// Clone failures are returned; local repositories are initialized when no remote is supplied.
func InitGitRepo(rootGitRepoPath string, remoteUrl string, opts ...bool) (*git.Repository, error) {
	bare := false
	if len(opts) > 0 {
		bare = opts[0]
	}

	// If a remote URL is provided, try to clone the repository first
	if remoteUrl != "" && !bare {
		// Clone into a temporary sibling so failures never leave a partial repository.
		parent := filepath.Dir(rootGitRepoPath)
		if err := os.MkdirAll(parent, 0755); err != nil {
			return nil, fmt.Errorf("create repository parent: %w", err)
		}
		if entries, err := os.ReadDir(rootGitRepoPath); err == nil && len(entries) != 0 {
			return nil, fmt.Errorf("destination %s is not empty; reuse the existing repository or choose another folder", rootGitRepoPath)
		} else if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("inspect destination: %w", err)
		}
		temp, err := os.MkdirTemp(parent, ".omd-clone-")
		if err != nil {
			return nil, fmt.Errorf("create clone directory: %w", err)
		}
		defer os.RemoveAll(temp)
		var cloned *git.Repository
		if IsSSHRemote(remoteUrl) {
			cloned, err = CloneSSH(temp, remoteUrl)
		} else {
			cloned, err = clonePreservingUnbornHead(temp, remoteUrl, RemoteClientOptions(parent, remoteUrl))
		}
		if err != nil {
			return nil, fmt.Errorf("clone repository: %w\n%s", err, RemoteErrorHelp(err, remoteUrl))
		}
		// go-git keeps pack and lazy-index descriptors open until Close. They
		// prevent moving the verified clone on Windows, and must also close
		// before a failed attempt's temporary directory is removed.
		cloneClosed := false
		defer func() {
			if !cloneClosed {
				_ = cloned.Close()
			}
		}()
		head, err := cloned.Head()
		if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return nil, fmt.Errorf("inspect cloned repository HEAD: %w", err)
		}
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			refs, refErr := cloned.References()
			if refErr != nil {
				return nil, fmt.Errorf("inspect cloned references: %w", refErr)
			}
			populated := false
			refErr = refs.ForEach(func(ref *plumbing.Reference) error {
				if ref.Type() == plumbing.HashReference && (ref.Name().IsBranch() || ref.Name().IsRemote()) {
					populated = true
				}
				return nil
			})
			if refErr != nil {
				return nil, fmt.Errorf("inspect cloned references: %w", refErr)
			}
			if populated {
				return nil, fmt.Errorf("remote contains commits but its default branch could not be checked out; repair the remote default branch before retrying")
			}
		}
		if err == nil {
			if _, err := cloned.CommitObject(head.Hash()); err != nil {
				return nil, fmt.Errorf("verify cloned commit: %w", err)
			}
		}
		if err := cloned.Close(); err != nil {
			return nil, fmt.Errorf("close verified clone before moving: %w", err)
		}
		cloneClosed = true
		if err := os.Remove(rootGitRepoPath); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("replace empty destination: %w", err)
		}
		if err := os.Rename(temp, rootGitRepoPath); err != nil {
			return nil, fmt.Errorf("move cloned repository: %w", err)
		}
		return GetRepository(rootGitRepoPath)
	}

	// Fall back to creating a new empty repository
	r, err := git.PlainInit(rootGitRepoPath, bare)
	if err != nil {
		return nil, err
	}

	// Only set up the remote if a URL was provided
	if remoteUrl != "" {
		_, err = r.CreateRemote(&config.RemoteConfig{
			Name: "origin",
			URLs: []string{remoteUrl},
		})
		if err != nil {
			return nil, err
		}
	}

	return r, nil
}

// InitFromExistingRepo initializes a git repository from an existing repository located at the specified path.
func InitFromExistingRepo(rootGitRepoPath string) error {
	r, err := git.PlainOpen(rootGitRepoPath)
	if err != nil {
		return err
	}

	// set remote in config
	remote, err := r.Remote("origin")
	if err != nil {
		if errors.Is(err, git.ErrRemoteNotFound) {
			viper.Set("remote-url", "")
			return nil
		}
		return fmt.Errorf("inspect origin: %w", err)
	}

	remoteConfig := remote.Config()
	if len(remoteConfig.URLs) == 0 {
		return fmt.Errorf("origin has no URL configured")
	}
	viper.Set("remote-url", remoteConfig.URLs[0])

	return nil
}

// HasOriginRemote reports whether the configured repository has an origin remote.
func HasOriginRemote() (bool, error) {
	repoPath := viper.GetString("repo-path")
	if repoPath == "" {
		return false, fmt.Errorf("repository path is not set")
	}

	r, err := git.PlainOpen(repoPath)
	if err != nil {
		return false, fmt.Errorf("failed to open repository: %w", err)
	}

	if _, err := r.Remote("origin"); err != nil {
		if errors.Is(err, git.ErrRemoteNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("failed to inspect origin remote: %w", err)
	}

	return true, nil
}

// LinkAndAddFile takes a file path as an argument, makes a hard-link to the git repo and adds the file to the git repo.
func LinkAndAddFile(file string) error {
	return LinkAndAddFileAs(file, filepath.Base(file))
}

// LinkAndAddFileAs hard-links file into the repository under a portable relative key and stages it.
func LinkAndAddFileAs(file, key string) error {
	repoPath := viper.GetString("repo-path")
	if err := repopath.CheckAvailable(repoPath, key); err != nil {
		return fmt.Errorf("cannot add %s: %w", file, err)
	}
	info, err := os.Lstat(file)
	if err != nil {
		return fmt.Errorf("inspect source file %s: %w", file, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source %s must be a regular file, not a symlink or directory", file)
	}
	newFile, err := repopath.Resolve(repoPath, key)
	if err != nil {
		return fmt.Errorf("resolve destination for %s: %w", file, err)
	}
	fileRepoPath := "files/" + key

	fmt.Println("Linking", fileops.SColorPrint(file, fileops.Blue), "to", fileops.SColorPrint(newFile, fileops.Cyan))

	if err := fileops.EnsureDir(filepath.Dir(newFile)); err != nil {
		return fmt.Errorf("failed to create repository files directory: %w", err)
	}
	err = os.Link(file, newFile)
	if err != nil {
		return fmt.Errorf("hard-link %s into repository: %w", file, err)
	}

	return StageChange(fileRepoPath)
}

// CopyAndAddFile takes a file path as an argument, copies the file to the git repo and adds the file to the git repo.
func CopyAndAddFile(file, destination string) error {
	fileName := filepath.Base(file)
	fileRepoPath := fmt.Sprint("files/", fileName)

	if fileops.IsDir(destination) {
		destination = filepath.Join(destination, fileName)
	} else if !fileops.IsDir(filepath.Dir(destination)) { // TODO: consider if we should have a force or create-dir flag to force the copy
		return fmt.Errorf("file cannot be copied to %s. Is not a valid path or directory does not exist", destination)
	}

	err := fileops.CopyFile(file, destination)
	if err != nil {
		return err
	}

	newFile := filepath.Join(viper.GetString("repo-path"), fileRepoPath)
	log.Println("Copying", file, "to", newFile)

	if err := fileops.EnsureDir(filepath.Dir(newFile)); err != nil {
		return fmt.Errorf("failed to create repository files directory: %w", err)
	}
	err = fileops.CopyFile(file, newFile)
	if err != nil {
		return err
	}

	return StageChange(fileRepoPath)
}

func RemoveFile(file string) error {
	repoPath := viper.GetString("repo-path")
	worktree, err := GetWorktree(repoPath)
	if err != nil {
		return err
	}

	filesPath := filepath.Join(repoPath, "files")

	filesPath = filepath.Clean(filesPath)
	fullPath := filepath.Clean(file)

	if !filepath.IsAbs(file) {
		file = strings.TrimPrefix(file, string(filepath.Separator))
		fullPath = filepath.Join(filesPath, file)
		fullPath = filepath.Clean(fullPath)
	} else if filepath.Dir(fullPath) == string(filepath.Separator) {
		file = strings.TrimPrefix(file, string(filepath.Separator))
		fullPath = filepath.Join(filesPath, file)
		fullPath = filepath.Clean(fullPath)
	}

	relativeToFiles, err := filepath.Rel(filesPath, fullPath)
	if err != nil {
		return fmt.Errorf("file %s is not in the repository files directory: %w", fullPath, err)
	}
	if relativeToFiles == ".." || strings.HasPrefix(relativeToFiles, ".."+string(filepath.Separator)) {
		return fmt.Errorf("file %s is outside the repository files directory", fullPath)
	}
	fullPath, err = repopath.Resolve(repoPath, filepath.ToSlash(relativeToFiles))
	if err != nil {
		return fmt.Errorf("cannot remove repository file: %w", err)
	}

	is, err := fileops.IsFileErr(fullPath)
	if err != nil {
		return fmt.Errorf("cannot inspect %s: %w", fullPath, err)
	}
	if !is {
		return fmt.Errorf("%s exists but is not a file", fullPath)
	}

	relativeFilePath, err := filepath.Rel(repoPath, fullPath)
	if err != nil {
		return fmt.Errorf("file %s is not in the repository\nInternal error: %v", fullPath, err)
	}

	_, err = worktree.Remove(relativeFilePath)
	return err
}

// StageChange adds the specified file to the git repository.
func StageChange(file string) error {
	worktree, err := GetWorktree(viper.GetString("repo-path"))
	if err != nil {
		return err
	}

	_, err = worktree.Add(file)
	if err != nil {
		return err
	}

	return err
}

// Commits the changes in the git repository located at the specified path.
func Commit(message string) error {
	worktree, err := GetWorktree(viper.GetString("repo-path"))
	if err != nil {
		return err
	}

	_, err = worktree.Commit(message, &git.CommitOptions{})
	if err != nil {
		return err
	}

	return nil
}

// PushRepo pushes changes in the configured git repository to the remote repository.
// It returns true when commits were pushed and false when the remote was already up to date.
func PushRepo() (bool, error) {
	r, err := git.PlainOpen(viper.GetString("repo-path"))
	fileops.CheckIfError(err)

	remote, err := r.Remote("origin")
	if err != nil {
		return false, err
	}

	if IsSSHRemote(remote.Config().URLs[0]) {
		output, pushErr := runRemoteGit(viper.GetString("repo-path"), 2*time.Minute, "push", "--porcelain", "origin", "HEAD")
		if pushErr != nil {
			return false, fmt.Errorf("push repository: %w", pushErr)
		}
		return !strings.Contains(string(output), "[up to date]"), nil
	}
	err = remote.Push(&git.PushOptions{ClientOptions: repositoryClientOptions(r)})
	if err != nil {
		if errors.Is(err, git.NoErrAlreadyUpToDate) {
			return false, nil
		}
		return false, err
	}

	return true, nil
}

// PullRepo pulls changes from the origin remote for the current branch.
// Returns true if updates were applied, false if already up to date.
func PullRepo() (bool, error) {
	repoPath := viper.GetString("repo-path")
	if repoPath == "" {
		return false, fmt.Errorf("repository path is not set")
	}

	r, err := git.PlainOpen(repoPath)
	if err != nil {
		return false, fmt.Errorf("failed to open repository: %w", err)
	}

	headRef, err := r.Head()
	if err != nil {
		return false, fmt.Errorf("failed to get current branch: %w", err)
	}

	if !headRef.Name().IsBranch() {
		return false, fmt.Errorf("cannot pull from detached HEAD")
	}

	remote, remoteErr := r.Remote("origin")
	if remoteErr != nil {
		return false, fmt.Errorf("inspect origin: %w", remoteErr)
	}
	if IsSSHRemote(remote.Config().URLs[0]) {
		if _, err := runRemoteGit(repoPath, 2*time.Minute, "pull", "--ff-only", "origin", headRef.Name().Short()); err != nil {
			return false, fmt.Errorf("pull repository: %w", err)
		}
		updated, err := r.Head()
		if err != nil {
			return false, fmt.Errorf("read updated HEAD: %w", err)
		}
		return updated.Hash() != headRef.Hash(), nil
	}
	worktree, err := r.Worktree()
	if err != nil {
		return false, fmt.Errorf("failed to get worktree: %w", err)
	}

	err = worktree.Pull(&git.PullOptions{
		ClientOptions: repositoryClientOptions(r),
		RemoteName:    "origin",
		ReferenceName: headRef.Name(),
		SingleBranch:  true,
	})
	if err != nil {
		if errors.Is(err, git.NoErrAlreadyUpToDate) {
			return false, nil
		}
		return false, fmt.Errorf("failed to pull repository: %w", err)
	}

	return true, nil
}

// HasRemoteUpdates checks if the current branch needs pull from origin.
// Returns true when remote is ahead or diverged.
func HasRemoteUpdates() (bool, error) {
	state, err := GetRemoteSyncState()
	if err != nil {
		return false, err
	}

	return stateHasRemoteUpdates(state), nil
}

func stateHasRemoteUpdates(state RemoteSyncState) bool {
	return state == RemoteSyncRemoteAhead || state == RemoteSyncRemoteSignificantlyAhead || state == RemoteSyncDiverged
}

// GetRemoteSyncState returns local/remote relationship for the current branch.
// It uses a lightweight remote reference list and local commit graph traversal.
func GetRemoteSyncState() (RemoteSyncState, error) {
	repoPath := viper.GetString("repo-path")
	if repoPath == "" {
		return "", fmt.Errorf("repository path is not set")
	}

	r, err := git.PlainOpen(repoPath)
	if err != nil {
		return "", fmt.Errorf("failed to open repository: %w", err)
	}

	defer r.Close()
	headRef, err := currentSyncBranch(r)
	if err != nil {
		return "", err
	}

	remote, err := r.Remote("origin")
	if err != nil {
		return "", fmt.Errorf("no remote 'origin' configured: %w", err)
	}
	if len(remote.Config().URLs) == 0 {
		return "", fmt.Errorf("remote 'origin' has no URL configured")
	}

	remoteRefs, err := ListRemote(repoPath, remote.Config().URLs[0], 15)
	if err != nil {
		return "", fmt.Errorf("unable to access remote repository: %w", err)
	}
	return compareRemoteRefs(r, headRef, remoteRefs, maxAncestorSearchDepth)
}

// CompareRemoteRefs compares the current branch with advertised refs. Unlike
// update notifications, explicit status needs proof of ancestry in local history.
func CompareRemoteRefs(repo *git.Repository, remoteRefs []*plumbing.Reference) (RemoteSyncState, error) {
	headRef, err := currentSyncBranch(repo)
	if err != nil {
		return "", err
	}
	return compareRemoteRefs(repo, headRef, remoteRefs, 0)
}

func currentSyncBranch(repo *git.Repository) (*plumbing.Reference, error) {
	headRef, err := repo.Head()
	if err != nil {
		return nil, fmt.Errorf("failed to get current branch: %w", err)
	}
	if !headRef.Name().IsBranch() {
		return nil, fmt.Errorf("cannot check updates from detached HEAD")
	}
	return headRef, nil
}

func compareRemoteRefs(r *git.Repository, headRef *plumbing.Reference, remoteRefs []*plumbing.Reference, depthLimit int) (RemoteSyncState, error) {
	remoteBranchRefName := plumbing.NewBranchReferenceName(headRef.Name().Short())
	var remoteBranchHash plumbing.Hash
	found := false
	for _, ref := range remoteRefs {
		if ref.Name() == remoteBranchRefName {
			remoteBranchHash = ref.Hash()
			found = true
			break
		}
	}

	if !found {
		return "", fmt.Errorf("remote branch %s not found", remoteBranchRefName.String())
	}

	localHash := headRef.Hash()
	if remoteBranchHash == localHash {
		return RemoteSyncUpToDate, nil
	}

	remoteCommit, err := r.CommitObject(remoteBranchHash)
	if err != nil {
		if depthLimit > 0 && errors.Is(err, plumbing.ErrObjectNotFound) {
			return RemoteSyncRemoteAhead, nil
		}
		return "", fmt.Errorf("failed to inspect remote commit %s: %w", remoteBranchHash.String(), err)
	}

	localCommit, err := r.CommitObject(localHash)
	if err != nil {
		return "", fmt.Errorf("failed to inspect local commit %s: %w", localHash.String(), err)
	}

	remoteHasLocal, remoteDepthExceeded, remoteErr := commitContainsAncestor(remoteCommit, localHash, depthLimit)
	if remoteHasLocal {
		return RemoteSyncRemoteAhead, nil
	}

	// A shallow boundary can interrupt one walk while the other still proves ancestry.
	localHasRemote, localDepthExceeded, localErr := commitContainsAncestor(localCommit, remoteBranchHash, depthLimit)
	if localHasRemote {
		return RemoteSyncLocalAhead, nil
	}
	if err := errors.Join(remoteErr, localErr); err != nil {
		return "", fmt.Errorf("failed to compare local and remote commits: %w", err)
	}
	if remoteDepthExceeded {
		return RemoteSyncRemoteSignificantlyAhead, nil
	}
	if localDepthExceeded {
		return RemoteSyncLocalAhead, nil
	}

	return RemoteSyncDiverged, nil
}

// commitContainsAncestor reports whether targetHash is an ancestor of start by
// performing a depth-first search over the commit graph starting from start.
// Returns depthExceeded when maxDepth commits were inspected without finding targetHash.
func commitContainsAncestor(start *object.Commit, targetHash plumbing.Hash, maxDepth int) (bool, bool, error) {
	visited := map[plumbing.Hash]struct{}{}
	stack := []*object.Commit{start}
	inspected := 0

	for len(stack) > 0 {
		if maxDepth > 0 && inspected >= maxDepth {
			return false, true, nil
		}

		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		inspected++

		if current.Hash == targetHash {
			return true, false, nil
		}

		if _, seen := visited[current.Hash]; seen {
			continue
		}
		visited[current.Hash] = struct{}{}

		parents := current.Parents()
		err := func() error {
			defer parents.Close()

			return parents.ForEach(func(parent *object.Commit) error {
				stack = append(stack, parent)
				return nil
			})
		}()
		if err != nil {
			return false, false, fmt.Errorf("failed to iterate commit parents: %w", err)
		}
	}

	return false, false, nil
}

// ListFiles returns all managed file keys, including nested repository paths.
func ListFiles() ([]string, error) {
	return repopath.List(viper.GetString("repo-path"))
}

func UrlIsGitRepo(url string) bool { // unused
	stat, _ := os.Stat(url)
	if stat != nil && stat.IsDir() {
		_, err := git.PlainOpen(url)
		if err == nil {
			return true
		}
	}

	if !strings.HasPrefix(url, "http") {
		url = "https://" + url
	}

	if !strings.HasSuffix(url, ".git") {
		url += ".git"
	}

	resp, err := http.Head(url)
	if err != nil {
		fmt.Println("Error:", err)
		return false
	}
	defer resp.Body.Close()

	// Check if the response status is OK (200)
	return resp.StatusCode == http.StatusOK
}

func isFolderEmpty(name string) (bool, error) {
	f, err := os.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()

	_, err = f.Readdirnames(1) // Or f.Readdir(1)
	if err == io.EOF {
		return true, nil
	}
	return false, err // Either not empty or error, suits both cases
}

func ReadyForClone(folderPath string) (bool, error) { // unused
	// Check if the folder exists
	info, err := os.Stat(folderPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, fmt.Errorf("folder %s does not exist", folderPath)
		}
		return false, err
	}

	// Verify that it's a directory
	if !info.IsDir() {
		return false, fmt.Errorf("%s is not a directory", folderPath)
	}

	// Check if the folder is empty
	isEmpty, err := isFolderEmpty(folderPath)
	if err != nil {
		return false, err
	}

	if !isEmpty {
		return false, fmt.Errorf("folder %s is not empty", folderPath)
	}

	return true, nil
}

// permissionTestFileName is the name of the temporary file used to test write permissions.
// Uses a dot prefix to make it hidden on Unix systems, avoiding clutter in the repository directory.
const permissionTestFileName = ".oh-my-dot-permission-test"

// CheckRepoWritePermission checks if the user has write permissions on the dotfiles directory
func CheckRepoWritePermission() error {
	repoPath := viper.GetString("repo-path")
	if repoPath == "" {
		return fmt.Errorf("repository path is not set")
	}

	// Check if the directory exists
	info, err := os.Stat(repoPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("repository directory does not exist: %s", repoPath)
		}
		return fmt.Errorf("failed to stat repository directory: %w", err)
	}

	if !info.IsDir() {
		return fmt.Errorf("repository path is not a directory: %s", repoPath)
	}

	// Try to create a temporary file to verify write permissions
	testFile := filepath.Join(repoPath, permissionTestFileName)
	f, err := os.Create(testFile)
	if err != nil {
		return fmt.Errorf("no write permission on repository directory: %s", repoPath)
	}
	f.Close()

	// Clean up the test file
	if err := os.Remove(testFile); err != nil {
		// Log the error but don't fail - permission check already succeeded
		log.Printf("Warning: failed to remove permission test file %s: %v", testFile, err)
	}

	return nil
}

// StageAndCommitShellFeatureChanges stages and commits shell framework changes under omd-shells.
// Device-local override manifests (enabled.local.json) are always excluded.
// Returns true when a commit was created, false when there were no committable changes.
func StageAndCommitShellFeatureChanges(message string) (bool, error) {
	repoPath := viper.GetString("repo-path")
	if err := shell.CheckLocalRuntimeTracking(repoPath); err != nil {
		return false, err
	}
	r, err := GetRepository(repoPath)
	if err != nil {
		return false, err
	}
	worktree, err := r.Worktree()
	if err != nil {
		return false, fmt.Errorf("failed to get worktree: %w", err)
	}

	status, err := worktree.Status()
	if err != nil {
		return false, fmt.Errorf("failed to read worktree status: %w", err)
	}
	if err := ensureNoStagedNonShellChanges(status); err != nil {
		return false, err
	}

	hasStagedChanges := false
	hasUnrelatedUncommittedChanges := false
	for path, fileStatus := range status {
		if fileStatus.Staging == git.Unmodified && fileStatus.Worktree == git.Unmodified {
			continue
		}

		if !isCommittableShellChangePath(path) {
			if !isDeviceLocalShellChangePath(path) {
				hasUnrelatedUncommittedChanges = true
			}
			continue
		}

		if fileStatus.Worktree == git.Deleted || fileStatus.Staging == git.Deleted {
			if _, err := worktree.Remove(path); err != nil {
				return false, fmt.Errorf("failed to stage deleted file %s: %w", path, err)
			}
		} else {
			if _, err := worktree.Add(path); err != nil {
				return false, fmt.Errorf("failed to stage file %s: %w", path, err)
			}
		}

		hasStagedChanges = true
	}

	if !hasStagedChanges {
		return false, nil
	}

	commitOptions := &git.CommitOptions{}
	if !hasUnrelatedUncommittedChanges {
		amend, err := shouldAmendLastShellFeatureCommit(r)
		if err != nil {
			return false, err
		}
		commitOptions.Amend = amend
	}

	if _, err := worktree.Commit(message, commitOptions); err != nil {
		if commitOptions.Amend && errors.Is(err, git.ErrEmptyCommit) {
			if err := dropAmendedShellFeatureCommit(r); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, fmt.Errorf("failed to commit shell feature changes: %w", err)
	}

	return true, nil
}

func ensureNoStagedNonShellChanges(status git.Status) error {
	return ensureNoStagedNonShellChangesForRepo(viper.GetString("repo-path"), status)
}

func ensureNoStagedNonShellChangesForRepo(repoPath string, status git.Status) error {
	var staged []string
	for path, fileStatus := range status {
		if fileStatus.Staging == git.Unmodified || fileStatus.Staging == git.Untracked || isCommittableShellChangePathForRepo(repoPath, path) {
			continue
		}
		staged = append(staged, path)
	}
	if len(staged) > 0 {
		return fmt.Errorf("refusing to commit shell feature changes while non-shell changes are staged: %s", formatPathSummary(staged))
	}

	return nil
}

func isCommittableShellChangePath(path string) bool {
	return isCommittableShellChangePathForRepo(viper.GetString("repo-path"), path)
}

func isCommittableShellChangePathForRepo(repoPath, path string) bool {
	normalizedPath := filepath.ToSlash(filepath.Clean(path))
	if !strings.HasPrefix(normalizedPath, "omd-shells/") {
		return false
	}

	return !isDeviceLocalShellChangePathForRepo(repoPath, normalizedPath)
}

func isDeviceLocalShellChangePath(path string) bool {
	return isDeviceLocalShellChangePathForRepo(viper.GetString("repo-path"), path)
}

func isDeviceLocalShellChangePathForRepo(repoPath, path string) bool {
	if shell.IsDeviceLocalShellPath(path) {
		return true
	}
	localOnly, err := shell.IsLocalOnlyFeaturePath(repoPath, path)
	return err != nil || localOnly
}

func shouldAmendLastShellFeatureCommit(r *git.Repository) (bool, error) {
	headRef, err := r.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to get current branch: %w", err)
	}
	if !headRef.Name().IsBranch() {
		return false, nil
	}

	headCommit, err := r.CommitObject(headRef.Hash())
	if err != nil {
		return false, fmt.Errorf("failed to inspect HEAD commit: %w", err)
	}
	if !isManagedShellFeatureCommitSubject(commitSubject(headCommit)) {
		return false, nil
	}
	managedCommit, err := isShellOnlyCommit(headCommit)
	if err != nil || !managedCommit {
		return false, nil
	}

	remoteHash, err := resolveRemoteBranchHash(r, headRef.Name().Short())
	if err != nil {
		return false, nil
	}

	remoteCommit, err := r.CommitObject(remoteHash)
	if err != nil {
		return false, nil
	}

	remoteHasLocal, remoteDepthExceeded, err := commitContainsAncestor(remoteCommit, headRef.Hash(), maxAncestorSearchDepth)
	if err != nil {
		return false, nil
	}
	if remoteHasLocal || remoteDepthExceeded {
		return false, nil
	}

	localHasRemote, localDepthExceeded, err := commitContainsAncestor(headCommit, remoteHash, maxAncestorSearchDepth)
	if err != nil {
		return false, nil
	}

	return localHasRemote && !localDepthExceeded, nil
}

func isShellOnlyCommit(commit *object.Commit) (bool, error) {
	if commit.NumParents() != 1 {
		return false, nil
	}

	parent, err := commit.Parent(0)
	if err != nil {
		return false, fmt.Errorf("failed to inspect parent commit: %w", err)
	}

	patch, err := parent.Patch(commit)
	if err != nil {
		return false, fmt.Errorf("failed to inspect commit changes: %w", err)
	}

	filePatches := patch.FilePatches()
	if len(filePatches) == 0 {
		return false, nil
	}

	for _, filePatch := range filePatches {
		from, to := filePatch.Files()
		if from != nil && !isCommittableShellChangePath(from.Path()) {
			return false, nil
		}
		if to != nil && !isCommittableShellChangePath(to.Path()) {
			return false, nil
		}
	}

	return true, nil
}

func isManagedShellFeatureCommitSubject(subject string) bool {
	managedPrefixes := []string{
		"Add shell feature:",
		"Add shell features",
		"Remove shell feature:",
		"Remove shell features",
		"Enable shell feature:",
		"Disable shell feature:",
		"Refresh shell feature:",
		"Refresh shell features",
	}

	for _, prefix := range managedPrefixes {
		if strings.HasPrefix(subject, prefix) {
			return true
		}
	}

	return false
}

// StageAndCommitAgentSkillChanges stages and commits agent skill changes under omd-agents.
// Returns true when a commit was created, false when there were no committable changes.
func StageAndCommitAgentSkillChanges(message string) (bool, error) {
	repoPath := viper.GetString("repo-path")
	r, err := GetRepository(repoPath)
	if err != nil {
		return false, err
	}
	worktree, err := r.Worktree()
	if err != nil {
		return false, fmt.Errorf("failed to get worktree: %w", err)
	}

	status, err := worktree.Status()
	if err != nil {
		return false, fmt.Errorf("failed to read worktree status: %w", err)
	}
	if err := ensureNoStagedNonAgentChanges(status); err != nil {
		return false, err
	}

	hasStagedChanges := false
	for path, fileStatus := range status {
		if fileStatus.Staging == git.Unmodified && fileStatus.Worktree == git.Unmodified {
			continue
		}
		if !isCommittableAgentChangePath(path) {
			continue
		}

		if fileStatus.Worktree == git.Deleted || fileStatus.Staging == git.Deleted {
			if _, err := worktree.Remove(path); err != nil {
				return false, fmt.Errorf("failed to stage deleted file %s: %w", path, err)
			}
		} else {
			if _, err := worktree.Add(path); err != nil {
				return false, fmt.Errorf("failed to stage file %s: %w", path, err)
			}
		}

		hasStagedChanges = true
	}

	if !hasStagedChanges {
		return false, nil
	}

	if _, err := worktree.Commit(message, &git.CommitOptions{}); err != nil {
		return false, fmt.Errorf("failed to commit agent skill changes: %w", err)
	}

	return true, nil
}

func ensureNoStagedNonAgentChanges(status git.Status) error {
	for path, fileStatus := range status {
		if fileStatus.Staging == git.Unmodified || fileStatus.Staging == git.Untracked || isCommittableAgentChangePath(path) {
			continue
		}

		return fmt.Errorf("refusing to commit agent skill changes while non-agent changes are staged: %s", path)
	}

	return nil
}

func isCommittableAgentChangePath(path string) bool {
	normalizedPath := filepath.ToSlash(filepath.Clean(path))
	return strings.HasPrefix(normalizedPath, "omd-agents/")
}

func dropAmendedShellFeatureCommit(r *git.Repository) error {
	headRef, err := r.Head()
	if err != nil {
		return fmt.Errorf("failed to get current branch: %w", err)
	}

	headCommit, err := r.CommitObject(headRef.Hash())
	if err != nil {
		return fmt.Errorf("failed to inspect HEAD commit: %w", err)
	}
	if headCommit.NumParents() != 1 {
		return fmt.Errorf("cannot drop managed shell feature commit with %d parents", headCommit.NumParents())
	}

	parent, err := headCommit.Parent(0)
	if err != nil {
		return fmt.Errorf("failed to inspect parent commit: %w", err)
	}

	if err := r.Storer.SetReference(plumbing.NewHashReference(headRef.Name(), parent.Hash)); err != nil {
		return fmt.Errorf("failed to drop empty shell feature commit: %w", err)
	}

	return nil
}

// CheckRemotePushPermission checks connectivity and read access to origin.
// It cannot establish write permission without attempting a push.
func CheckRemotePushPermission() error {
	repoPath := viper.GetString("repo-path")
	if repoPath == "" {
		return fmt.Errorf("repository path is not set")
	}

	r, err := git.PlainOpen(repoPath)
	if err != nil {
		return fmt.Errorf("failed to open repository: %w", err)
	}

	remote, err := r.Remote("origin")
	if err != nil {
		return fmt.Errorf("no remote 'origin' configured: %w", err)
	}

	// List references from the remote to check connectivity and credentials.
	// This is a lightweight operation that verifies we can authenticate without actually pushing.
	// Uses default git authentication (SSH keys, credential helpers, etc.).
	_, err = ListRemote(repoPath, remote.Config().URLs[0], 15)
	if err != nil && !errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return fmt.Errorf("unable to access remote repository (check credentials and network): %w", err)
	}

	return nil
}

// IsSSHAgentError checks if the error is related to missing SSH_AUTH_SOCK
func IsSSHAgentError(err error) bool {
	if err == nil {
		return false
	}
	errorMsg := err.Error()
	return strings.Contains(errorMsg, "SSH_AUTH_SOCK") || strings.Contains(errorMsg, "SSH agent")
}
