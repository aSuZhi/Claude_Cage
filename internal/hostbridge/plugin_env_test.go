package hostbridge

import (
	"os"
	"strings"
	"testing"
)

func TestPluginEnvExcludesUserAndLoaderSettings(t *testing.T) {
	for _, name := range []string{"AWS_SECRET_ACCESS_KEY", "HTTPS_PROXY", "SSH_AUTH_SOCK", "NODE_OPTIONS", "PYTHONPATH", "HOME", "WORKSPACE_CONTROL_TOKEN"} {
		t.Setenv(name, "test-secret-marker")
	}
	t.Setenv("PATH", t.TempDir())
	allowed := map[string]bool{"PATH": true, "LANG": true, "TMPDIR": true, "SYSTEMROOT": true, "WINDIR": true, "TEMP": true, "TMP": true}
	for _, entry := range pluginEnv() {
		key, _, _ := strings.Cut(entry, "=")
		if !allowed[strings.ToUpper(key)] || strings.Contains(entry, "test-secret-marker") || strings.Contains(entry, os.Getenv("PATH")) {
			t.Fatal("unexpected environment field", key)
		}
	}
}
