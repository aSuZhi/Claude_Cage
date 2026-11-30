package cage

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"al.essio.dev/pkg/shellescape"
	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
)

// Run the full generated shell body from a file, keeping stdin available to
// the program and the Windows command line independent of the script size.
func guestTestCommand(t *testing.T, script, curlFixture string) *exec.Cmd {
	t.Helper()
	if runtime.GOOS == "windows" {
		python := shellescape.Quote(filepath.ToSlash(testutil.Python3(t)))
		script = "python3() { " + python + " \"$@\"; }\n" + script
		if curlFixture != "" {
			script = "export PATH=\"$(cd -- " + shellescape.Quote(filepath.ToSlash(curlFixture)) + " && pwd -P):$PATH\"\n" + script
			// Native Python cannot exec a POSIX shebang. Run this test's exact
			// curl stand-in through Bash, including HEAD and resumed requests.
			bash, err := exec.LookPath("bash")
			if err != nil {
				t.Fatal(err)
			}
			args, _ := json.Marshal([]string{filepath.ToSlash(bash), filepath.ToSlash(filepath.Join(curlFixture, "curl"))})
			script = strings.ReplaceAll(script, "'-o', os.devnull", "'-o', '/dev/null'")
			script = strings.ReplaceAll(script, "subprocess.Popen(['curl',", "subprocess.Popen("+strings.TrimSuffix(string(args), "]")+",")
		}
	}
	path := filepath.Join(t.TempDir(), "guest.sh")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", filepath.ToSlash(path))
	cmd.Dir = filepath.Dir(path)
	return cmd
}

// Schannel ignores CURL_CA_BUNDLE. Supply the fixture CA explicitly through
// curl's private configuration, keeping peer and hostname verification on.
func setCurlFixtureCA(t *testing.T, ca string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".curlrc"), []byte("cacert = "+strconv.Quote(filepath.ToSlash(ca))+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CURL_HOME", dir)
}
