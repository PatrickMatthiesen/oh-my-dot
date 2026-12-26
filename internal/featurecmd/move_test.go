package featurecmd

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func runOrderCommand(t *testing.T, root string, args ...string) string {
	t.Helper()
	output, err := runLifecycleCommand(t, root, args...)
	if err != nil {
		t.Fatalf("%v: %s %v", args, output, err)
	}
	return output
}

func requireFeatureOrder(t *testing.T, root, shellName string, want ...string) *manifest.FeatureManifest {
	t.Helper()
	base, err := manifest.ParseManifest(shell.GetManifestPath(root, shellName))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(base.Features))
	for _, feature := range base.Features {
		names = append(names, feature.Name)
	}
	if !slices.Equal(names, want) {
		t.Fatalf("manifest order = %v, want %v", names, want)
	}
	return base
}

func requirePowerShellLoadOrder(t *testing.T, initPath string, paths ...string) {
	t.Helper()
	script, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for _, path := range paths {
		index := strings.Index(string(script), `Join-Path $PSScriptRoot '`+path+`'`)
		if index <= last {
			t.Fatalf("%s: %q is missing or out of order in %v", initPath, path, paths)
		}
		last = index
	}
}

func TestFeatureMovePowerShell(t *testing.T) {
	root, repo, _, _ := setupFeatureMutationFixture(t)
	const shellName = "powershell"
	for _, name := range []string{"z-first", "a-middle", "m-last"} {
		runOrderCommand(t, root, "add", name, "--shell", shellName)
	}
	runOrderCommand(t, root, "add", "hidden", "--shell", shellName, "--strategy", "on-command", "--on-command", "hide,show", "--disabled", "--option", "note=keep")
	runOrderCommand(t, root, "disable", "a-middle", "--shell", shellName, "--local")
	runOrderCommand(t, root, "add", "private", "--shell", shellName, "--local")
	initial := requireFeatureOrder(t, root, shellName, "z-first", "a-middle", "m-last", "hidden")
	initPath, _ := shell.GetInitScriptPath(root, shellName)
	localInitPath, _ := shell.GetLocalInitScriptPath(root, shellName)
	requirePowerShellLoadOrder(t, initPath, `features\z-first.ps1`, `features\a-middle.ps1`, `features\m-last.ps1`)
	before, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	localPath := shell.GetLocalManifestPath(root, shellName)
	local, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatal(err)
	}

	runOrderCommand(t, root, "move", "m-last", "--shell", shellName, "--before", "z-first")
	requireFeatureOrder(t, root, shellName, "m-last", "z-first", "a-middle", "hidden")
	requirePowerShellLoadOrder(t, initPath, `features\m-last.ps1`, `features\z-first.ps1`, `features\a-middle.ps1`)
	requirePowerShellLoadOrder(t, localInitPath, `features\m-last.ps1`, `features\z-first.ps1`, `.local\features\private.ps1`)
	localInit, err := os.ReadFile(localInitPath)
	if err != nil || strings.Contains(string(localInit), `features\a-middle.ps1`) {
		t.Fatalf("device-local disable was lost: %v", err)
	}
	updated, err := os.ReadFile(localPath)
	if err != nil || string(local) != string(updated) {
		t.Fatalf("local manifest changed: %v", err)
	}
	after, err := repo.Head()
	if err != nil || before.Hash() == after.Hash() {
		t.Fatalf("move did not commit shared changes: %v", err)
	}

	runOrderCommand(t, root, "move", "m-last", "--shell", shellName, "--after", "a-middle")
	requireFeatureOrder(t, root, shellName, "z-first", "a-middle", "m-last", "hidden")
	requirePowerShellLoadOrder(t, initPath, `features\z-first.ps1`, `features\a-middle.ps1`, `features\m-last.ps1`)
	runOrderCommand(t, root, "move", "hidden", "--shell", shellName, "--before", "a-middle")
	final := requireFeatureOrder(t, root, shellName, "z-first", "hidden", "a-middle", "m-last")
	for _, want := range initial.Features {
		actual, err := final.GetFeature(want.Name)
		if err != nil || !reflect.DeepEqual(*actual, want) {
			t.Fatalf("config for %s changed: got %+v, want %+v (%v)", want.Name, actual, want, err)
		}
	}
}

