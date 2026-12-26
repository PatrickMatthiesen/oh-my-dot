package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PatrickMatthiesen/oh-my-dot/internal/shell"
)

func TestCountResults(t *testing.T) {
	results := []result{
		okResult("one"),
		warningResult("two", "warn", false),
		warningResult("three", "warn", true),
		errorResult("four", "err", false),
		errorResult("five", "err", true),
	}

	total := countResults(results)

	if total.okCount != 1 {
		t.Fatalf("okCount = %d, want 1", total.okCount)
	}
	if total.warningCount != 2 {
		t.Fatalf("warningCount = %d, want 2", total.warningCount)
	}
	if total.errorCount != 2 {
		t.Fatalf("errorCount = %d, want 2", total.errorCount)
	}
	if total.fixableWarningCount != 1 {
		t.Fatalf("fixableWarningCount = %d, want 1", total.fixableWarningCount)
	}
	if total.fixableErrorCount != 1 {
		t.Fatalf("fixableErrorCount = %d, want 1", total.fixableErrorCount)
	}
}

func TestSummaryHelpers(t *testing.T) {
	total := summary{
		errorCount:          2,
		fixableWarningCount: 1,
		fixableErrorCount:   3,
	}

	if !total.hasErrors() {
		t.Fatal("hasErrors() = false, want true")
	}

	if got := total.totalFixable(); got != 4 {
		t.Fatalf("totalFixable() = %d, want 4", got)
	}
}

func TestInitScriptSyntaxCommand(t *testing.T) {
	tests := []struct {
		name      string
		shellName string
		wantNil   bool
	}{
		{name: "bash", shellName: "bash"},
		{name: "zsh", shellName: "zsh"},
		{name: "fish", shellName: "fish"},
		{name: "posix", shellName: "posix"},
		{name: "powershell", shellName: "powershell", wantNil: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			executable := filepath.Join(t.TempDir(), "selected-shell.exe")
			got := initScriptSyntaxCommand(tt.shellName, executable, "init-script")
			if tt.wantNil {
				if got != nil {
					t.Fatalf("initScriptSyntaxCommand(%q) = %v, want nil", tt.shellName, got)
				}
				return
			}

			if got == nil || got.Path != executable {
				t.Fatalf("initScriptSyntaxCommand(%q) = %v, want %s", tt.shellName, got, executable)
			}
		})
	}
}

func TestShellValidationPathForGOOS(t *testing.T) {
	tests := []struct {
		name string
		goos string
		path string
		want string
	}{
		{name: "windows path", goos: "windows", path: `C:\Users\patr7\dotfiles\omd-shells\bash\init.sh`, want: `C:/Users/patr7/dotfiles/omd-shells/bash/init.sh`},
		{name: "unix path", goos: "linux", path: `/home/user/dotfiles/omd-shells/bash/init.sh`, want: `/home/user/dotfiles/omd-shells/bash/init.sh`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shellValidationPathForGOOS(tt.goos, tt.path); got != tt.want {
				t.Fatalf("shellValidationPathForGOOS(%q, %q) = %q, want %q", tt.goos, tt.path, got, tt.want)
			}
		})
	}
}

func TestCheckLineEndingsFixesCRLF(t *testing.T) {
	tmpDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(tmpDir, "omd-shells", "lib"), 0755); err != nil {
		t.Fatalf("failed to create lib dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(tmpDir, "omd-shells", "bash", "features"), 0755); err != nil {
		t.Fatalf("failed to create features dir: %v", err)
	}

	initPath := filepath.Join(tmpDir, "omd-shells", "bash", "init.sh")
	helperPath := filepath.Join(tmpDir, "omd-shells", "lib", "helpers.sh")

	if err := os.WriteFile(initPath, []byte("line1\r\nline2\r\n"), 0644); err != nil {
		t.Fatalf("failed to create init script: %v", err)
	}
	if err := os.WriteFile(helperPath, []byte("helper\r\ncontent\r\n"), 0644); err != nil {
		t.Fatalf("failed to create helper file: %v", err)
	}

	results := checkLineEndings(context{repoPath: tmpDir, shellName: "bash", fix: true})
	if len(results) == 0 {
		t.Fatal("expected checkLineEndings to report a result")
	}

	for _, path := range []string{initPath, helperPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read %s: %v", path, err)
		}
		if strings.Contains(string(data), "\r") {
			t.Fatalf("expected LF-only content in %s, got %q", path, string(data))
		}
	}
}

