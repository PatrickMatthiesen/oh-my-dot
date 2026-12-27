package featurecmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

type previewSnapshotEntry struct {
	content string
	mode    fs.FileMode
	modTime time.Time
}

func snapshotPreviewTree(t *testing.T, root string) map[string]previewSnapshotEntry {
	t.Helper()
	snapshot := make(map[string]previewSnapshotEntry)
	err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// Windows directory listings can return stale timestamps after setup writes.
		// Query the path directly so both snapshots see current metadata.
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		item := previewSnapshotEntry{mode: info.Mode(), modTime: info.ModTime()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			item.content = string(data)
		}
		snapshot[filepath.ToSlash(relative)] = item
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func requirePreviewTreeUnchanged(t *testing.T, root string, before map[string]previewSnapshotEntry) {
	t.Helper()
	after := snapshotPreviewTree(t, root)
	for path, old := range before {
		current, ok := after[path]
		switch {
		case !ok:
			t.Errorf("%s was removed", path)
		case current.content != old.content:
			t.Errorf("%s content changed", path)
		case current.mode != old.mode:
			t.Errorf("%s mode changed from %v to %v", path, old.mode, current.mode)
		case !current.modTime.Equal(old.modTime):
			t.Errorf("%s modification time changed from %v to %v", path, old.modTime, current.modTime)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("%s was created", path)
		}
	}
}

func TestFeatureDryRunMatchesFileChanges(t *testing.T) {
	tests := []struct {
		name   string
		setup  [][]string
		args   []string
		output string
	}{
		{"shared add across shells", nil, []string{"add", "git-prompt", "--all"}, "Create omd-shells/zsh/features/git-prompt.zsh"},
		{"shared group across shells", nil, []string{"group", "add", "node-dev", "--all"}, "nvm.fish"},
		{"private group", nil, []string{"group", "add", "navigation", "--shell", "bash", "--local"}, "Create omd-shells/bash/.local/features/zoxide.sh"},
		{"partial group", [][]string{{"add", "docker-completion", "--shell", "bash"}}, []string{"group", "add", "devops", "--shell", "bash"}, "Update omd-shells/bash/enabled.json"},
		{"disabled add", nil, []string{"add", "git-prompt", "--shell", "bash", "--disabled"}, "git-prompt (eager, disabled)"},
		{"private first custom feature", nil, []string{"add", "private-aliases", "--shell", "bash", "--local"}, "Create omd-shells/bash/.local/features/private-aliases.sh"},
		{"private first catalog feature", nil, []string{"add", "git-prompt", "--shell", "bash", "--local"}, "Create omd-shells/bash/.local/generated.json"},
		{"installed add", [][]string{{"add", "git-prompt", "--shell", "bash"}}, []string{"add", "git-prompt", "--shell", "bash"}, "already installed"},
		{"shared disable", [][]string{{"add", "git-prompt", "--all"}}, []string{"disable", "git-prompt", "--all"}, "Update omd-shells/fish/init.fish"},
		{"shared enable", [][]string{{"add", "git-prompt", "--shell", "bash", "--disabled"}}, []string{"enable", "git-prompt", "--shell", "bash"}, "Update omd-shells/bash/init.sh"},
		{"private disable", [][]string{{"add", "git-prompt", "--shell", "bash"}}, []string{"disable", "git-prompt", "--shell", "bash", "--local"}, "Unchanged omd-shells/bash/init.sh"},
		{"private enable", [][]string{{"add", "git-prompt", "--shell", "bash", "--disabled"}}, []string{"enable", "git-prompt", "--shell", "bash", "--local"}, "Create omd-shells/bash/init.local.sh"},
		{"shared load no-op", [][]string{{"add", "git-prompt", "--shell", "bash"}}, []string{"enable", "git-prompt", "--shell", "bash"}, "Unchanged omd-shells/bash/enabled.json"},
		{"shared move", [][]string{{"add", "powershell-aliases", "--shell", "powershell"}, {"add", "posh-git", "--shell", "powershell"}}, []string{"move", "posh-git", "--shell", "powershell", "--before", "powershell-aliases"}, "Update omd-shells/powershell/init.ps1"},
		{"shared remove with scaffold", [][]string{{"add", "git-prompt", "--shell", "bash"}}, []string{"remove", "git-prompt", "--shell", "bash"}, "Update omd-shells/bash/enabled.json"},
		{"shared remove with cleanup", [][]string{{"add", "git-prompt", "--all"}}, []string{"remove", "git-prompt", "--all", "--force"}, "Delete omd-shells/bash/enabled.json"},
		{"shared remove preserves local files", [][]string{{"add", "git-prompt", "--shell", "bash"}, {"add", "core-aliases", "--shell", "bash", "--local"}}, []string{"remove", "git-prompt", "--shell", "bash", "--force"}, "Update omd-shells/bash/enabled.json"},
		{"private removal", [][]string{{"add", "git-prompt", "--shell", "bash", "--local"}}, []string{"remove", "git-prompt", "--local"}, "Delete omd-shells/bash/init.local.sh"},
		{"private override removal", [][]string{{"add", "git-prompt", "--shell", "bash"}, {"disable", "git-prompt", "--shell", "bash", "--local"}}, []string{"remove", "git-prompt", "--local"}, "restore shared settings"},
		{"shared configure", [][]string{{"add", "oh-my-posh", "--shell", "bash", "--option", "theme=pure"}}, []string{"configure", "oh-my-posh", "--shell", "bash", "--option", "theme=paradox"}, "Update omd-shells/bash/features/oh-my-posh.sh"},
		{"private configure", [][]string{{"add", "oh-my-posh", "--shell", "bash", "--option", "theme=pure"}}, []string{"configure", "oh-my-posh", "--shell", "bash", "--local", "--option", "theme=paradox"}, "Create omd-shells/bash/.local/features/oh-my-posh.sh"},
		{"shared update", [][]string{{"add", "git-prompt", "--shell", "bash"}}, []string{"update", "--all"}, "Unchanged omd-shells/bash/features/git-prompt.sh"},
		{"private update", [][]string{{"add", "git-prompt", "--shell", "bash", "--local"}}, []string{"update", "--local", "--all"}, "Unchanged omd-shells/bash/.local/features/git-prompt.sh"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, _, _, _ := setupFeatureMutationFixture(t)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# user profile\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, args := range tt.setup {
				if out, err := runLifecycleCommand(t, root, args...); err != nil {
					t.Fatalf("setup %v: %s %v", args, out, err)
				}
			}
			before, profiles := snapshotPreviewTree(t, root), snapshotPreviewTree(t, home)
			output, err := runLifecycleCommand(t, root, append(tt.args, "--dry-run")...)
			if err != nil || !strings.Contains(output, tt.output) || !strings.Contains(output, "Unchanged profile hooks") {
				t.Fatalf("preview %v: %s %v", tt.args, output, err)
			}
			requirePreviewTreeUnchanged(t, root, before)
			requirePreviewTreeUnchanged(t, home, profiles)
			if out, err := runLifecycleCommand(t, root, tt.args...); err != nil {
				t.Fatalf("apply %v: %s %v", tt.args, out, err)
			}
			after := snapshotPreviewTree(t, root)
			expected := make(map[string]string)
			for path, entry := range after {
				if !entry.mode.IsRegular() || strings.HasPrefix(path, ".git/") {
					continue
				}
				if old, exists := before[path]; !exists {
					expected[path] = "Create"
				} else if old.content != entry.content {
					expected[path] = "Update"
				}
			}
			for path, entry := range before {
				if _, exists := after[path]; !exists && entry.mode.IsRegular() && !strings.HasPrefix(path, ".git/") {
					expected[path] = "Delete"
				}
			}
			actual := make(map[string]string)
			for line := range strings.SplitSeq(output, "\n") {
				if !strings.HasPrefix(line, "  ") {
					continue
				}
				action, path, ok := strings.Cut(strings.TrimPrefix(line, "  "), " ")
				if ok && action != "Unchanged" {
					actual[path] = action
				}
			}
			if !reflect.DeepEqual(expected, actual) {
				t.Errorf("preview predicted %v, actual content changes %v\n%s", actual, expected, output)
			}
		})
	}
}

