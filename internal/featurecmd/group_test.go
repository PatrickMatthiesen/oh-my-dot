package featurecmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func TestGroupDiscovery(t *testing.T) {
	out, err := runLifecycleCommand(t, "", "group", "list")
	if err != nil || !strings.Contains(out, "devops") || !strings.Contains(out, "powershell-productivity") {
		t.Fatalf("list: %s %v", out, err)
	}
	out, err = runLifecycleCommand(t, "", "group", "info", "devops")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kubectl", "docker", "terraform", "aws", "gcloud"} {
		var found bool
		_, out, found = strings.Cut(out, name+"-completion [completion] (on-command: "+name)
		if !found || !strings.Contains(out, "Requires command "+name) {
			t.Fatalf("missing or misplaced %s: %s", name, out)
		}
	}
	out, err = runLifecycleCommand(t, "", "group", "info", "prompt-and-ui")
	if err != nil || !strings.Contains(out, "Requires module Terminal-Icons") || !strings.Contains(out, "--option theme=... (required)") {
		t.Fatalf("info: %s %v", out, err)
	}
	out, err = runLifecycleCommand(t, "", "group", "info", "node-dev")
	if err != nil || !strings.Contains(out, "~/.nvm/nvm.sh") || !strings.Contains(out, "nvm.fish") {
		t.Fatalf("missing NVM setup instructions: %s %v", out, err)
	}
}

func TestGroupMixedShellRetryPreservesExistingOptions(t *testing.T) {
	root, _, _, _ := setupFeatureMutationFixture(t)
	if _, err := runLifecycleCommand(t, root, "add", "oh-my-posh", "--shell", "bash", "--option", "theme=paradox"); err != nil {
		t.Fatal(err)
	}
	args := []string{"group", "add", "prompt-and-ui", "--shell", "bash,zsh", "--option", "theme=pure"}
	if _, err := runLifecycleCommand(t, root, args...); err != nil {
		t.Fatal(err)
	}
	before := snapshotPreviewTree(t, root)
	if _, err := runLifecycleCommand(t, root, args...); err != nil {
		t.Fatal(err)
	}
	requirePreviewTreeUnchanged(t, root, before)
	for target, theme := range map[string]string{"bash": "paradox", "zsh": "pure"} {
		base, _, _, err := readFeatureManifest(root, target)
		if err != nil || len(base.Features) != 1 || base.Features[0].Options["theme"] != theme {
			t.Fatalf("%s: expected theme %s, got %+v %v", target, theme, base, err)
		}
	}
}

