package doctor

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing/object"

	internalgit "github.com/PatrickMatthiesen/oh-my-dot/internal/git"
)

func TestInspectStatusRemoteSync(t *testing.T) {
	isolateGitConfig(t)
	originPath := t.TempDir()
	origin, err := git.PlainInit(originPath, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(internalgit.SetMaxAncestorSearchDepthForTesting(2))
	commitStatusFixture(t, origin, "first")
	commitStatusFixture(t, origin, "second")
	commitStatusFixture(t, origin, "common base")

	localPath := t.TempDir()
	local, err := git.PlainClone(localPath, &git.CloneOptions{URL: originPath})
	if err != nil {
		t.Fatal(err)
	}
	assertOrigin := func(want string) {
		t.Helper()
		if got := InspectStatus(localPath, nil, false).Git.Origin; got != want {
			t.Fatalf("origin = %q, want %q", got, want)
		}
	}
	assertOrigin("up-to-date")

	commitStatusFixture(t, local, "local change")
	assertOrigin("ahead")

	commitStatusFixture(t, origin, "origin change")
	assertOrigin("unknown") // The advertised remote tip is not available locally yet.
	if err := local.Fetch(&git.FetchOptions{RemoteName: "origin"}); err != nil {
		t.Fatal(err)
	}
	assertOrigin("diverged")

	behindPath := t.TempDir()
	behind, err := git.PlainClone(behindPath, &git.CloneOptions{URL: originPath})
	if err != nil {
		t.Fatal(err)
	}
	commitStatusFixture(t, origin, "another origin change")
	if err := behind.Fetch(&git.FetchOptions{RemoteName: "origin"}); err != nil {
		t.Fatal(err)
	}
	if got := InspectStatus(behindPath, nil, false).Git; got != (GitStatus{Worktree: "clean", Origin: "behind"}) {
		t.Fatalf("Git status = %+v, want clean and behind", got)
	}
	if err := behind.DeleteRemote("origin"); err != nil {
		t.Fatal(err)
	}
	if got := InspectStatus(behindPath, nil, false); got.Git.Origin != "no-remote" || got.Doctor.Warnings != 0 {
		t.Fatalf("local-only status = %+v, want no-remote and zero warnings", got)
	}
}

func TestInspectStatusRemoteProbe(t *testing.T) {
	isolateGitConfig(t)
	path := t.TempDir()
	repo, err := git.PlainInit(path, false)
	if err != nil {
		t.Fatal(err)
	}
	commitStatusFixture(t, repo, "initial commit")
	var requests atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer remote.Close()
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{remote.URL}}); err != nil {
		t.Fatal(err)
	}

	if got := InspectStatus(path, nil, false); got.Git.Origin != "unknown" || got.Doctor.Warnings != 1 || requests.Load() != 1 {
		t.Fatalf("online status = %+v, origin requests = %d", got, requests.Load())
	}
	if got := InspectStatus(path, nil, true); got.Git.Origin != "unknown" || got.Doctor.Warnings != 0 || requests.Load() != 1 {
		t.Fatalf("offline status = %+v, origin requests = %d", got, requests.Load())
	}
}

func commitStatusFixture(t *testing.T, repo *git.Repository, message string) {
	t.Helper()
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	_, err = worktree.Commit(message, &git.CommitOptions{
		AllowEmptyCommits: true,
		Author:            &object.Signature{Name: "Status Test", Email: "status@example.invalid"},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInspectStatusShallowLocalAhead(t *testing.T) {
	isolateGitConfig(t)
	originPath := t.TempDir()
	origin, err := git.PlainInit(originPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer origin.Close()
	commitStatusFixture(t, origin, "outside shallow history")
	commitStatusFixture(t, origin, "shallow boundary")
	path := t.TempDir()
	local, err := git.PlainClone(path, &git.CloneOptions{URL: originPath, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	commitStatusFixture(t, local, "local change")
	if got := InspectStatus(path, nil, false).Git.Origin; got != "ahead" {
		t.Fatalf("shallow clone is %q, want ahead", got)
	}
}