func TestFeatureDryRunValidationDoesNotWrite(t *testing.T) {
	root, repo, _, _ := setupFeatureMutationFixture(t)
	if _, err := runLifecycleCommand(t, root, "add", "git-prompt", "--shell", "bash"); err != nil {
		t.Fatal(err)
	}
	if _, err := runLifecycleCommand(t, root, "disable", "git-prompt", "--shell", "bash", "--local"); err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "unrelated"), []byte("staged work"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := worktree.Add("unrelated"); err != nil {
		t.Fatal(err)
	}
	brokenManifest := filepath.Join(root, "omd-shells", "zsh", "enabled.json")
	if err := os.MkdirAll(filepath.Dir(brokenManifest), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brokenManifest, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "core-aliases", "--shell", "bash"}, "unrelated files"},
		{[]string{"add", "core-aliases", "--shell", "bash,zsh", "--local"}, "repair"},
		{[]string{"remove", "git-prompt", "--shell", "bash"}, "private override"},
		{[]string{"enable", "git-prompt", "--shell", "bash", "--local", "--strategy", "on-command"}, "no trigger commands"},
		{[]string{"remove", "git-prompt", "--interactive"}, "cannot be combined with --interactive"},
		{[]string{"configure"}, "name required"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			before := snapshotPreviewTree(t, root)
			output, err := runLifecycleCommand(t, root, append(tt.args, "--dry-run")...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("preview got %q and %v, want %q", output, err, tt.want)
			}
			requirePreviewTreeUnchanged(t, root, before)
		})
	}
}

func TestFeatureDryRunRefreshReportsStaleTemplates(t *testing.T) {
	for _, scope := range []string{"shared", "private"} {
		t.Run(scope, func(t *testing.T) {
			root, _, _, _ := setupFeatureMutationFixture(t)
			add := []string{"add", "git-prompt", "--shell", "bash"}
			update := []string{"update", "--all", "--force"}
			if scope == "private" {
				add, update = append(add, "--local"), append(update, "--local")
			}
			if _, err := runLifecycleCommand(t, root, add...); err != nil {
				t.Fatal(err)
			}
			path, err := shell.GetEffectiveFeatureFilePath(root, "bash", "git-prompt")
			if err != nil {
				t.Fatal(err)
			}
			stale := []byte("# previous catalog template\n")
			if scope == "private" {
				if err := manifest.WritePrivateFile(path, stale); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(path, stale, 0644); err != nil {
					t.Fatal(err)
				}
				if err := autoCommitShellFeatureChanges("fixture"); err != nil {
					t.Fatal(err)
				}
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatal(err)
			}
			before := snapshotPreviewTree(t, root)
			output, err := runLifecycleCommand(t, root, append(update, "--dry-run")...)
			if err != nil || !strings.Contains(output, "Update "+filepath.ToSlash(relative)) {
				t.Fatalf("preview got %q and %v", output, err)
			}
			requirePreviewTreeUnchanged(t, root, before)
		})
	}
}
