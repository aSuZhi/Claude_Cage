package workbench

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	agentvm "github.com/Lee-xeo/Claude-Cage"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
)

// Read the generated commands, including quoted argv arrays inside the embedded
// Python and JavaScript helpers. Package names such as apt's python3-xlib are
// arguments to apt, not interpreter invocations.
var sudoPython = regexp.MustCompile(`(?:^|[\s({;|&])(?:/usr/bin/)?sudo\s+(?:(?:-[uUgG]\s+\S+|--?[\w=-]+|--|\w+=\S+)\s+)*(?:(?:/\S*/)?env\s+(?:(?:-C\s+\S+|--chdir=\S+|-\w+|\w+=\S+)\s+)*)?((?:/[^\s;|&]*/)?python[0-9.]*)(?:\s+([^\s;|&]+)|$)`)

var safePython = regexp.MustCompile(`/usr/bin/env -C / (?:\w+=\S+ )*/usr/bin/python3 -I$`)

var commandQuotes = strings.NewReplacer(`", [`, " ", `', [`, " ", `", `, " ", `', `, " ", `"`, "", `'`, "", "[", " ", "]", " ")

func badPrivilegedPython(script string) string {
	script = strings.ReplaceAll(script, "\\\n", " ")
	for _, line := range strings.Split(script, "\n") {
		if !strings.Contains(line, "sudo") || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		// Flatten literal argv separators without evaluating any shell or user code.
		line = commandQuotes.Replace(line)
		for _, m := range sudoPython.FindAllStringSubmatch(line, -1) {
			words := strings.Join(strings.Fields(m[0]), " ")
			if !safePython.MatchString(words) || m[1] != "/usr/bin/python3" || m[2] != "-I" {
				return words
			}
		}
	}
	return ""
}

func TestPrivilegedPythonIsolationInGeneratedScripts(t *testing.T) {
	cfg := cage.DefaultConfig()
	archive, err := desktopAppInstallScript(desktopAppTarget{id: strings.Repeat("1", 24)})
	if err != nil {
		t.Fatal(err)
	}
	clipboard, err := compressedClipboardCommand("pass")
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"setup": cfg.SetupScript(), "start": cfg.StartScript(), "tools": cage.ToolsUpdateScript(),
		"control": cage.GuestControlSetup, "maintenance": maintenanceScript(cfg.StartScript(), "synthetic", false),
		"desktop": cage.ClaudeDesktopInstallScript(), "application": cage.DesktopAppSupportScript() + archive + linuxAppRemove,
		"agent-vm": agentvm.SetupScript, "session-install": cliChannelInstallCommand(), "clipboard": clipboard,
		"keyring": desktopKeyringSource,
	} {
		if bad := badPrivilegedPython(script); bad != "" {
			t.Errorf("%s contains %s", name, bad)
		}
	}
	// Scan additional standalone and embedded source files as well. The
	// final script assertions above cover Go concatenation and escaping.
	for _, dir := range []string{"../cage", ".", "../../deploy/cloud"} {
		err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				if e.Name() == "web" || e.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			n := e.Name()
			if strings.HasSuffix(n, "_test.go") || strings.Contains(n, ".test.") || strings.HasSuffix(n, "_test.py") {
				return nil
			}
			switch filepath.Ext(n) {
			case ".go", ".py", ".sh", ".mjs":
			default:
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bad := badPrivilegedPython(string(b)); bad != "" {
				t.Errorf("%s contains %s", path, bad)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(cfg.SetupScript(), `sudo /usr/bin/env -C / /usr/bin/python3 -I - "$cage_novnc_root"`) {
		t.Fatal("noVNC installer lost its isolated interpreter")
	}
}

func TestPrivilegedPythonScannerRejectsMissingBoundaries(t *testing.T) {
	for _, cmd := range []string{"sudo python3 -", "sudo -n /usr/bin/env -C / /usr/bin/python3 -c 'use(-I)'", "sudo -H -u user env FOO=ok python3 -I", `["/usr/bin/sudo", "-n", "/usr/bin/python3", "-I", "-c", data]`, "sudo /usr/bin/env -C /tmp /usr/bin/python3 -I", "sudo /usr/bin/env -C / -C /tmp /usr/bin/python3 -I"} {
		if badPrivilegedPython(cmd) == "" {
			t.Fatal("unsafe interpreter missed", cmd)
		}
	}
}