func TestFeatureRemoveAndReAddAppends(t *testing.T) {
	root, _, _, _ := setupFeatureMutationFixture(t)
	for _, name := range []string{"z-first", "a-middle", "m-last"} {
		runOrderCommand(t, root, "add", name, "--shell", "powershell")
	}
	runOrderCommand(t, root, "remove", "a-middle", "--shell", "powershell")
	requireFeatureOrder(t, root, "powershell", "z-first", "m-last")
	runOrderCommand(t, root, "add", "a-middle", "--shell", "powershell")
	requireFeatureOrder(t, root, "powershell", "z-first", "m-last", "a-middle")
	initPath, _ := shell.GetInitScriptPath(root, "powershell")
	requirePowerShellLoadOrder(t, initPath, `features\z-first.ps1`, `features\m-last.ps1`, `features\a-middle.ps1`)
}

func TestFeatureMoveNoOpAndInvalid(t *testing.T) {
	root, _, _, _ := setupFeatureMutationFixture(t)
	runOrderCommand(t, root, "add", "first", "--shell", "bash")
	runOrderCommand(t, root, "add", "second", "--shell", "bash")
	runOrderCommand(t, root, "add", "private", "--shell", "bash", "--local")

	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"first", "--before", "second"}, "exactly one --shell"},
		{[]string{"first", "--shell", "bash", "--shell", "bash", "--before", "second"}, "exactly one --shell"},
		{[]string{"first", "--shell", "bash,zsh", "--before", "second"}, "unsupported shell"},
		{[]string{"first", "--shell", "bash"}, "exactly one --before or --after"},
		{[]string{"first", "--shell", "bash", "--before", "second", "--after", "second"}, "exactly one --before or --after"},
		{[]string{"first", "--shell", "bash", "--before", "second", "--before", "second"}, "exactly one --before or --after"},
		{[]string{"first", "--shell", "bash", "--before="}, "invalid anchor"},
		{[]string{"first", "--shell", "bash", "--before=", "--after", "second"}, "exactly one --before or --after"},
		{[]string{"first", "--shell", "bash", "--after", "first"}, "relative to itself"},
		{[]string{"missing", "--shell", "bash", "--after", "first"}, `feature "missing" is not in the shared manifest`},
		{[]string{"first", "--shell", "bash", "--before", "missing"}, `anchor "missing" is not in the shared manifest`},
		{[]string{"private", "--shell", "bash", "--after", "first"}, `feature "private" is not in the shared manifest`},
		{[]string{"first", "--shell", "bash", "--before", "private"}, `anchor "private" is not in the shared manifest`},
		{[]string{"first", "--shell", "bash", "--before", "second"}, ""},
		{[]string{"second", "--shell", "bash", "--after", "first"}, ""},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			before := snapshotPreviewTree(t, root)
			output, err := runLifecycleCommand(t, root, append([]string{"move"}, tt.args...)...)
			if tt.want == "" {
				if err != nil || !strings.Contains(output, "already immediately") {
					t.Fatalf("no-op got %q and %v", output, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %q and %v, want %q", output, err, tt.want)
			}
			if !reflect.DeepEqual(before, snapshotPreviewTree(t, root)) {
				t.Fatal("move changed repository files or Git metadata")
			}
		})
	}

	path := shell.GetManifestPath(root, "bash")
	if err := os.WriteFile(path, []byte(`{"features":[{"name":"first"},{"name":"second"},{"name":"second"}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	before := snapshotPreviewTree(t, root)
	_, err := runLifecycleCommand(t, root, "move", "first", "--shell", "bash", "--after", "second")
	if err == nil || !strings.Contains(err.Error(), `duplicate feature "second"`) {
		t.Fatalf("ambiguous anchor got %v", err)
	}
	if !reflect.DeepEqual(before, snapshotPreviewTree(t, root)) {
		t.Fatal("ambiguous move changed repository files or Git metadata")
	}
}

func TestFeatureMoveRestoresPrivateOrderOnFailure(t *testing.T) {
	root, _, _, _ := setupFeatureMutationFixture(t)
	for _, name := range []string{"first", "last"} {
		runOrderCommand(t, root, "add", name, "--shell", "bash")
	}
	runOrderCommand(t, root, "add", "private", "--shell", "bash", "--local")
	public, _ := shell.GetInitScriptPath(root, "bash")
	local, _ := shell.GetLocalInitScriptPath(root, "bash")
	before, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(public, 0444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(public, 0644)
	if f, err := os.OpenFile(public, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Skip("test process can write read-only files")
	}
	_, err = runLifecycleCommand(t, root, "move", "last", "--before", "first", "--shell", "bash")
	if err == nil || !strings.Contains(err.Error(), "regenerate load settings") {
		t.Fatalf("expected public init write failure, got %v", err)
	}
	requireFeatureOrder(t, root, "bash", "first", "last")
	if after, err := os.ReadFile(local); err != nil || string(after) != string(before) {
		t.Fatalf("private init did not return to its original order: %v", err)
	}
}