func TestGroupProtectsUnmanagedSharedScript(t *testing.T) {
	root, _, _, _ := setupFeatureMutationFixture(t)
	if _, err := runLifecycleCommand(t, root, "add", "git-prompt", "--shell", "bash"); err != nil {
		t.Fatal(err)
	}
	path, _ := shell.GetFeatureFilePath(root, "bash", "atuin")
	if err := os.WriteFile(path, []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := autoCommitShellFeatureChanges("fixture"); err != nil {
		t.Fatal(err)
	}
	before := snapshotPreviewTree(t, root)
	if _, err := runLifecycleCommand(t, root, "group", "add", "navigation", "--shell", "bash"); err == nil || !strings.Contains(err.Error(), "unmanaged") {
		t.Fatalf("expected unmanaged script conflict: %v", err)
	}
	requirePreviewTreeUnchanged(t, root, before)
}

func TestGroupAppendPreservesSettingsAndPrivateMembers(t *testing.T) {
	root, repo, _, _ := setupFeatureMutationFixture(t)
	for _, args := range [][]string{
		{"add", "docker-completion", "--shell", "bash", "--disabled", "--strategy", "defer"},
		{"add", "core-aliases", "--shell", "bash"},
		{"add", "aws-completion", "--shell", "bash", "--local"},
	} {
		if _, err := runLifecycleCommand(t, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := repo.Head()
	args := []string{"group", "add", "devops", "--shell", "bash,bash"}
	preview, err := runLifecycleCommand(t, root, append(args, "--dry-run")...)
	if err != nil || strings.Count(preview, "already installed") != 2 || strings.Count(preview, "Update omd-shells/bash/enabled.json") != 1 || !strings.Contains(preview, "requires command terraform") {
		t.Fatalf("preview: %s %v", preview, err)
	}
	if _, err := runLifecycleCommand(t, root, args...); err != nil {
		t.Fatal(err)
	}
	after, _ := repo.Head()
	commit, err := repo.CommitObject(after.Hash())
	if err != nil || commit.NumParents() != 1 || commit.ParentHashes[0] != before.Hash() {
		t.Fatalf("want exactly one commit: %v", err)
	}
	base, local, _, err := readFeatureManifest(root, "bash")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range base.Features {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"docker-completion", "core-aliases", "kubectl-completion", "terraform-completion", "gcloud-completion"}) ||
		!base.Features[0].Disabled || base.Features[0].Strategy != "defer" ||
		!slices.Equal(base.Features[3].OnCommand, []string{"terraform", "tf"}) ||
		len(local.Features) != 1 || local.Features[0].Name != "aws-completion" {
		t.Fatalf("unexpected manifests: %+v %+v", base, local)
	}
	snapshot := snapshotPreviewTree(t, root)
	if _, err := runLifecycleCommand(t, root, args...); err != nil {
		t.Fatal(err)
	}
	requirePreviewTreeUnchanged(t, root, snapshot)
}

func TestGroupPreflightAndOptions(t *testing.T) {
	root, repo, _, _ := setupFeatureMutationFixture(t)
	for _, args := range [][]string{
		{"add"}, {"add", "unknown"}, {"add", "devops", "--shell", "bash,powershell"},
		{"add", "devops", "--all", "--shell", "bash"},
		{"add", "prompt-and-ui", "--shell", "powershell"},
		{"add", "prompt-and-ui", "--shell", "powershell", "--option", "theme=../invalid"},
		{"add", "devops", "--shell", "bash", "--option", "theme=pure"},
	} {
		before := snapshotPreviewTree(t, root)
		if _, err := runLifecycleCommand(t, root, append([]string{"group"}, args...)...); err == nil {
			t.Errorf("accepted %v", args)
		}
		requirePreviewTreeUnchanged(t, root, before)
	}
	args := []string{"group", "add", "prompt-and-ui", "--shell", "powershell", "--local", "--option", "theme=pure", "--disabled"}
	for range 2 {
		if _, err := runLifecycleCommand(t, root, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.Head(); err == nil {
		t.Fatal("private install committed files")
	}
	m, err := manifest.ParseManifest(shell.GetLocalManifestPath(root, "powershell"))
	if err != nil || len(m.Features) != 2 || m.Features[0].Name != "terminal-icons" || len(m.Features[0].Options) != 0 ||
		m.Features[1].Options["theme"] != "pure" || !m.Features[1].Disabled {
		t.Fatalf("private settings: %+v %v", m, err)
	}
}

func TestGroupLateConflictLeavesEarlierMembersUntouched(t *testing.T) {
	root, _, _, _ := setupFeatureMutationFixture(t)
	if _, err := runLifecycleCommand(t, root, "add", "git-prompt", "--shell", "bash"); err != nil {
		t.Fatal(err)
	}
	path, _ := shell.GetLocalFeatureFilePath(root, "bash", "atuin")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	before := snapshotPreviewTree(t, root)
	for _, dry := range []string{"--dry-run", "--dry-run=false"} {
		if _, err := runLifecycleCommand(t, root, "group", "add", "navigation", "--shell", "bash", "--local", dry); err == nil || !strings.Contains(err.Error(), "atuin") {
			t.Fatalf("expected last member conflict: %v", err)
		}
		requirePreviewTreeUnchanged(t, root, before)
	}
}
