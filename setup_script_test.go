package agentvm

import (
	"os/exec"
	"runtime"
	"testing"
)

// tests/setup-script.sh: the setup script's blocks, run against stubs.
func TestSetupScript(t *testing.T) {
	runScript(t, "tests/setup-script.sh")
}

func runScript(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("runs in a Linux guest, or on macOS and Linux")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	out, err := exec.Command(bash, script).CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestClaudeDesktopKeyringAcceptsOnePrimary(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("GnuPG unavailable")
	}
	runScript(t, "tests/claude-desktop-keyring.sh")
}

func TestPrivilegedGuestInstallStaging(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("GnuPG unavailable")
	}
	runScript(t, "tests/test_privileged_staging.sh")
}

func TestOnlyReviewedGuestPreinstallNames(t *testing.T) {
	for _, list := range []string{"default", "none", "all", "python,node,chromium,gh,claude,code-server"} {
		if err := ValidatePreinstall(list); err != nil {
			t.Fatal(list, err)
		}
	}
	for _, name := range []string{"rust", "docker", "opencode", "codex", "vibe", "pi", "code-claude", "mcp-chrome", "mcp-playwright", "github-cli"} {
		if err := ValidatePreinstall("default," + name); err == nil {
			t.Fatal(name)
		}
	}
}