func TestInitRepairPreviewsRuntimeChanges(t *testing.T) {
	if !shell.IsShellExecutableAvailable("bash") {
		t.Skip("bash unavailable")
	}
	repo := t.TempDir()
	dir := filepath.Join(repo, "omd-shells", "bash")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(dir, "init.local.sh")
	if err := os.WriteFile(private, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, valid := range []bool{false, true} {
		data := "{"
		if valid {
			data = `{"features":[]}`
		}
		if err := os.WriteFile(filepath.Join(dir, "enabled.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		results := checkInitScriptSyntax(context{repoPath: repo, shellName: "bash", quiet: true})
		if len(results) != 1 {
			t.Fatalf("unexpected diagnostics: %+v", results)
		}
		item := results[0]
		if !valid {
			if item.repair != "" || !strings.Contains(item.message, "parse") {
				t.Errorf("invalid manifest should block regeneration: %+v", item)
			}
			continue
		}
		for _, action := range []string{"delete " + private, "create " + filepath.Join(dir, "init.sh"), "create " + filepath.Join(repo, "omd-shells", ".gitignore")} {
			if !strings.Contains(item.repair, action) {
				t.Errorf("missing %q in %q", action, item.repair)
			}
		}
		if data, err := os.ReadFile(private); err != nil || string(data) != "stale" {
			t.Fatalf("preview changed private init: %q, %v", data, err)
		}
	}
}

func TestInitRepairAccountsForLineEndings(t *testing.T) {
	if !shell.IsShellExecutableAvailable("bash") {
		t.Skip("bash unavailable")
	}
	repo := t.TempDir()
	if err := shell.InitializeShellDirectory(repo, "bash"); err != nil {
		t.Fatal(err)
	}
	initPath, _ := shell.GetInitScriptPath(repo, "bash")
	for _, tc := range []struct {
		name, script string
		regenerate   bool
	}{
		{"line endings alone", "if true; then\r\n  :\r\nfi\r\n", false},
		{"invalid after normalization", "if true; then\r\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(initPath, []byte(tc.script), 0644); err != nil {
				t.Fatal(err)
			}
			ctx := context{repoPath: repo, shellName: "bash", quiet: true}
			results := checkInitScriptSyntax(ctx)
			if len(results) != 2 || (results[1].repair != "") != tc.regenerate {
				t.Fatalf("unexpected init repairs: %+v", results)
			}
			data, err := os.ReadFile(initPath)
			if err != nil || string(data) != tc.script {
				t.Fatalf("preview changed script: %q, %v", data, err)
			}
		})
	}
}

func TestInitRepairPreservesScriptWhenShellCannotStart(t *testing.T) {
	repo := t.TempDir()
	if err := shell.InitializeShellDirectory(repo, "bash"); err != nil {
		t.Fatal(err)
	}
	initPath, _ := shell.GetInitScriptPath(repo, "bash")
	const original = "echo valid\n"
	if err := os.WriteFile(initPath, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "bash.exe"), []byte("invalid executable"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, fix := range []bool{false, true} {
		results := checkInitScriptSyntax(context{repoPath: repo, shellName: "bash", quiet: true, fix: fix})
		if len(results) != 2 || results[1].status != statusError || results[1].fixable || results[1].repair != "" {
			t.Errorf("fix=%t: expected non-fixable shell execution error, got %+v", fix, results)
		}
		if data, err := os.ReadFile(initPath); err != nil || string(data) != original {
			t.Fatalf("fix=%t: script was not preserved: %v", fix, err)
		}
	}
}
