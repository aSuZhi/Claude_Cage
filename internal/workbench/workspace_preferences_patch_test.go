package workbench

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkspacePluginPreferenceAllowlist(t *testing.T) {
	for _, body := range []string{`{"claude_permission_mode":"auto"}`, `{"CLAUDE_PERMISSION_MODE":"bypassPermissions","clock_12_hour":true}`, `{"claude_terminal_command":"claude --permission-mode auto"}`} {
		req := httptest.NewRequest("POST", "/preferences", strings.NewReader(body))
		if _, err := readWorkspacePreferencePatch(req); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	req := httptest.NewRequest("POST", "/preferences", strings.NewReader(`{"clock_12_hour":true}`))
	v, err := readWorkspacePreferencePatch(req)
	if err != nil || v.Clock12Hour == nil || !*v.Clock12Hour {
		t.Fatal(v, err)
	}
}
