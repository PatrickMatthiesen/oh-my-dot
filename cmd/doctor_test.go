package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v6"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/doctor"
)

func TestDoctorPreviewLeavesRepairsPending(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	repo := t.TempDir()
	r, err := git.PlainInit(repo, false)
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("repo-path", repo)
	dir := filepath.Join(repo, "omd-shells", "bash")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "enabled.json")
	const manifest = "{\"features\":[{\"name\":\"git-prompt\"}]}\r\n"
	if err := os.WriteFile(path, []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}

	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			var output bytes.Buffer
			command := &cobra.Command{}
			command.SetOut(&output)
			for _, name := range []string{"fix", "dry-run", "offline"} {
				command.Flags().Bool(name, true, "")
			}
			command.Flags().Bool("json", format == "json", "")
			if err := runDoctor(command, nil); err == nil || !strings.Contains(err.Error(), "health check failed") {
				t.Fatalf("expected unresolved health errors, got %v", err)
			}
			if format == "json" {
				var report doctor.Report
				if err := json.Unmarshal(output.Bytes(), &report); err != nil {
					t.Fatal(err)
				}
				output.Reset()
				for _, check := range report.Checks {
					output.WriteString(check.Repair + "\n")
				}
			}
			for _, action := range []string{"create " + filepath.Join(dir, "features", "git-prompt.sh"), "convert to LF: " + path} {
				if !strings.Contains(output.String(), action) {
					t.Errorf("missing %q in %s", action, output.String())
				}
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != manifest {
				t.Fatalf("preview changed manifest: %q, %v", data, err)
			}
			for _, target := range []string{filepath.Join(dir, "features"), filepath.Join(dir, "init.sh"), filepath.Join(repo, "omd-shells", "lib"), filepath.Join(home, ".bashrc")} {
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					t.Errorf("expected %s to stay absent, got %v", target, err)
				}
			}
		})
	}
}
