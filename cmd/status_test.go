package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v6"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/doctor"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/manifest"
	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func TestStatusCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	writeStatusFixture(t, filepath.Join(home, ".gitconfig"), "[user]\nname = Status Test\nemail = status@example.invalid\n")
	path := t.TempDir()
	if _, err := git.PlainInit(path, false); err != nil {
		t.Fatal(err)
	}
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("repo-path", path)
	viper.Set("initialized", true)

	missingTarget := filepath.Join(home, "unapplied")
	linkings, err := json.Marshal(map[string]string{
		"unapplied":   missingTarget,
		"lost-source": filepath.Join(home, "lost-source"),
	})
	if err != nil {
		t.Fatal(err)
	}
	writeStatusFixture(t, filepath.Join(path, "linkings.json"), string(linkings))
	writeStatusFixture(t, filepath.Join(path, "files", "unapplied"), "stored\n")
	writeStatusFixture(t, shell.GetManifestPath(path, "bash"), `{"features":[{"name":"example"}]}`)
	writeStatusFixture(t, shell.GetManifestPath(path, "zsh"), `{"features":[]}`)
	local := &manifest.FeatureManifest{Features: []manifest.FeatureConfig{
		{Name: "example", Disabled: true},
		{Name: "other"},
		{Name: "extra"},
	}}
	if err := manifest.WriteLocalManifest(shell.GetLocalManifestPath(path, "bash"), local); err != nil {
		t.Fatal(err)
	}

	command, _, err := rootCmd.Find([]string{"status"})
	if err != nil || command.Name() != "status" {
		t.Fatalf("status did not resolve to its own command: %v", err)
	}
	t.Cleanup(func() {
		for _, name := range []string{"json", "offline"} {
			flag := command.Flags().Lookup(name)
			_ = flag.Value.Set("false")
			flag.Changed = false
		}
		flag := command.Flags().Lookup("shell")
		_ = flag.Value.(pflag.SliceValue).Replace(nil)
		flag.Changed = false
	})

	output, err := captureExecuteOutput(t, []string{"status", "--json", "--offline", "--shell", "bash"})
	if err != nil {
		t.Fatalf("status failed: %v\n%s", err, output)
	}
	var report doctor.StatusReport
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, output)
	}
	if report.SchemaVersion != 1 || report.RepoPath != path || report.Git != (doctor.GitStatus{Worktree: "dirty", Origin: "no-remote"}) {
		t.Fatalf("unexpected repository status: %+v", report)
	}
	if report.LinkedFileDrift == nil || *report.LinkedFileDrift != 2 || report.Doctor.Warnings == 0 || report.Doctor.Errors == 0 {
		t.Fatalf("unexpected drift or diagnostics: %s", output)
	}
	if len(report.Shells) != 1 || report.Shells[0].Name != "bash" || report.Shells[0].Features == nil || *report.Shells[0].Features != (doctor.FeatureCounts{Enabled: 2, Disabled: 1}) {
		t.Fatalf("unexpected feature counts: %s", output)
	}
	if _, err := os.Lstat(missingTarget); !os.IsNotExist(err) {
		t.Fatalf("status unexpectedly touched the destination: %v", err)
	}

	var human bytes.Buffer
	if err := writeStatus(&human, report); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"Repository: " + path, "Git: dirty (origin: no remote)", "Linked file drift: 2", "Doctor: ", "Features (bash): 2 enabled, 1 disabled"} {
		if !strings.Contains(human.String(), line) {
			t.Fatalf("status output missing %q:\n%s", line, human.String())
		}
	}
}

func writeStatusFixture(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}
